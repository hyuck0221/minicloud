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
				s.defaultEncrypted = true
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
			categories := func(tag string) ([]categorySummary, []deletedItem) {
				t.Helper()
				var result struct {
					Categories []categorySummary
					Files      []deletedItem
				}
				body := call("GET", "categories?tag="+url.QueryEscape(tag), nil, 200).Body
				if err := json.NewDecoder(body).Decode(&result); err != nil {
					t.Fatal(err)
				}
				return result.Categories, result.Files
			}
			summary, files := categories("업무")
			if len(summary) != 2 || len(files) != 2 || summary[0].Count != 2 {
				t.Fatalf("expected tags on both copies: %+v, %+v", summary, files)
			}
			disk, err := s.ReadFile(categoryIndexFile)
			if err != nil || bytes.Contains(disk, []byte("업무")) != (mode == "plain") {
				t.Fatal("category index was not stored in the selected mode", err)
			}
			call("GET", "download?path="+categoryIndexFile, nil, 400)
			call("POST", "change", operation{Action: "delete", Files: []ref{{"copies", version("copies")}}}, 204)
			_, files = categories("업무")
			for _, item := range files {
				if (item.Deleted != 0) != (item.Path == "copies/new.txt") {
					t.Fatalf("wrong inherited trash state: %+v", item)
				}
			}
			rename := func(from, to string, status int) {
				t.Helper()
				call("POST", "categories/manage", map[string]any{"Tags": []string{from}, "Name": to}, status)
			}
			rename("계획", "업무", 409)
			rename("계획", "새 계획", 204)
			_, files = categories("계획")
			if len(files) != 0 {
				t.Fatalf("old category still exists after rename: %+v", files)
			}
			_, files = categories("새 계획")
			if len(files) != 2 || (files[0].Deleted != 0) == (files[1].Deleted != 0) {
				t.Fatalf("rename did not reach both active and trashed files: %+v", files)
			}
			rename("새 계획", "계획", 204)
			trashRef := func() ref {
				t.Helper()
				var items []deletedItem
				if err := json.NewDecoder(call("GET", "trash", nil, 200).Body).Decode(&items); err != nil || len(items) != 1 {
					t.Fatalf("expected a single trash item: %+v, %v", items, err)
				}
				return ref{items[0].Path, items[0].Version}
			}
			call("POST", "change", operation{Action: "restore", Files: []ref{trashRef()}}, 204)
			_, files = categories("업무")
			for _, item := range files {
				if item.Deleted != 0 {
					t.Fatalf("item is still marked as trashed after restore: %+v", item)
				}
			}
			call("POST", "change", operation{Action: "delete", Files: []ref{{"copies", version("copies")}}}, 204)
			call("POST", "change", operation{Action: "purge", Files: []ref{trashRef()}}, 204)
			summary, files = categories("업무")
			if len(summary) != 2 || summary[0].Count != 1 || len(files) != 1 || files[0].Path != "new.txt" {
				t.Fatalf("expected only original after purging a folder: %+v, %+v", summary, files)
			}
			call("POST", "change", operation{Action: "delete", Files: []ref{{"new.txt", version("new.txt")}}}, 204)
			call("POST", "categories/unlink", map[string]any{
				"Tag": "계획", "Files": []ref{{"new.txt", version("new.txt")}},
			}, 204)
			summary, files = categories("계획")
			if len(summary) != 1 || summary[0].Name != "업무" || len(files) != 0 {
				t.Fatalf("unlinked the wrong category: %+v, %+v", summary, files)
			}
			call("POST", "change", operation{Action: "restore", Files: []ref{trashRef()}}, 204)
			var remaining annotations
			if err := json.NewDecoder(call("GET", annotationURL("new.txt"), nil, 200).Body).Decode(&remaining); err != nil || remaining.Memo != a.Memo || strings.Join(remaining.Tags, ",") != "업무" {
				t.Fatalf("unlink changed the memo or other tags: %+v, %v", remaining, err)
			}
			call("POST", "categories/manage", map[string]any{"Tags": []string{"업무", "계획"}}, 204)
			summary, files = categories("업무")
			if len(summary) != 0 || len(files) != 0 {
				t.Fatalf("deleted categories remain: %+v, %+v", summary, files)
			}
			if err := json.NewDecoder(call("GET", annotationURL("new.txt"), nil, 200).Body).Decode(&remaining); err != nil || remaining.Memo != a.Memo || len(remaining.Tags) != 0 {
				t.Fatalf("category deletion affected other data: %+v, %v", remaining, err)
			}
			call("POST", "change", operation{Action: "delete", Files: []ref{{"new.txt", version("new.txt")}}}, 204)
			call("POST", "change", operation{Action: "purge", Files: []ref{trashRef()}}, 204)
			summary, files = categories("업무")
			if len(summary) != 0 || len(files) != 0 {
				t.Fatalf("expected empty categories to be removed: %+v, %+v", summary, files)
			}
		})
	}
}
