package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"path"
	"slices"
	"strings"
)

const categoryIndexFile = ".categories.json"

type categoryFile struct{ Name, Path string }
type categoryIndex map[string][]categoryFile
type categorySummary struct {
	Name  string
	Count int
}

func categoryPathAffected(roots map[string]bool, p string) bool {
	for ; p != "."; p = path.Dir(p) {
		if roots[p] {
			return true
		}
	}
	return false
}

// The file annotations are authoritative. Rebuild on first use after startup
// or after a failed index write so an interrupted update can be recovered.
// The caller holds updates.write.
func (u *updates) updateCategories(s Store, roots ...string) error {
	previous := u.categories
	u.categories = nil
	next := make(categoryIndex)
	if previous == nil {
		roots = []string{""}
	}
	affected := make(map[string]bool, len(roots))
	for _, root := range roots {
		affected[root] = true
	}
	for tag, files := range previous {
		for _, file := range files {
			if !categoryPathAffected(affected, file.Path) {
				next[tag] = append(next[tag], file)
			}
		}
	}
	raw := s
	raw.trash = nil
	var scanErr error
	visit := func(p string, i fs.FileInfo) {
		if scanErr != nil || i.IsDir() {
			return
		}
		f, err := raw.Open(p)
		if err != nil {
			scanErr = err
			return
		}
		a, err := raw.readAnnotations(f)
		f.Close()
		if err != nil {
			scanErr = err
			return
		}
		for _, tag := range a.Tags {
			next[tag] = append(next[tag], categoryFile{i.Name(), p})
		}
	}
	for _, root := range roots {
		if raw.check(root, true) {
			i, err := raw.Lstat(root)
			if err != nil {
				return err
			}
			visit(root, i)
		} else if raw.check(root, false) {
			if err := raw.walk(root, true, visit); err != nil {
				return err
			}
		}
		if scanErr != nil {
			return scanErr
		}
	}
	for tag, files := range next {
		slices.SortFunc(files, func(a, b categoryFile) int { return strings.Compare(a.Path, b.Path) })
		next[tag] = slices.Compact(files)
	}
	if previous == nil || !maps.EqualFunc(previous, next, slices.Equal[[]categoryFile]) {
		data, err := json.Marshal(next)
		if err != nil {
			return err
		}
		if err := s.stageWithEncryption(categoryIndexFile, bytes.NewReader(data), s.key != nil, func(tmp string) error {
			return s.Rename(tmp, categoryIndexFile)
		}); err != nil {
			return err
		}
	}
	u.categories = next
	return nil
}

func (s Store) listCategories(w http.ResponseWriter, r *http.Request, u *updates) {
	u.write.Lock()
	defer u.write.Unlock()
	if u.categories == nil && u.updateCategories(s) != nil {
		http.Error(w, "카테고리 목록을 읽을 수 없습니다. 저장소 권한과 암호화 상태를 확인하세요.", http.StatusInternalServerError)
		return
	}
	q := r.URL.Query()
	tag, search := q.Get("tag"), strings.ToLower(q.Get("q"))
	summaryOnly := q.Get("summary") == "1"
	summary := make([]categorySummary, 0, len(u.categories))
	paths := map[string]categoryFile{}
	for name, files := range u.categories {
		summary = append(summary, categorySummary{name, len(files)})
		if !summaryOnly && (tag == "" || name == tag) {
			for _, file := range files {
				if strings.Contains(strings.ToLower(file.Name), search) {
					paths[file.Path] = file
				}
			}
		}
	}
	slices.SortFunc(summary, func(a, b categorySummary) int { return strings.Compare(a.Name, b.Name) })
	files := make([]deletedItem, 0, len(paths))
	raw := s
	raw.trash = nil
	trash := s.index()
	for _, file := range paths {
		if !raw.check(file.Path, true) {
			continue
		}
		i, err := raw.Lstat(file.Path)
		if err != nil || !regular(i) {
			continue
		}
		item := deletedItem{Entry: s.entry(file.Path, i)}
		item.Deleted = trash[inode(i)].Deleted
		for parent := path.Dir(file.Path); item.Deleted == 0 && parent != "."; parent = path.Dir(parent) {
			if dir, err := raw.Lstat(parent); err == nil {
				item.Deleted = trash[inode(dir)].Deleted
			}
		}
		files = append(files, item)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(struct {
		Categories []categorySummary
		Files      []deletedItem
	}{summary, files})
}

func (s Store) unlinkCategory(w http.ResponseWriter, r *http.Request, u *updates) {
	var op struct {
		Tag   string
		Files []ref
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&op) != nil || len(op.Files) == 0 || !(annotations{Tags: []string{op.Tag}}).valid() {
		http.Error(w, "카테고리와 선택한 파일을 확인하세요.", http.StatusBadRequest)
		return
	}
	u.write.Lock()
	defer u.write.Unlock()
	raw := s
	raw.trash = nil // Categories can be removed from files still in the trash.
	items, err := raw.roots(op.Files, true)
	if err != nil || slices.ContainsFunc(items, func(item selection) bool { return item.info.IsDir() }) {
		http.Error(w, stale.Error(), http.StatusConflict)
		return
	}
	var changed []string
	defer func() {
		if len(changed) > 0 {
			u.updateCategories(s, changed...)
			u.signal()
		}
	}()
	rewrite := rewriteTags(map[string]bool{op.Tag: true}, "")
	for i, item := range items {
		previous, err := raw.changeFileTags(item.ref, rewrite)
		if previous != nil {
			// A write can succeed before syncing the attribute reports an error.
			changed = append(changed, item.Path)
		}
		if err != nil {
			http.Error(w, fmt.Sprintf("%d개 처리 후 중단했습니다. 파일 상태와 저장소 권한을 확인하세요.", i), http.StatusConflict)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func rewriteTags(tags map[string]bool, name string) func(annotations) annotations {
	return func(a annotations) annotations {
		next := make([]string, 0, len(a.Tags))
		for _, tag := range a.Tags {
			if tags[tag] {
				if name != "" && !slices.Contains(a.Tags, name) {
					next = append(next, name)
				}
			} else {
				next = append(next, tag)
			}
		}
		if !slices.Equal(a.Tags, next) {
			a.Tags, a.Revision = next, rand.Text()
		}
		return a
	}
}

func (s Store) manageCategories(w http.ResponseWriter, r *http.Request, u *updates) {
	var op struct {
		Tags []string
		Name string // Empty means deletion.
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&op) != nil || len(op.Tags) == 0 ||
		(op.Name != "" && (len(op.Tags) != 1 || !(annotations{Tags: []string{op.Name}}).valid())) {
		http.Error(w, "선택한 카테고리와 새 이름을 확인하세요.", http.StatusBadRequest)
		return
	}
	u.write.Lock()
	defer u.write.Unlock()
	if u.categories == nil && u.updateCategories(s) != nil {
		http.Error(w, "카테고리 목록을 읽을 수 없습니다.", http.StatusInternalServerError)
		return
	}
	if op.Name != "" && len(u.categories[op.Tags[0]]) == 0 {
		http.Error(w, "카테고리가 사라졌습니다. 목록을 다시 확인하세요.", http.StatusConflict)
		return
	}
	if op.Name != "" && op.Name == op.Tags[0] {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if _, exists := u.categories[op.Name]; exists && op.Name != "" {
		http.Error(w, "같은 이름의 카테고리가 이미 있습니다.", http.StatusConflict)
		return
	}
	raw := s
	raw.trash = nil
	tags := make(map[string]bool, len(op.Tags))
	files := map[string]ref{}
	for _, tag := range op.Tags {
		if tags[tag] {
			continue
		}
		tags[tag] = true
		for _, file := range u.categories[tag] {
			if _, seen := files[file.Path]; seen {
				continue
			}
			if !raw.check(file.Path, true) {
				http.Error(w, stale.Error(), http.StatusConflict)
				return
			}
			i, err := raw.Lstat(file.Path)
			if err != nil || !regular(i) {
				http.Error(w, stale.Error(), http.StatusConflict)
				return
			}
			files[file.Path] = ref{file.Path, revision(i)}
		}
	}
	type previousTags struct {
		ref
		annotation *annotations
	}
	var applied []previousTags
	var changed []string
	defer func() {
		if len(changed) > 0 {
			u.updateCategories(s, changed...)
			u.signal()
		}
	}()
	rewrite := rewriteTags(tags, op.Name)
	for _, file := range files {
		previous, err := raw.changeFileTags(file, rewrite)
		if previous != nil {
			applied = append(applied, previousTags{file, previous})
			changed = append(changed, file.Path)
		}
		if err != nil {
			rollbackFailed := false
			for _, item := range slices.Backward(applied) {
				_, restoreErr := raw.changeFileTags(item.ref, func(a annotations) annotations {
					a.Tags, a.Revision = item.annotation.Tags, item.annotation.Revision
					return a
				})
				rollbackFailed = rollbackFailed || restoreErr != nil
			}
			message := "카테고리를 변경할 수 없습니다. 파일 상태와 저장소 권한을 확인하세요."
			if rollbackFailed {
				message = "일부 파일의 카테고리를 되돌릴 수 없습니다. 새로고침 후 목록을 확인하세요."
			}
			http.Error(w, message, http.StatusConflict)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
