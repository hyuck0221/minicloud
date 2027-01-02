package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Exercise real same-volume bundle exchange without touching a user's app or
// Keychain. The shell fixtures stand in for the launching Swift processes.
func TestAppReplacement(t *testing.T) {
	for _, tc := range []struct {
		name, version, launch, want string
	}{
		{"ready", hostVersion, "exec /bin/sleep 4", "updated"},
		{"exited", hostVersion, "exit 1", "rollback"},
		{"wrong server version", "2.0.1", "exec /bin/sleep 4", "rollback"},
		{"different instance", hostVersion, "exec /bin/sleep 4", "rollback"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			listener, port := reservePort(t)
			tmp := t.TempDir()
			proof := filepath.Join(tmp, "probe")
			t.Setenv("MINICLOUD_TEST_PROBE", proof)
			srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				probe, _ := os.ReadFile(proof)
				if tc.name != "different instance" && len(probe) > 0 && strings.TrimSpace(string(probe)) == r.Header.Get("X-Minicloud-Probe") {
					w.Header().Set("X-Minicloud-Version", hostVersion)
				}
				io.WriteString(w, "minicloud-ok")
			})}
			go srv.Serve(listener)
			defer srv.Close()

			s := stagedHost{app: filepath.Join(tmp, "minicloud.app"), dir: filepath.Join(tmp, ".minicloud-update-test"), version: tc.version}
			result := filepath.Join(tmp, "result")
			t.Setenv("MINICLOUD_TEST_MARK", result)
			app := func(bundle, name, command string) {
				t.Helper()
				bin := filepath.Join(bundle, "Contents/MacOS")
				if err := os.MkdirAll(bin, 0700); err != nil {
					t.Fatal(err)
				}
				script := "#!/bin/sh\necho " + name + "-$MINICLOUD_UPDATE_RESULT > \"$MINICLOUD_TEST_MARK\"\n" + command + "\n"
				if err := os.WriteFile(filepath.Join(bin, "minicloud"), []byte(script), 0700); err != nil {
					t.Fatal(err)
				}
			}
			app(s.app, "old", "exit 0")
			if tc.name != "exited" {
				tc.launch = "echo \"$MINICLOUD_UPDATE_PROBE\" > \"$MINICLOUD_TEST_PROBE\"\n" + tc.launch
			}
			app(filepath.Join(s.dir, "minicloud.app"), "new", tc.launch)
			if err := s.replace(port, time.Second); err != nil {
				t.Fatal(err)
			}
			want := "new-updated\n"
			if tc.want == "rollback" {
				want = "old-rollback\n"
			}
			deadline := time.Now().Add(3 * time.Second)
			for {
				data, _ := os.ReadFile(result)
				if string(data) == want {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("launcher reported %q, want %q", data, want)
				}
				time.Sleep(10 * time.Millisecond)
			}
			if _, err := os.Stat(s.dir); !os.IsNotExist(err) {
				t.Fatal("update staging area remained")
			}
			if _, err := os.Stat(s.app); err != nil {
				t.Fatal("app missing", err)
			}
		})
	}
}

func TestInstallerHealthProbe(t *testing.T) {
	t.Setenv("MINICLOUD_UPDATE_PROBE", "this-boot")
	listener, port := reservePort(t)
	srv := &http.Server{Handler: webHandler(port, http.NotFoundHandler())}
	go srv.Serve(listener)
	defer srv.Close()
	if healthy(port, hostVersion, "") || healthy(port, hostVersion, "other") || !healthy(port, hostVersion, "this-boot") {
		t.Fatal("health check did not identify the new server")
	}
}
