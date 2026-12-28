package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"filippo.io/age"
)

func TestFileAnnotations(t *testing.T) {
	for _, mode := range []string{"plain", "encrypted"} {
		t.Run(mode, func(t *testing.T) {
			root, err := os.OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			s := Store{Root: root, trash: new(trashStore)}
			if mode == "encrypted" {
				s.key, err = age.GenerateX25519Identity()
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := s.stage("old.txt", strings.NewReader("file content"), func(tmp string) error {
				return s.Rename(tmp, "old.txt")
			}); err != nil {
				t.Fatal(err)
			}
			version := func(p string) string {
				i, err := s.Lstat(p)
				if err != nil {
					t.Fatal(err)
				}
				return revision(i)
			}
			h := handler(s, defaultPort, "")
			call := func(method, path string, body any, want int) *httptest.ResponseRecorder {
				t.Helper()
				data, err := json.Marshal(body)
				if err != nil {
					t.Fatal(err)
				}
				r := httptest.NewRequest(method, "http://"+address+"/api/"+path, bytes.NewReader(data))
				r.Header.Set("X-Minicloud", "1")
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != want {
					t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, want, w.Body)
				}
				return w
			}
			annotationURL := func(p string) string {
				return "annotations?" + url.Values{"path": {p}, "v": {version(p)}}.Encode()
			}
			p := annotationURL("old.txt")
			if body := call("GET", p, nil, 200).Body.String(); !strings.Contains(body, `"tags":[]`) {
				t.Fatalf("expected empty tags: %s", body)
			}
			a := annotations{Memo: "비공개 메모\n두 번째 줄", Tags: []string{"업무", "계획"}}
			call("POST", p, a, 200)
			call("POST", p, a, 409) // A stale client cannot overwrite a newer save.
			call("GET", "annotations?path=../old.txt", nil, 409)
			f, err := s.Open("old.txt")
			if err != nil {
				t.Fatal(err)
			}
			raw, err := annotationBytes(f)
			f.Close()
			if err != nil || bytes.Contains(raw, []byte("비공개 메모")) != (mode == "plain") {
				t.Fatal("annotations were not stored in the selected mode", err)
			}
			text := "edited content"
			call("POST", "change", operation{Action: "edit", Name: "new.txt", Text: &text, Files: []ref{{"old.txt", version("old.txt")}}}, 204)
			if err := s.Mkdir("copies", 0700); err != nil {
				t.Fatal(err)
			}
			call("POST", "change", operation{Action: "copy", Dest: "copies", Files: []ref{{"new.txt", version("new.txt")}}}, 204)
			h = handler(s, defaultPort, "")
			for _, file := range []string{"new.txt", "copies/new.txt"} {
				var got annotations
				body := call("GET", annotationURL(file), nil, 200).Body
				if err := json.NewDecoder(body).Decode(&got); err != nil || got.Memo != a.Memo || strings.Join(got.Tags, ",") != "업무,계획" {
					t.Fatalf("annotation missing after file change: %+v, %v", got, err)
				}
			}
		})
	}
}
