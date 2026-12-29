package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSearch(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	s := Store{Root: root, trash: new(trashStore)}
	u := &updates{next: make(chan struct{})}
	h := serveFiles(s, defaultPort, "", u)
	for _, bounds := range []string{"min=5&max=5", "min=6&max=5", "min=-1&max=5"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://"+address+"/api/search?"+bounds, nil))
		if w.Code != 400 {
			t.Fatalf("invalid bounds accepted: %s", bounds)
		}
	}
	call := func(endpoint, body string) searchPage {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, "http://"+address+"/api/"+endpoint, strings.NewReader(body))
		r.Header.Set("X-Minicloud", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code >= 300 {
			t.Fatalf("%s %d %s", endpoint, w.Code, w.Body)
		}
		var page searchPage
		if w.Code == 200 && json.Unmarshal(w.Body.Bytes(), &page) != nil {
			t.Fatal(w.Body)
		}
		return page
	}
	add := func(p string) {
		if err := root.WriteFile(p, []byte("data"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	root.Mkdir("여행", 0700)
	add("여행/제주_2025_정산.PDF")
	add("한글.txt")
	add("제주.txt")
	add(".secret")
	query := func(q string) searchPage { return call("search?q="+url.QueryEscape(q), "") }
	for _, q := range []string{"제주 정산", "정산 제주", "여행 정산", "제주 pdf", "ㅈㅈ ㅈㅅ", "한글", "ㅎㄱ"} {
		if query(q).Total != 1 {
			t.Fatal(q)
		}
	}
	if query("제주").Files[0].Name != "제주.txt" || query("secret").Total != 0 {
		t.Fatal("rank or hidden")
	}
	for p, n := range map[string]int{"type=document&ext=.PDF": 1, "scope=direct": 3, "path=여행": 1, "min=4&max=5": 3, "min=5": 0, "max=4": 0, "since=1": 4, "before=1": 0, "type=folder": 1} {
		if got := call("search?"+p, "").Total; got != n {
			t.Fatalf("%s got %d", p, got)
		}
	}
	f := query("정산").Files[0]
	if call("search", fmt.Sprintf("[\"%s\"]", strings.Split(f.Version, "-")[0])).Total != 1 {
		t.Fatal("star")
	}
	call("folder?name=created", "{}")
	if query("created").Total != 1 {
		t.Fatal("mkdir")
	}
	mutate := func(action string, e Entry) {
		b, _ := json.Marshal(operation{Action: action, Files: []ref{{e.Path, e.Version}}, Name: "new.pdf", Dest: "created"})
		call("change", string(b))
	}
	mutate("rename", f)
	if query("정산").Total != 0 || query("new").Total != 1 {
		t.Fatal("rename")
	}
	mutate("move", query("여행").Files[0])
	if query("created new").Total != 1 {
		t.Fatal("move")
	}
	mutate("delete", query("여행").Files[0])
	if query("new").Total != 0 {
		t.Fatal("trash")
	}
	_, _, _, err = u.search.reconcile(s)
	if err != nil || query("new").Total != 0 {
		t.Fatal("trash during scan")
	}
	for _, item := range s.index() {
		mutate("restore", item.Entry)
	}
	if query("new").Total != 1 {
		t.Fatal("restore")
	}
	for j := 0; j < 113; j++ {
		add(fmt.Sprintf("test%03d.zip", j))
	}
	_, _, changed, err := u.search.reconcile(s)
	if err != nil || !changed {
		t.Fatal("external changes")
	}
	for k := 0; k < 3; k++ {
		result := call(fmt.Sprintf("search?type=archive&sort=Name&page=%d", k), "")
		if result.Total != 113 || len(result.Files) != min(50, 113-50*k) {
			t.Fatal(result)
		}
		for j, e := range result.Files {
			if e.Name != fmt.Sprintf("test%03d.zip", 50*k+j) {
				t.Fatal(e.Name)
			}
		}
	}
}

// Opt in because creating and removing 100k real files takes time.
func TestLargeSearch(t *testing.T) {
	if os.Getenv("MINICLOUD_LARGE_TEST") != "1" {
		t.Skip()
	}
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	s := Store{Root: root, trash: new(trashStore)}
	for j := 0; j < 100; j++ {
		d := fmt.Sprintf("여행%03d", j)
		if err := root.Mkdir(d, 0700); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 1000; i++ {
			if err := root.WriteFile(fmt.Sprintf("%s/제주_%03d_정산.pdf", d, i), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	u := &updates{next: make(chan struct{})}
	h := serveFiles(s, defaultPort, "", u)
	for j := 0; j < 2; j++ {
		start := time.Now()
		_, count, changed, err := u.search.reconcile(s)
		if err != nil || count != 100000 || changed != (j == 0) {
			t.Fatalf("%v %d %t", err, count, changed)
		}
		t.Log("scan", j, time.Since(start))
	}
	for q, want := range map[string]int{"제주 정산": 100000, "여행019 ㅈㅅ": 1000, "missing": 0} {
		var times []time.Duration
		var bytes int
		for range 9 {
			w := httptest.NewRecorder()
			r := httptest.NewRequest("GET", "http://"+address+"/api/search?q="+url.QueryEscape(q), nil)
			start := time.Now()
			h.ServeHTTP(w, r)
			times = append(times, time.Since(start))
			var page searchPage
			bytes = w.Body.Len()
			if json.Unmarshal(w.Body.Bytes(), &page) != nil || page.Total != want || len(page.Files) != min(want, 50) {
				t.Fatal(w.Code, page.Total)
			}
		}
		slices.Sort(times)
		t.Log(q, times[4], bytes)
	}
}
