package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"filippo.io/age"
	"golang.org/x/sys/unix"
)

type updates struct {
	queue      uploadQueue
	installer  *hostUpdater
	search     searchIndex
	write      sync.Mutex
	uploading  string        // protected by write; only the queue head can upload
	categories categoryIndex // protected by write
	mu         sync.Mutex
	next       chan struct{}
}

func (u *updates) signal() {
	u.mu.Lock()
	defer u.mu.Unlock()
	close(u.next)
	u.next = make(chan struct{})
}
func (u *updates) events(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()
	message := "data: refresh\n\n"
	for {
		u.mu.Lock()
		ch := u.next
		u.mu.Unlock()
		if _, e := io.WriteString(w, message); e != nil {
			return
		}
		if http.NewResponseController(w).Flush() != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-ch:
			message = "data: refresh\n\n"
		case <-heartbeat.C:
			message = ": keepalive\n\n"
		}
	}
}

func revision(i fs.FileInfo) string {
	return fmt.Sprintf("%x-%x-%x", i.Sys().(*syscall.Stat_t).Ino, i.ModTime().UnixNano(), i.Size())
}

var stale = errors.New("원본이 변경되었습니다. 목록을 다시 확인하세요.")

func (s Store) matches(p, v string) bool {
	if !s.check(p, true) {
		return false
	}
	i, e := s.Lstat(p)
	return e == nil && regular(i) && revision(i) == v
}

type ref struct{ Path, Version string }
type operation struct {
	Action, Dest, Name string
	Text               *string
	Files              []ref
}

func (s Store) change(w http.ResponseWriter, r *http.Request, u *updates) {
	var op operation
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&op) != nil || len(op.Files) == 0 {
		http.Error(w, "선택을 확인하세요.", 400)
		return
	}
	u.write.Lock()
	defer u.write.Unlock()
	switch op.Action {
	case "copy", "move":
		if !s.check(op.Dest, false) {
			http.Error(w, "대상 폴더를 확인하세요.", 400)
			return
		}
	case "edit":
		if len(op.Files) != 1 || op.Text == nil || !valid(op.Name) || len(*op.Text) > 1<<20 || strings.ContainsRune(*op.Text, 0) {
			http.Error(w, "파일 이름과 내용 크기(최대 1 MiB)를 확인하세요.", 400)
			return
		}
		f := op.Files[0]
		if !s.matches(f.Path, f.Version) {
			http.Error(w, stale.Error(), 409)
			return
		}
		if !s.editableText(f.Path) {
			http.Error(w, "작은 UTF-8 텍스트 파일만 편집할 수 있습니다.", 415)
			return
		}
		target := path.Join(path.Dir(f.Path), op.Name)
		encrypted, err := s.fileEncryption(f.Path)
		if err != nil {
			http.Error(w, "파일의 암호화 상태를 읽을 수 없습니다.", 422)
			return
		}
		err = s.stageWithEncryption(target, strings.NewReader(*op.Text), encrypted, func(tmp string) error {
			if !s.matches(f.Path, f.Version) {
				return stale
			}
			original, err := s.Open(f.Path)
			if err != nil {
				return err
			}
			defer original.Close()
			if err := s.inheritAnnotations(original, tmp); err != nil {
				return err
			}
			if target == f.Path {
				return s.Rename(tmp, target)
			}
			// Publish without overwriting another file, then retire the old name.
			if err := publish(s.Root, tmp, target); err != nil {
				return err
			}
			if err := s.Remove(f.Path); err != nil {
				s.Remove(target)
				return err
			}
			return nil
		})
		if err != nil {
			http.Error(w, "저장하지 못했습니다. 파일 이름과 원본 변경 여부를 확인하세요.", 409)
			return
		}
		if target != f.Path {
			u.updateCategories(s, f.Path, target)
		}
		if i, err := s.Lstat(target); err == nil {
			w.Header().Set("X-File-Version", revision(i))
		}
		u.changed(s, f.Path, target)
		w.WriteHeader(204)
		return
	case "rename":
		if len(op.Files) != 1 || !valid(op.Name) {
			http.Error(w, "파일 이름을 확인하세요.", 400)
			return
		}
	case "restore", "purge":
		err := s.trashAction(op, u)
		if err != nil {
			u.search.invalidate()
			u.signal()
		} else {
			var paths []string
			for _, f := range op.Files {
				paths = append(paths, f.Path)
			}
			u.changed(s, paths...)
		}
		if err != nil {
			http.Error(w, err.Error(), 409)
			return
		}
		w.WriteHeader(204)
		return
	case "delete":
	default:
		http.Error(w, "지원하지 않는 작업입니다.", 400)
		return
	}
	items, err := s.roots(op.Files, true)
	if err != nil {
		http.Error(w, stale.Error(), 409)
		return
	}
	targets := make([]string, len(items))
	seen := map[string]bool{}
	for i, f := range items {
		if f.info.IsDir() {
			if op.Action == "rename" {
				http.Error(w, "파일만 이름을 변경할 수 있습니다.", 400)
				return
			}
			if op.Action != "delete" && s.contains(f.info, op.Dest) {
				http.Error(w, invalidDestination.Error(), 409)
				return
			}
			if op.Action != "copy" && s.contains(f.info, u.uploading) {
				http.Error(w, "업로드 중인 폴더입니다. 전송이 끝나면 다시 시도하세요.", 409)
				return
			}
			source := s
			if op.Action == "delete" {
				source.trash = nil
			}
			items[i].entries, err = source.tree(f.Path, op.Action != "copy")
			if errors.Is(err, errTrashedChild) {
				http.Error(w, err.Error(), 409)
				return
			}
			if err != nil {
				http.Error(w, "폴더에 접근할 수 없거나 지원하지 않는 항목이 있습니다.", 409)
				return
			}
		}
		if op.Action == "delete" {
			continue
		}
		to := path.Join(op.Dest, path.Base(f.Path))
		if op.Action == "rename" {
			to = path.Join(path.Dir(f.Path), op.Name)
		}
		if _, e := s.Lstat(to); !errors.Is(e, fs.ErrNotExist) || seen[to] {
			http.Error(w, "대상에 같은 이름이 있습니다. 휴지통도 확인하세요.", 409)
			return
		}
		seen[to] = true
		targets[i] = to
	}
	if op.Action == "delete" {
		if s.markDeleted(items) != nil {
			http.Error(w, "휴지통에 기록할 수 없습니다. 저장 공간과 권한을 확인하세요.", 409)
			return
		}
		var paths []string
		for _, f := range items {
			paths = append(paths, f.Path)
		}
		u.changed(s, paths...)
		w.WriteHeader(204)
		return
	}
	var changedPaths []string
	defer func() {
		if len(changedPaths) != 0 {
			u.updateCategories(s, changedPaths...)
			u.changed(s, changedPaths...)
		}
	}()
	for i, f := range items {
		var e error
		switch op.Action {
		case "copy":
			if f.info.IsDir() {
				e = s.copyTree(f, targets[i])
			} else {
				e = s.copyFile(f.Path, targets[i])
			}
		default:
			e = s.moveFile(f.Path, targets[i])
		}
		if e != nil {
			http.Error(w, fmt.Sprintf("%d개 처리 후 중단했습니다. 이름 충돌과 저장 공간을 확인하세요.", i), 409)
			return
		}
		changedPaths = append(changedPaths, targets[i])
		if op.Action != "copy" {
			changedPaths = append(changedPaths, f.Path)
		}
	}
	w.WriteHeader(204)
}
func (s Store) moveFile(from, to string) error {
	src, e := s.Open(path.Dir(from))
	if e != nil {
		return e
	}
	defer src.Close()
	dst, e := s.Open(path.Dir(to))
	if e != nil {
		return e
	}
	defer dst.Close()
	return unix.RenameatxNp(int(src.Fd()), path.Base(from), int(dst.Fd()), path.Base(to), unix.RENAME_EXCL)
}
func (s Store) copyFile(from, to string) error {
	f, e := s.Open(from)
	if e != nil {
		return e
	}
	defer f.Close()
	src, _, e := s.reader(f)
	if e != nil {
		return e
	}
	encrypted, e := encryptedFile(f)
	if e != nil {
		return e
	}
	return s.stageWithEncryption(to, src, encrypted, func(tmp string) error {
		if err := s.inheritAnnotations(f, tmp); err != nil {
			return err
		}
		return publish(s.Root, tmp, to)
	})
}
func (s Store) archive(w http.ResponseWriter, r *http.Request) {
	paths := r.URL.Query()["item"]
	if len(paths) == 0 {
		http.Error(w, "파일을 선택하세요.", 400)
		return
	}
	refs := make([]ref, len(paths))
	for i, p := range paths {
		refs[i].Path = p
	}
	items, e := s.roots(refs, false)
	if e != nil {
		http.Error(w, "잘못된 경로입니다.", 400)
		return
	}
	for i, item := range items {
		if item.info.IsDir() {
			items[i].entries, e = s.tree(item.Path, false)
			if e != nil {
				http.Error(w, "폴더를 읽을 수 없습니다.", 400)
				return
			}
		} else {
			items[i].entries = []string{item.Path}
		}
	}
	w.Header().Set("Content-Disposition", `attachment; filename="minicloud.zip"`)
	w.Header().Set("Content-Type", "application/zip")
	z := zip.NewWriter(w)
	for _, item := range items {
		for _, p := range item.entries {
			i, e := s.Lstat(p)
			if e != nil {
				panic(http.ErrAbortHandler)
			}
			if i.IsDir() {
				_, e = z.Create(p + "/")
			} else {
				e = s.addToZip(z, p)
			}
			if e != nil {
				panic(http.ErrAbortHandler)
			}
		}
	}
	if z.Close() != nil {
		panic(http.ErrAbortHandler)
	}
}
func (s Store) addToZip(z *zip.Writer, p string) error {
	f, e := s.Open(p)
	if e != nil {
		return e
	}
	defer f.Close()
	src, _, e := s.reader(f)
	if e != nil {
		return e
	}
	dst, e := z.CreateHeader(&zip.FileHeader{Name: p, Method: zip.Store})
	if e != nil {
		return e
	}
	_, e = io.Copy(dst, src)
	return e
}

var media = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".webp": "image/webp", ".gif": "image/gif", ".bmp": "image/bmp", ".avif": "image/avif", ".heic": "image/heic", ".tif": "image/tiff", ".tiff": "image/tiff",
	".mp4": "video/mp4", ".mov": "video/quicktime", ".webm": "video/webm", ".avi": "video/x-msvideo", ".m4v": "video/mp4", ".mkv": "video/x-matroska",
	".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".wav": "audio/wav", ".ogg": "audio/ogg", ".flac": "audio/flac", ".aac": "audio/aac",
	".txt": "text/plain", ".md": "text/plain", ".csv": "text/plain", ".json": "text/plain", ".log": "text/plain",
}

func (s Store) preview(w http.ResponseWriter, r *http.Request, p string, f *os.File) {
	typ := media[strings.ToLower(path.Ext(p))]
	if typ == "" {
		http.Error(w, "이 형식은 미리보기를 지원하지 않습니다.", 415)
		return
	}
	info, e := f.Stat()
	if e != nil || !regular(info) {
		http.Error(w, "파일을 확인하세요.", 400)
		return
	}
	var src io.ReaderAt = f
	n := info.Size()
	encrypted, e := encryptedFile(f)
	if e != nil || (encrypted && s.key == nil) {
		http.Error(w, corrupt.Error(), 422)
		return
	}
	if encrypted {
		src, n, e = age.DecryptReaderAt(f, n, s.key)
		if e != nil {
			http.Error(w, corrupt.Error(), 422)
			return
		}
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Content-Type", typ)
	http.ServeContent(w, r, path.Base(p), info.ModTime(), io.NewSectionReader(src, 0, n))
}

func (s Store) editableText(p string) bool {
	if media[strings.ToLower(path.Ext(p))] != "text/plain" {
		return false
	}
	f, err := s.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() > 1<<20 {
		return false
	}
	src, _, err := s.reader(f)
	if err != nil {
		return false
	}
	b, err := io.ReadAll(io.LimitReader(src, 1<<20+1))
	return err == nil && len(b) <= 1<<20 && utf8.Valid(b) && bytes.IndexByte(b, 0) < 0
}
