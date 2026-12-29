package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"filippo.io/age"
	"golang.org/x/sys/unix"
)

const annotationAttr = "com.minicloud.annotations"
const annotationLimit = 32 << 10

type annotations struct {
	Memo     string   `json:"memo"`
	Tags     []string `json:"tags"`
	Revision string   `json:"revision"`
}

func (a annotations) valid() bool {
	if utf8.RuneCountInString(a.Memo) > 4000 || strings.ContainsRune(a.Memo, 0) || len(a.Tags) > 20 {
		return false
	}
	seen := make(map[string]bool, len(a.Tags))
	for _, tag := range a.Tags {
		if tag == "" || tag != strings.TrimSpace(tag) || utf8.RuneCountInString(tag) > 40 || strings.ContainsAny(tag, ",，") || strings.IndexFunc(tag, unicode.IsControl) >= 0 || seen[tag] {
			return false
		}
		seen[tag] = true
	}
	return true
}

func annotationBytes(f *os.File) ([]byte, error) {
	fd := int(f.Fd())
	size, err := unix.Fgetxattr(fd, annotationAttr, nil)
	if errors.Is(err, unix.ENOATTR) || errors.Is(err, unix.ENOTSUP) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if size == 0 || size > annotationLimit {
		return nil, errors.New("카테고리와 메모의 저장 크기가 올바르지 않습니다.")
	}
	buf := make([]byte, size)
	n, err := unix.Fgetxattr(fd, annotationAttr, buf)
	if err != nil {
		return nil, err
	}
	return buf[:n], nil
}

func setAnnotationBytes(f *os.File, data []byte) error {
	if err := unix.Fsetxattr(int(f.Fd()), annotationAttr, data, 0); err != nil {
		return err
	}
	return f.Sync()
}

// A rename or move retains the attribute. Copy it before publishing a new inode.
func (s Store) inheritAnnotations(from *os.File, target string) error {
	data, err := annotationBytes(from)
	if err != nil || len(data) == 0 {
		return err
	}
	to, err := s.Open(target)
	if err != nil {
		return err
	}
	defer to.Close()
	return setAnnotationBytes(to, data)
}

func (s Store) readAnnotations(f *os.File) (annotations, error) {
	a := annotations{Tags: []string{}}
	data, err := annotationBytes(f)
	if err != nil || len(data) == 0 {
		return a, err
	}
	var src io.Reader = bytes.NewReader(data)
	if bytes.HasPrefix(data, []byte(ageHeader)) {
		if s.key == nil {
			return a, keyError
		}
		src, err = age.Decrypt(src, s.key)
		if err != nil {
			return a, err
		}
	}
	data, err = io.ReadAll(src)
	if err == nil {
		err = json.Unmarshal(data, &a)
	}
	return a, err
}

func (s Store) saveAnnotations(f *os.File, a annotations) error {
	var data bytes.Buffer
	var dst io.Writer = &data
	if s.key != nil {
		w, err := age.Encrypt(dst, s.key.Recipient())
		if err != nil {
			return err
		}
		dst = w
		if err := json.NewEncoder(dst).Encode(a); err != nil {
			return err
		}
		if err := w.Close(); err != nil {
			return err
		}
	} else if err := json.NewEncoder(dst).Encode(a); err != nil {
		return err
	}
	return setAnnotationBytes(f, data.Bytes())
}

func (s Store) changeFileTags(file ref, change func(annotations) annotations) (*annotations, error) {
	if !s.matches(file.Path, file.Version) {
		return nil, stale
	}
	f, err := s.Open(file.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	i, err := f.Stat()
	if err != nil || !regular(i) || revision(i) != file.Version {
		return nil, stale
	}
	a, err := s.readAnnotations(f)
	if err != nil {
		return nil, err
	}
	next := change(a)
	if slices.Equal(a.Tags, next.Tags) && a.Revision == next.Revision {
		return nil, nil
	}
	a.Memo = "" // Only the previous tags and revision are needed for rollback.
	return &a, s.saveAnnotations(f, next)
}

func (s Store) annotations(w http.ResponseWriter, r *http.Request, u *updates) {
	var next annotations
	if r.Method == http.MethodPost {
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, annotationLimit)).Decode(&next) != nil || next.Tags == nil || !next.valid() {
			http.Error(w, "메모와 카테고리 입력 범위를 확인하세요.", http.StatusBadRequest)
			return
		}
	}
	u.write.Lock()
	defer u.write.Unlock()
	p, v := r.URL.Query().Get("path"), r.URL.Query().Get("v")
	if !s.matches(p, v) {
		http.Error(w, stale.Error(), http.StatusConflict)
		return
	}
	f, err := s.Open(p)
	if err != nil {
		http.Error(w, "파일을 열 수 없습니다.", http.StatusNotFound)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !regular(info) || revision(info) != v {
		http.Error(w, stale.Error(), http.StatusConflict)
		return
	}
	a, err := s.readAnnotations(f)
	if err != nil {
		http.Error(w, "카테고리와 메모를 읽을 수 없습니다.", http.StatusInternalServerError)
		return
	}
	if r.Method == http.MethodPost {
		if next.Revision != a.Revision {
			http.Error(w, "다른 창에서 카테고리나 메모를 변경했습니다. 상세 화면을 다시 열어 주세요.", http.StatusConflict)
			return
		}
		next.Revision = rand.Text()
		if err := s.saveAnnotations(f, next); err != nil {
			http.Error(w, "카테고리와 메모를 저장할 수 없습니다. 저장 위치의 권한과 확장 속성 지원을 확인하세요.", http.StatusInternalServerError)
			return
		}
		if !slices.Equal(a.Tags, next.Tags) {
			// A failed derived-index write is retried on its next read.
			u.updateCategories(s, p)
			u.signal()
		}
		a = next
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(a)
}
