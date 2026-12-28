package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"testing"
)

func TestFolderSelection(t *testing.T) {
	root, e := os.OpenRoot(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	s := Store{Root: root, trash: new(trashStore)}
	for _, dir := range []string{"folder/child/empty", "dest"} {
		if e = root.MkdirAll(dir, 0700); e != nil {
			t.Fatal(e)
		}
	}
	if e = root.WriteFile("folder/child/item", []byte("data"), 0600); e != nil {
		t.Fatal(e)
	}
	refs := func(paths ...string) []ref {
		t.Helper()
		var result []ref
		for _, p := range paths {
			i, err := root.Lstat(p)
			if err != nil {
				t.Fatal(err)
			}
			result = append(result, ref{p, revision(i)})
		}
		return result
	}
	u := &updates{next: make(chan struct{})}
	change := func(action, dest string, status int, paths ...string) {
		t.Helper()
		body, _ := json.Marshal(operation{Action: action, Dest: dest, Files: refs(paths...)})
		w := httptest.NewRecorder()
		s.change(w, httptest.NewRequest("POST", "/api/change", bytes.NewReader(body)), u)
		if w.Code != status {
			t.Fatalf("%s: %d %s", action, w.Code, w.Body.String())
		}
	}
	change("copy", "folder", 409, "folder")
	change("move", "folder/child", 409, "folder")
	u.uploading = "folder/child"
	change("delete", "", 409, "folder")
	u.uploading = ""
	change("copy", "dest", 204, "folder/child/item", "folder", "folder/child")
	if _, err := root.Lstat("dest/item"); !os.IsNotExist(err) {
		t.Fatal("child duplicated")
	}
	w := httptest.NewRecorder()
	s.archive(w, httptest.NewRequest("GET", "/api/archive?item=dest/folder&item=dest/folder/child", nil))
	z, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil || len(z.File) != 4 {
		t.Fatalf("archive: %v", err)
	}
	if _, err = z.Open("dest/folder/child/empty"); err != nil {
		t.Fatal(err)
	}
	change("delete", "", 204, "dest/folder", "dest/folder/child")
	if _, err = root.Lstat("dest/folder"); err != nil || s.check("dest/folder", false) {
		t.Fatal("folder should be hidden in place")
	}
	if e = root.Symlink(t.TempDir(), "folder/link"); e != nil {
		t.Fatal(e)
	}
	change("copy", "dest", 409, "folder")
	change("delete", "", 409, "folder")
	if _, err = root.Lstat("folder/child/item"); err != nil {
		t.Fatal("partial delete")
	}
}
