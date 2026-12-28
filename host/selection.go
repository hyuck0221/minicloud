package main

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path"
	"strings"
)

// A directory and any descendants selected in a search form a single operation.
type selection struct {
	ref
	info    fs.FileInfo
	entries []string
}

func (s Store) roots(refs []ref, checkVersion bool) ([]selection, error) {
	all := make(map[string]selection)
	for _, f := range refs {
		if f.Path == "" || (!s.check(f.Path, true) && !s.check(f.Path, false)) {
			return nil, stale
		}
		i, e := s.Lstat(f.Path)
		if e != nil || checkVersion && revision(i) != f.Version {
			return nil, stale
		}
		all[f.Path] = selection{ref: f, info: i}
	}
	out := make([]selection, 0, len(all))
	for _, f := range refs {
		item, ok := all[f.Path]
		if !ok || item.info == nil {
			continue
		}
		covered := false
		for parent := path.Dir(f.Path); parent != "."; parent = path.Dir(parent) {
			if _, found := all[parent]; found {
				covered = true
				break
			}
		}
		if !covered {
			out = append(out, item)
		}
		all[f.Path] = selection{}
	}
	return out, nil
}

// Compare directory identities as well as names on case-insensitive volumes.
func (s Store) contains(dir fs.FileInfo, p string) bool {
	for p != "" && p != "." {
		i, e := s.Lstat(p)
		if e != nil || os.SameFile(dir, i) {
			return true
		}
		p = path.Dir(p)
	}
	return false
}
func (s Store) tree(root string, destructive bool) ([]string, error) {
	var entries []string
	err := fs.WalkDir(s.FS(), root, func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		i, e := d.Info()
		if e != nil {
			return e
		}
		if s.hidden(i) {
			if destructive {
				return errTrashedChild
			}
			if i.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !i.IsDir() && !regular(i) {
			return fs.ErrInvalid
		}
		if !valid(d.Name()) {
			if d.Name() == ".DS_Store" && regular(i) {
				if destructive {
					entries = append(entries, p)
				}
				return nil
			}
			if !destructive && strings.HasPrefix(d.Name(), ".upload-") && regular(i) {
				return nil
			}
			return fs.ErrInvalid
		}
		entries = append(entries, p)
		return nil
	})
	return entries, err
}
func (s Store) copyTree(item selection, to string) error {
	tmp := path.Join(path.Dir(to), ".copy-"+rand.Text())
	if e := s.Mkdir(tmp, 0700); e != nil {
		return e
	}
	defer s.RemoveAll(tmp)
	for _, p := range item.entries[1:] {
		dst := path.Join(tmp, strings.TrimPrefix(p, item.Path+"/"))
		i, e := s.Lstat(p)
		if e != nil {
			return e
		}
		if i.IsDir() {
			e = s.Mkdir(dst, 0700)
		} else {
			e = s.copyFile(p, dst)
		}
		if e != nil {
			return e
		}
	}
	return publish(s.Root, tmp, to)
}
func (s Store) removeTree(entries []string) error {
	// Only remove inspected entries. Unexpected new children prevent removing their parent.
	for i := len(entries) - 1; i >= 0; i-- {
		if e := s.Remove(entries[i]); e != nil {
			return e
		}
	}
	return nil
}

var invalidDestination = errors.New("자기 자신이나 하위 폴더에는 복사하거나 이동할 수 없습니다.")

var errTrashedChild = errors.New("이 폴더의 휴지통 항목을 복원하거나 완전 삭제한 뒤 이동하세요.")
