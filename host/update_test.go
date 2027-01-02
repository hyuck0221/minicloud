package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

type releaseSource func(*http.Request) []byte

func (f releaseSource) RoundTrip(r *http.Request) (*http.Response, error) {
	data := f(r)
	return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data)), ContentLength: int64(len(data))}, nil
}

const exampleRelease = `{"tag_name":"host/v1.10.0","assets":[{"id":20,"name":"minicloud-host.zip","state":"uploaded"},{"id":21,"name":"minicloud-host.zip.sig","state":"uploaded"}]}`

func TestHostReleaseSelection(t *testing.T) {
	for _, tag := range []string{"1.2", "1.2.3.4", "01.2.3", "1.2.-1", "1.2.3-beta", "1.1000.0", "1.2.+2", "1.2.3\n"} {
		if versionNumber(tag) != -1 {
			t.Errorf("accepted %q", tag)
		}
	}
	pages := []string{
		`[` + strings.Repeat(`{"tag_name":"android/v7.0.0"},`, 97) +
			`{"tag_name":"host/v9.0.0","draft":true},{"tag_name":"host/v8.0.0","prerelease":true},{"tag_name":"host/v1.9.9"}]`,
		`[{"tag_name":"host/v2.0.0-rc1"},` + exampleRelease + `]`,
	}
	client := &http.Client{Transport: releaseSource(func(r *http.Request) []byte {
		i := 2 - len(pages)
		if len(pages) == 0 || r.URL.String() != fmt.Sprintf("%s?per_page=100&page=%d", releaseAPI, i+1) {
			t.Fatalf("unexpected release request %v", r.URL)
		}
		page := pages[0]
		pages = pages[1:]
		return []byte(page)
	})}
	got, err := latestHost(t.Context(), client)
	if err != nil || got != (hostRelease{"1.10.0", 20, 21}) {
		t.Fatal(got, err)
	}
	for _, feed := range []string{`[]`, `[{"tag_name":"host/v2.0.0"}]`, `null`, `invalid`} {
		client.Transport = releaseSource(func(*http.Request) []byte { return []byte(feed) })
		if _, err := latestHost(t.Context(), client); err == nil {
			t.Fatalf("accepted %s", feed)
		}
	}
}

func TestHostReleaseSignature(t *testing.T) {
	key, secret, _ := ed25519.GenerateKey(rand.Reader)
	data := []byte("signed ZIP")
	sig := ed25519.Sign(secret, data)
	client := &http.Client{Transport: releaseSource(func(r *http.Request) []byte {
		switch r.URL.String() {
		case releaseAPI + "/assets/20":
			return data
		case releaseAPI + "/assets/21":
			return sig
		default:
			t.Fatal(r.URL)
			return nil
		}
	})}
	release := hostRelease{"1.10.0", 20, 21}
	if _, err := release.download(t.Context(), client, key); err != nil {
		t.Fatal(err)
	}
	data[0] ^= 1
	if _, err := release.download(t.Context(), client, key); err == nil {
		t.Fatal("accepted modified archive")
	}
	data[0] ^= 1
	if _, err := release.download(t.Context(), client, nil); err == nil {
		t.Fatal("accepted missing key")
	}
}

func TestRemoteUpdateWithUploads(t *testing.T) {
	dir, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	phone := device{ID: "phone", Remember: true}
	s := &session{device: phone, secret: []byte(rand.Text()), ctx: ctx, stop: stop, seen: map[string]int64{}, expires: time.Now().Add(time.Hour)}
	auth := &devices{dir: dir, file: "devices.json", registry: registry{Keys: map[string]device{phone.ID: phone}}, active: map[string]*session{"tab": s}, wake: make(chan struct{}, 1)}
	changes := &updates{next: make(chan struct{})}
	u := newHostUpdater(auth, &changes.queue, Config{Port: defaultPort})
	changes.installer = u
	u.key, _, _ = ed25519.GenerateKey(rand.Reader)
	download, proceed := make(chan struct{}), make(chan struct{})
	u.client = &http.Client{Transport: releaseSource(func(req *http.Request) []byte {
		if req.URL.Path == "/repos/hyuck0221/minicloud/releases" {
			return []byte("[" + exampleRelease + "]")
		}
		if strings.HasSuffix(req.URL.Path, "/21") {
			close(download)
			select {
			case <-proceed:
			case <-t.Context().Done():
			}
		}
		return []byte("invalid signature")
	})}
	store := Store{Root: dir, trash: new(trashStore)}
	h := authenticatedFiles(store, changes, auth)
	post := func(path, body string, status int) {
		t.Helper()
		uri := "/api/" + path
		sig, data := sealedPost(t, s.secret, uri, []byte(body))
		req := httptest.NewRequest("POST", uri, bytes.NewReader(data))
		req.Header.Set("Authorization", sig)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != status || status == 200 && w.Header().Get("X-Minicloud-Sealed") != "age" {
			t.Fatalf("POST %s: %d want %d", path, w.Code, status)
		}
	}
	wait := func(status string) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for u.snapshot(s).Status != status {
			select {
			case <-auth.wake:
			case <-deadline:
				t.Fatalf("waiting for %s, got %+v", status, u.snapshot(s))
			}
		}
	}
	post("update/check", "{}", 403)
	post("update/install", `{"Version":"1.10.0"}`, 403)
	auth.decide(decision{"allow-update", phone.ID})
	_, connected, _ := auth.report()
	if len(connected) != 1 || !connected[0].CanUpdate || !connected[0].Registered {
		t.Fatal(connected)
	}
	post("update/check", "{}", 200)
	wait("ready")
	post("update/install", `{"Version":"2.0.0"}`, 409)
	post("queue", `[{"Name":"first.txt","Size":2},{"Name":"second.txt","Size":1}]`, 200)
	q := &changes.queue
	q.mu.Lock()
	first, second := q.jobs[0].ID, q.jobs[1].ID
	q.mu.Unlock()
	post("upload?id="+first+"&offset=0", "a", 202)
	post("update/install", `{"Version":"1.10.0"}`, 200)
	post("update/install", `{"Version":"1.10.0"}`, 409)
	post("upload?id="+first+"&offset=1", "b", 201)
	if u.snapshot(s).Status != "waiting" {
		t.Fatal("started with pending ticket")
	}
	post("cancel?id="+second, "", 204)
	select {
	case <-download:
	case <-time.After(5 * time.Second):
		t.Fatal("did not start after last ticket")
	}
	post("queue", `[{"Name":"too-late"}]`, 503)
	close(proceed)
	wait("failed")
	if data, err := dir.ReadFile("first.txt"); err != nil || string(data) != "ab" {
		t.Fatal("upload lost", err)
	}
	post("queue", `[{"Name":"after-failure"}]`, 200)
	post("update/install", `{"Version":"1.10.0"}`, 200)
	auth.decide(decision{"deny-update", phone.ID})
	q.drop(s)
	wait("failed")
	if state := u.snapshot(s); state.CanUpdate || state.Message != deniedUpdate.Error() {
		t.Fatal(state)
	}
	var saved registry
	raw, err := dir.ReadFile(auth.file)
	if err != nil || json.Unmarshal(raw, &saved) != nil || saved.Keys[phone.ID].CanUpdate {
		t.Fatal("permission not persisted")
	}
	auth.decide(decision{"revoke", phone.ID})
	post("update/check", "{}", 401)
}
