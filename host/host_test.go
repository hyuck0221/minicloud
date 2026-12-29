package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"testing"

	"filippo.io/age"
	"golang.org/x/sys/unix"
)

var address = loopback(defaultPort)

func initialize(dir *os.Root, s Setup) (Config, Store, error) {
	c, fresh, e := readConfig(dir, s)
	if e != nil {
		return c, Store{}, e
	}
	c, store, e := openStore(c, fresh)
	if e == nil && fresh {
		e = save(dir, "config.json", c)
	}
	return c, store, e
}

type interrupted struct{}

func (interrupted) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestFiles(t *testing.T) {
	for _, encrypted := range []bool{false, true} {
		t.Run(map[bool]string{true: "encrypted", false: "plain"}[encrypted], func(t *testing.T) {
			root, e := os.OpenRoot(t.TempDir())
			if e != nil {
				t.Fatal(e)
			}
			defer root.Close()
			s := Store{Root: root, trash: new(trashStore)}
			if encrypted {
				s.defaultEncrypted = true
				s.key, e = age.GenerateX25519Identity()
				if e != nil {
					t.Fatal(e)
				}
			}
			h := handler(s, defaultPort, "")
			call := func(method, url string, body []byte, status int) *httptest.ResponseRecorder {
				t.Helper()
				r := httptest.NewRequest(method, "http://"+address+"/api/"+url, bytes.NewReader(body))
				r.Header.Set("X-Minicloud", "1")
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != status {
					t.Fatalf("%s got %d want %d", url, w.Code, status)
				}
				return w
			}
			call("GET", "files", nil, 200)
			call("POST", "login", nil, 404)
			call("POST", "logout", nil, 404)
			call("POST", "folder?name=docs", nil, 201)
			if e = root.Symlink(t.TempDir(), "escape"); e != nil {
				t.Fatal(e)
			}
			if e = root.Symlink("docs", "alias"); e != nil {
				t.Fatal(e)
			}
			for _, p := range []string{"..", "%2Fetc", "docs%2F..", "escape", "alias", ".upload-x"} {
				call("GET", "files?path="+p, nil, 400)
				call("POST", "queue", []byte(`[{"name":"file","path":"`+p+`"}]`), 400)
			}
			call("POST", "folder?name=..%2Fescape", nil, 400)
			data := bytes.Repeat([]byte("abc12345"), 1<<17)
			if e = s.stage("docs/incomplete", io.MultiReader(bytes.NewReader(data), interrupted{}), func(string) error { t.Fatal("published"); return nil }); e == nil {
				t.Fatal("accepted interrupted stream")
			}
			entries, e := os.ReadDir(root.Name() + "/docs")
			if e != nil || len(entries) > 0 {
				t.Fatal("incomplete file remained")
			}
			upload := func(p string, body []byte, status int) {
				d := path.Dir(p)
				if d == "." {
					d = ""
				}
				b, _ := json.Marshal([]ticket{{Name: path.Base(p), Path: d, Size: int64(len(body))}})
				var ids []string
				json.Unmarshal(call("POST", "queue", b, 200).Body.Bytes(), &ids)
				call("POST", "upload?id="+url.QueryEscape(ids[0]), body, status)
			}
			upload("docs/file", data, 201)
			upload("docs/file", nil, 409)
			upload("empty", nil, 201)
			call("GET", "download?path=empty", nil, 200)
			if !bytes.Contains(call("GET", "files?q=FILE", nil, 200).Body.Bytes(), []byte("docs/file")) {
				t.Fatal("search")
			}
			disk, e := root.ReadFile("docs/file")
			if e != nil || bytes.Contains(disk, data[:256]) == encrypted {
				t.Fatal("disk format")
			}
			if !bytes.Equal(call("GET", "download?path=docs/file", nil, 200).Body.Bytes(), data) {
				t.Fatal("download mismatch")
			}
			// Exercise the same trash flows for ciphertext and plaintext.
			change := func(action string, status int, paths ...string) {
				t.Helper()
				op := operation{Action: action}
				for _, p := range paths {
					i, e := s.Lstat(p)
					if e != nil {
						t.Fatal(e)
					}
					v := revision(i)
					if action != "delete" {
						v = s.index()[inode(i)].Version
					}
					op.Files = append(op.Files, ref{p, v})
				}
				b, _ := json.Marshal(op)
				call("POST", "change", b, status)
			}
			change("delete", 204, "docs/file")
			var flag [1]byte
			if _, err := unix.Getxattr(root.Name()+"/docs/file", deletionFlag, flag[:]); err != nil || flag[0] != 1 {
				t.Fatal("missing deletion flag", err)
			}
			if after, e := s.ReadFile("docs/file"); e != nil || !bytes.Equal(after, disk) {
				t.Fatal("body changed")
			}
			call("GET", "download?path=docs/file", nil, 400)
			call("GET", "preview?path=docs/file", nil, 400)
			call("GET", "archive?item=docs/file", nil, 400)
			call("GET", "download?path=.trash.json", nil, 400)
			upload("docs/file", data, 409)
			if len(bytes.TrimSpace(call("GET", "files?q=file", nil, 200).Body.Bytes())) != 2 {
				t.Fatal("leaked in search")
			}
			copied, e := s.tree("docs", false)
			if e != nil || len(copied) != 1 {
				t.Fatal("leaked in folder copy or ZIP")
			}
			change("delete", 204, "docs")
			s.trash = new(trashStore)
			if e = s.loadTrash(); e != nil {
				t.Fatal(e)
			}
			h = handler(s, defaultPort, "")
			call("GET", "files?path=docs", nil, 400)
			var list []deletedItem
			if json.Unmarshal(call("GET", "trash", nil, 200).Body.Bytes(), &list) != nil || len(list) != 2 {
				t.Fatal("bad trash list after reload")
			}
			change("restore", 409, "docs/file")
			change("restore", 204, "docs", "docs/file")
			if _, err := unix.Getxattr(root.Name()+"/docs/file", deletionFlag, flag[:]); !errors.Is(err, unix.ENOATTR) {
				t.Fatal("flag remained")
			}
			if !bytes.Equal(call("GET", "download?path=docs/file", nil, 200).Body.Bytes(), data) {
				t.Fatal("restore mismatch")
			}
			if encrypted {
				disk[len(disk)-1] ^= 1
				if e = root.WriteFile("docs/file", disk, 0600); e != nil {
					t.Fatal(e)
				}
				call("GET", "download?path=docs/file", nil, 422)
			}
			change("delete", 204, "docs/file")
			change("delete", 204, "docs")
			change("purge", 204, "docs")
			if _, err := s.Lstat("docs"); !os.IsNotExist(err) || len(s.index()) != 0 {
				t.Fatal("incomplete purge")
			}

		})
	}
}
func TestSetup(t *testing.T) {
	profile := func() *os.Root {
		r, e := os.OpenRoot(t.TempDir())
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { r.Close() })
		return r
	}
	dir := profile()
	setup := Setup{Path: t.TempDir()}
	if e := os.Chmod(setup.Path, 0500); e != nil {
		t.Fatal(e)
	}
	if _, _, e := initialize(dir, setup); !errors.Is(e, storageError) {
		t.Fatalf("read-only: %v", e)
	}
	if e := os.Chmod(setup.Path, 0700); e != nil {
		t.Fatal(e)
	}
	if _, e := dir.Stat("config.json"); !os.IsNotExist(e) {
		t.Fatal("saved invalid config")
	}
	_, s, e := initialize(dir, setup)
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = initialize(dir, Setup{}); e == nil {
		t.Fatal("duplicate")
	}
	s.Close()
	s.lock.Close()
	setup.Encrypted = true
	if _, _, e = initialize(profile(), setup); e == nil {
		t.Fatal("mode change")
	}
	_, s, e = initialize(dir, Setup{})
	if e != nil {
		t.Fatal(e)
	}
	s.Close()
	s.lock.Close()
}
func TestAccessBoundary(t *testing.T) {
	root, e := os.OpenRoot(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	for _, tc := range []struct {
		host, origin, proxy, site string
		status                    int
	}{
		{address, "", "", "none", 200},
		{address, "http://" + address, "", "same-origin", 200},
		{address, "https://external.invalid", "", "", 403},
		{address, "", "", "cross-site", 403},
		{"unknown.invalid", "", "", "", 403},
		{"private.invalid", "https://private.invalid", "private.invalid", "same-origin", 200},
	} {
		r := httptest.NewRequest("GET", "http://"+tc.host+"/api/files", nil)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Sec-Fetch-Site", tc.site)
		w := httptest.NewRecorder()
		handler(Store{Root: root}, defaultPort, tc.proxy).ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Errorf("%v got %d", tc, w.Code)
		}
	}
}

func TestQueueAndMutations(t *testing.T) {
	root, e := os.OpenRoot(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	h := handler(Store{Root: root}, defaultPort, "")
	call := func(method, u string, body []byte, status int) []byte {
		t.Helper()
		r := httptest.NewRequest(method, "http://"+address+"/api/"+u, bytes.NewReader(body))
		r.Header.Set("X-Minicloud", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s status %d expected %d", u, w.Code, status)
		}
		return w.Body.Bytes()
	}
	var ids []string
	json.Unmarshal(call("POST", "queue", []byte(`[{"name":"a.txt","size":3},{"name":"b"},{"name":"c"}]`), 200), &ids)
	call("GET", "turn?id="+ids[2], nil, 202)
	call("POST", "upload?id="+ids[1], nil, 409)
	call("POST", "cancel?id="+ids[1], nil, 204)
	call("POST", "upload?id="+ids[0], []byte("abc"), 201)
	call("GET", "turn?id="+ids[2], nil, 200)
	call("POST", "cancel?id="+ids[2], nil, 204)
	call("POST", "upload?id="+ids[2], nil, 409)
	info, _ := root.Lstat("a.txt")
	v := revision(info)
	// Legacy replacement requests must never overwrite a stored file.
	payload, _ := json.Marshal([]map[string]any{{"Name": "a.txt", "Size": 3, "Replace": v}})
	json.Unmarshal(call("POST", "queue", payload, 200), &ids)
	call("POST", "upload?id="+ids[0], []byte("xyz"), 409)
	call("POST", "change", []byte(`{"Action":"delete","Files":[{"Path":"a.txt","Version":"old"}]}`), 409)
	change := func(action, dest, name string, status int) {
		t.Helper()
		body, _ := json.Marshal(operation{Action: action, Dest: dest, Name: name, Files: []ref{{"a.txt", v}}})
		call("POST", "change", body, status)
	}
	change("rename", "", "../bad", 400)
	change("copy", "..", "", 400)
	change("move", "/", "", 400)
	if e := root.Symlink(t.TempDir(), "outside"); e != nil {
		t.Fatal(e)
	}
	change("move", "outside", "", 400)
	call("GET", "preview?path=outside/a.txt", nil, 400)
	call("GET", "archive?item=a.txt&item=../bad", nil, 400)
	call("POST", "folder?name=dest", nil, 201)
	change("copy", "dest", "", 204)
	change("move", "dest", "", 409)
	change("rename", "", "b.txt", 204)
	if b := call("GET", "download?path=dest/a.txt", nil, 200); string(b) != "abc" {
		t.Fatal("bad copy")
	}
	text := "edited"
	edit := func(name string, status int) {
		t.Helper()
		body, _ := json.Marshal(operation{Action: "edit", Name: name, Text: &text, Files: []ref{{"b.txt", v}}})
		call("POST", "change", body, status)
	}
	edit("../bad.txt", 400)
	edit("edited.txt", 204)
	if got := call("GET", "download?path=edited.txt", nil, 200); string(got) != text {
		t.Fatal("combined rename and edit failed")
	}
	edit("another.txt", 409)
}
