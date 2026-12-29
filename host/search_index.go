package main

import (
	"context"
	"io/fs"
	"path"
	"strings"
	"sync"

	"golang.org/x/text/unicode/norm"
)

func fold(s string) string { return strings.ToLower(norm.NFC.String(s)) }

var consonants = []rune("ㄱㄲㄴㄷㄸㄹㅁㅂㅃㅅㅆㅇㅈㅉㅊㅋㅌㅍㅎ")

func initials(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool { return r >= '가' && r <= '힣' }) {
		return ""
	}
	return strings.Map(func(r rune) rune {
		if r >= '가' && r <= '힣' {
			return consonants[(r-'가')/588]
		}
		return r
	}, s)
}

// Records are immutable. Keep metadata only, never file contents or keys.
type record struct {
	p, name, parent, initial, parentInitial, ext, kind string
	size, modified                                     int64
	id                                                 uint64
	dir                                                bool
}

func makeRecord(p string, i fs.FileInfo) *record {
	n := fold(path.Base(p))
	parent := fold(strings.TrimSuffix(p, path.Base(p)))
	ext := strings.TrimPrefix(path.Ext(n), ".")
	kind := fileKinds[ext]
	if i.IsDir() {
		kind = "folder"
		ext = ""
	}
	return &record{p, n, parent, initials(n), initials(parent), ext, kind, i.Size(), i.ModTime().UnixNano(), inode(i), i.IsDir()}
}
func (a *record) same(i fs.FileInfo) bool {
	return a != nil && a.id == inode(i) && a.size == i.Size() && a.modified == i.ModTime().UnixNano() && a.dir == i.IsDir()
}

type searchIndex struct {
	mu         sync.RWMutex
	entries    map[string]*record
	generation uint64
	flat       []*record
	children   map[string][]*record
}

// Reuse the dashboard's physical usage scan. Keep reads available while walking.
// A concurrent mutation supersedes this snapshot, including its trash flags.
func (x *searchIndex) reconcile(s Store) (int64, int, bool, error) {
	x.mu.RLock()
	gen := x.generation
	capacity := len(x.entries)
	x.mu.RUnlock()
	next := make(map[string]*record, capacity)
	raw := s
	raw.trash = nil
	var used int64
	count := 0
	hidden := ""
	changed := false
	err := raw.walk("", true, func(p string, i fs.FileInfo) {
		if !i.IsDir() {
			used += i.Size()
			count++
		}
		if hidden != "" && strings.HasPrefix(p, hidden) {
			return
		}
		hidden = ""
		if s.hidden(i) {
			if i.IsDir() {
				hidden = p + "/"
			}
			return
		}
		x.mu.RLock()
		old := x.entries[p]
		x.mu.RUnlock()
		if old.same(i) {
			next[p] = old
		} else {
			next[p] = makeRecord(p, i)
			changed = true
		}
	})
	x.mu.Lock()
	defer x.mu.Unlock()
	if gen != x.generation {
		return used, count, false, err
	}
	if err != nil {
		x.entries = nil
		x.flat = nil
		x.children = nil
		x.generation++
		return used, count, false, err
	}
	changed = changed || len(next) != len(x.entries)
	if changed || x.entries == nil {
		x.entries = next
		x.flat = nil
		x.children = nil
	}
	x.generation++
	return used, count, changed, nil
}

// Update only affected subtrees and their immediate parents before notifying clients.
func (u *updates) changed(s Store, paths ...string) {
	x := &u.search
	x.mu.Lock()
	defer x.mu.Unlock()
	defer u.signal()
	x.flat = nil
	x.children = nil
	x.generation++
	if x.entries == nil {
		return
	}
	for _, p := range paths {
		if old := x.entries[p]; old != nil && old.dir {
			for k := range x.entries {
				if strings.HasPrefix(k, p+"/") {
					delete(x.entries, k)
				}
			}
		}
		delete(x.entries, p)
		if d := path.Dir(p); d != "." && x.entries[d] != nil {
			if i, e := s.Lstat(d); e == nil {
				x.entries[d] = makeRecord(d, i)
			}
		}
		i, e := s.Lstat(p)
		if e != nil || !s.check(p, !i.IsDir()) {
			continue
		}
		x.entries[p] = makeRecord(p, i)
		if i.IsDir() {
			if e = s.walk(p, true, func(n string, i fs.FileInfo) { x.entries[n] = makeRecord(n, i) }); e != nil {
				x.entries = nil
				return
			}
		}
	}
}

func (x *searchIndex) snapshot(ctx context.Context, s Store, root string, direct bool) ([]*record, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if x.entries == nil {
		entries := map[string]*record{}
		err := s.walkContext(ctx, "", true, func(p string, i fs.FileInfo) { entries[p] = makeRecord(p, i) })
		if err != nil {
			return nil, err
		}
		x.entries = entries
		x.generation++
	}
	if direct {
		if x.children == nil {
			x.children = map[string][]*record{}
			for _, a := range x.entries {
				var parent string
				if i := strings.LastIndexByte(a.p, '/'); i >= 0 {
					parent = a.p[:i]
				}
				x.children[parent] = append(x.children[parent], a)
			}
		}
		return x.children[root], nil
	}
	if x.flat == nil {
		x.flat = make([]*record, 0, len(x.entries))
		for _, a := range x.entries {
			x.flat = append(x.flat, a)
		}
	}
	return x.flat, nil
}

func (x *searchIndex) invalidate() {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.entries = nil
	x.flat = nil
	x.children = nil
	x.generation++
}
