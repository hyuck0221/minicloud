package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const trashFile = ".trash.json"

// The durable index is authoritative after a crash. Inode lookup also
// recognises case and Unicode aliases without opening every file on a walk.
type deletedItem struct {
	Entry
	Deleted int64
}
type trashIndex map[uint64]deletedItem
type trashStore struct{ snapshot atomic.Pointer[trashIndex] }

func inode(i fs.FileInfo) uint64 { return i.Sys().(*syscall.Stat_t).Ino }
func (s Store) index() trashIndex {
	if s.trash != nil {
		if m := s.trash.snapshot.Load(); m != nil {
			return *m
		}
	}
	return nil
}
func (s Store) hidden(i fs.FileInfo) bool {
	_, ok := s.index()[inode(i)]
	return ok
}

const deletionFlag = "com.minicloud.deleted"

func (s Store) flag(p string, deleted bool) error {
	f, e := s.Open(p)
	if e != nil {
		return e
	}
	defer f.Close()
	fd := int(f.Fd())
	if deleted {
		var value [1]byte
		if n, err := unix.Fgetxattr(fd, deletionFlag, value[:]); err == nil && n == 1 && value[0] == 1 {
			return nil
		}
		e = unix.Fsetxattr(fd, deletionFlag, []byte{1}, 0)
	} else {
		e = unix.Fremovexattr(fd, deletionFlag)
		if errors.Is(e, unix.ENOATTR) {
			return nil
		}
	}
	if errors.Is(e, unix.ENOTSUP) {
		return nil
	}
	return e
}

// Roll back flags on write failure. The snapshot is the only commit point.
func (s Store) commitFlags(m trashIndex, changed trashIndex, deleted bool) error {
	var updated []string
	var err error
	for _, f := range changed {
		if err = s.flag(f.Path, deleted); err != nil {
			break
		}
		updated = append(updated, f.Path)
	}
	if err == nil {
		err = s.saveTrash(m)
	}
	if err != nil {
		for _, p := range updated {
			_ = s.flag(p, !deleted)
		}
	}
	return err
}

func (s Store) loadTrash() error {
	info, e := s.Lstat(trashFile)
	if errors.Is(e, fs.ErrNotExist) {
		return nil
	}
	if e != nil || !regular(info) {
		return fs.ErrInvalid
	}
	data, e := s.ReadFile(trashFile)
	var m trashIndex
	if e != nil || json.Unmarshal(data, &m) != nil || m == nil {
		return fs.ErrInvalid
	}
	for id, f := range m {
		if f.Path == "" || !fs.ValidPath(f.Path) || f.Name != path.Base(f.Path) || f.Version == "" {
			return fs.ErrInvalid
		}
		for _, part := range strings.Split(f.Path, "/") {
			if !valid(part) {
				return fs.ErrInvalid
			}
		}
		i, err := s.Lstat(f.Path)
		// A crash after unlink and before index replacement can leave a stale row.
		if errors.Is(err, fs.ErrNotExist) {
			delete(m, id)
			continue
		}
		if err != nil || !s.check(f.Path, !f.Dir) || inode(i) != id || s.flag(f.Path, true) != nil {
			return fs.ErrInvalid
		}
	}
	s.trash.snapshot.Store(&m)
	return nil
}

// All writers hold updates.write. Readers keep using the previous snapshot
// until the new file has been synced and renamed.
func (s Store) saveTrash(m trashIndex) error {
	if s.trash == nil {
		return fs.ErrInvalid
	}
	tmp := ".trash-" + rand.Text()
	f, e := s.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer s.Remove(tmp)
	e = json.NewEncoder(f).Encode(m)
	if e == nil {
		e = f.Sync()
	}
	if err := f.Close(); e == nil {
		e = err
	}
	if e == nil {
		e = s.Rename(tmp, trashFile)
	}
	if e == nil {
		s.trash.snapshot.Store(&m)
	}
	return e
}
func (s Store) markDeleted(items []selection) error {
	m := maps.Clone(s.index())
	if m == nil {
		m = trashIndex{}
	}
	changed := trashIndex{}
	now := time.Now().UnixMilli()
	for _, f := range items {
		i := f.info
		entry := s.entry(f.Path, i)
		entry.Name, entry.Version = path.Base(f.Path), rand.Text()
		m[inode(i)] = deletedItem{entry, now}
		changed[inode(i)] = m[inode(i)]
	}
	return s.commitFlags(m, changed, true)
}

func (s Store) trashAction(op operation, u *updates) error {
	m := maps.Clone(s.index())
	raw := s
	raw.trash = nil // still validate every path component, including symlinks
	chosen := map[uint64]deletedItem{}
	for _, r := range op.Files {
		if !raw.check(r.Path, true) && !raw.check(r.Path, false) {
			return stale
		}
		i, e := s.Lstat(r.Path)
		if e != nil {
			return stale
		}
		f, ok := m[inode(i)]
		if !ok || f.Path != r.Path || f.Version != r.Version {
			return stale
		}
		chosen[inode(i)] = f
	}
	var removals [][]string
	for id, f := range chosen {
		covered := false
		for p := path.Dir(f.Path); p != "."; p = path.Dir(p) {
			i, e := s.Lstat(p)
			if e != nil {
				return stale
			}
			if _, ok := chosen[inode(i)]; ok {
				covered = true
			}
			if _, ok := s.index()[inode(i)]; ok && op.Action == "restore" {
				if _, ok := chosen[inode(i)]; !ok {
					return errors.New("상위 폴더를 먼저 복원하거나 함께 선택하세요.")
				}
			}
		}
		delete(m, id)
		if op.Action == "restore" || covered {
			continue
		}
		entries := []string{f.Path}
		if f.Dir {
			var e error
			entries, e = raw.tree(f.Path, true)
			if e != nil {
				return stale
			}
			for _, p := range entries {
				i, e := s.Lstat(p)
				if e != nil {
					return stale
				}
				delete(m, inode(i))
			}
		}
		removals = append(removals, entries)
	}
	if op.Action == "restore" {
		if s.commitFlags(m, chosen, false) != nil {
			return errors.New("복원할 수 없습니다. 저장 공간과 권한을 확인하세요.")
		}
		return nil
	}
	var changedPaths []string
	defer func() {
		if len(changedPaths) != 0 {
			u.updateCategories(s, changedPaths...)
		}
	}()
	for _, entries := range removals {
		changedPaths = append(changedPaths, entries[0])
		if s.removeTree(entries) != nil {
			return errors.New("완전 삭제 중 오류가 발생했습니다. 저장소 권한을 확인하세요.")
		}
	}
	if s.saveTrash(m) != nil {
		return errors.New("휴지통 목록을 저장할 수 없습니다. 저장 공간과 권한을 확인하세요.")
	}
	return nil
}

func (s Store) storage(w http.ResponseWriter) {
	var st syscall.Statfs_t
	if syscall.Statfs(s.Name(), &st) != nil || st.Blocks == 0 {
		http.Error(w, "볼륨 정보를 읽을 수 없습니다.", 500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]uint64{"Total": st.Blocks * uint64(st.Bsize), "Free": st.Bavail * uint64(st.Bsize)})
}
