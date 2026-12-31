package main

import (
	"crypto/rand"
	"encoding/json"
	"net"
	"net/http/httptest"
	"os"
	"testing"
)

func reservePort(t *testing.T) (net.Listener, int) {
	t.Helper()
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	return l, l.Addr().(*net.TCPAddr).Port
}

func TestSettingsRestart(t *testing.T) {
	dir, e := os.OpenRoot(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer dir.Close()
	l, port := reservePort(t)
	blocked, busy := reservePort(t)
	defer blocked.Close()
	l.Close()
	first := Setup{Path: t.TempDir(), Port: port}
	current, e := launch(dir, first)
	if e != nil {
		t.Fatal(e)
	}
	original := current.Config
	if e = current.store.WriteFile("keep.txt", []byte("unchanged"), 0600); e != nil {
		t.Fatal(e)
	}
	stage := func(s Setup) {
		t.Helper()
		if e := save(dir, "pending.json", s); e != nil {
			t.Fatal(e)
		}
	}
	restart := func() running {
		t.Helper()
		a, e := launch(dir, Setup{})
		if e != nil {
			t.Fatal(e)
		}
		return a
	}
	stage(Setup{Path: first.Path, Port: busy})
	saved, _, e := readConfig(dir, Setup{})
	if e != nil || saved != original {
		t.Fatal("staging changed active config")
	}
	current.close()
	checkFallback := func() {
		t.Helper()
		a := restart()
		defer a.close()
		if a.warning == "" || a.Config != original {
			t.Fatal("expected previous configuration")
		}
		if e := dir.Remove("pending.json"); e != nil {
			t.Fatal("failed candidate was discarded")
		}
	}
	checkFallback()
	for _, bad := range []Setup{
		{Path: first.Path, Port: 65536},
		{Path: first.Path, Port: port, Encrypted: true},
		{Path: first.Path + "/files", Port: port},
		{Path: t.TempDir() + "/missing", Port: port},
	} {
		stage(bad)
		checkFallback()
	}
	next := Setup{Path: t.TempDir(), Port: busy}
	blocked.Close()
	stage(next)
	a := restart()
	if a.warning != "" || a.Path != next.Path || a.Port != busy || a.ID == original.ID {
		t.Fatalf("switch failed: %s", a.warning)
	}
	if _, e := dir.Stat("pending.json"); !os.IsNotExist(e) {
		t.Fatal("pending not cleared")
	}
	h := handler(a.store, a.Port)
	for _, tc := range []struct{ port, status int }{{busy, 200}, {port, 403}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://"+loopback(tc.port)+"/api/health", nil))
		if w.Code != tc.status {
			t.Fatalf("port %d returned %d", tc.port, w.Code)
		}
	}
	a.close()
	a = restart()
	if a.Port != busy || a.Path != next.Path {
		t.Fatal("new settings did not persist")
	}
	a.close()
	stage(first)
	a = restart()
	defer a.close()
	data, e := a.store.ReadFile("keep.txt")
	if e != nil || string(data) != "unchanged" || a.Config != original {
		t.Fatal("original file or settings lost")
	}
}
func TestLegacyPort(t *testing.T) {
	dir, e := os.OpenRoot(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer dir.Close()
	if e = save(dir, "config.json", map[string]string{"Path": t.TempDir()}); e != nil {
		t.Fatal(e)
	}
	c, fresh, e := readConfig(dir, Setup{})
	if fresh || e != nil || c.Port != defaultPort {
		t.Fatal("legacy default")
	}
}

func TestLegacyPlainStoreGetsKey(t *testing.T) {
	profile, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer profile.Close()
	store, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	listener, port := reservePort(t)
	listener.Close()
	old := Config{Metadata: Metadata{ID: rand.Text()}, Path: store.Name(), Port: port}
	if err := store.Mkdir("files", 0700); err != nil {
		t.Fatal(err)
	}
	if err := save(store, marker, old.Metadata); err != nil {
		t.Fatal(err)
	}
	if err := save(profile, "config.json", old); err != nil {
		t.Fatal(err)
	}
	a, err := launch(profile, Setup{})
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	if a.store.key == nil || a.store.defaultEncrypted || a.Fingerprint == "" {
		t.Fatal("plain store did not get a validated key")
	}
	persisted, _, err := readConfig(profile, Setup{})
	if err != nil || persisted != a.Config {
		t.Fatalf("migrated config not persisted: %+v, %v", persisted, err)
	}
}

func TestFixedSignalingOrigin(t *testing.T) {
	dir, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	l, port := reservePort(t)
	l.Close()
	a, err := launch(dir, Setup{Path: t.TempDir(), Port: port})
	if err != nil {
		t.Fatal(err)
	}
	a.close()
	if a.Signal != "" {
		t.Fatal("WebRTC enabled by default")
	}
	for _, tc := range []struct{ saved, want string }{
		{"https://previous.example", "https://minicloud.hshim.dev"},
		{"http://127.0.0.1:9000", "https://minicloud.hshim.dev"},
		{"", ""},
	} {
		c := a.Config
		c.Signal = tc.saved
		if err := replaceJSON(dir, "config.json", c); err != nil {
			t.Fatal(err)
		}
		next, err := launch(dir, Setup{})
		if err != nil {
			t.Fatal(err)
		}
		next.close()
		saved, _, err := readConfig(dir, Setup{})
		if err != nil || next.Signal != tc.want || saved.Signal != tc.want || saved.ID != a.ID {
			t.Fatalf("wrong signaling migration for %q: %v", tc.saved, err)
		}
	}
}

func TestRetiredListenerSettings(t *testing.T) {
	dir, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	l, port := reservePort(t)
	l.Close()
	first, err := launch(dir, Setup{Path: t.TempDir(), Port: port})
	if err != nil {
		t.Fatal(err)
	}
	first.close()
	legacy := struct {
		Config
		Direct map[string]string
	}{first.Config, map[string]string{"BindIP": "192.0.2.1", "Certificate": "/missing.pem"}}
	if err := replaceJSON(dir, "config.json", legacy); err != nil {
		t.Fatal(err)
	}
	next, err := launch(dir, Setup{})
	if err != nil {
		t.Fatal(err)
	}
	defer next.close()
	if next.Config != first.Config || next.Signal != "" || next.listener.Addr().String() != loopback(port) {
		t.Fatal("upgrade changed storage or enabled remote access")
	}
	raw, err := dir.ReadFile("config.json")
	var saved map[string]json.RawMessage
	if err != nil || json.Unmarshal(raw, &saved) != nil || saved["Direct"] != nil {
		t.Fatal("obsolete listener settings were not removed")
	}
}
