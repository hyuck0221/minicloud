package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"testing"

	"filippo.io/age"
)

func TestMixedFileEncryption(t *testing.T) {
	for _, defaultEncrypted := range []bool{false, true} {
		name := map[bool]string{false: "plain-default", true: "encrypted-default"}[defaultEncrypted]
		t.Run(name, func(t *testing.T) {
			root, err := os.OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			key, err := age.GenerateX25519Identity()
			if err != nil {
				t.Fatal(err)
			}
			s := Store{Root: root, key: key, defaultEncrypted: defaultEncrypted, trash: new(trashStore)}
			plain := []byte("직접 넣은 파일")
			if err := root.WriteFile("direct.txt", plain, 0600); err != nil {
				t.Fatal(err)
			}
			var legacy bytes.Buffer
			enc, err := age.Encrypt(&legacy, key.Recipient())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := enc.Write(plain); err != nil {
				t.Fatal(err)
			}
			if err := enc.Close(); err != nil {
				t.Fatal(err)
			}
			if err := root.WriteFile("legacy.txt", legacy.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			h := handler(s, defaultPort, "")
			call := func(method, path string, body any, want int) []byte {
				t.Helper()
				data, _ := json.Marshal(body)
				r := httptest.NewRequest(method, "http://"+loopback(defaultPort)+"/api/"+path, bytes.NewReader(data))
				r.Header.Set("X-Minicloud", "1")
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != want {
					t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, want, w.Body)
				}
				return w.Body.Bytes()
			}
			for _, file := range []string{"direct.txt", "legacy.txt"} {
				if got := call("GET", "download?path="+file, nil, 200); !bytes.Equal(got, plain) {
					t.Fatalf("wrong download for %s", file)
				}
			}
			var listed []Entry
			if err := json.Unmarshal(call("GET", "files", nil, 200), &listed); err != nil || len(listed) != 2 || listed[0].Encrypted == nil || *listed[0].Encrypted || listed[0].EncryptionWarning != defaultEncrypted || listed[1].Encrypted == nil || !*listed[1].Encrypted {
				t.Fatalf("wrong encryption states: %+v (%v)", listed, err)
			}
			set := func(previous Entry, mode bool, status int) Entry {
				t.Helper()
				body := call("POST", "encryption", map[string]any{"Path": previous.Path, "Version": previous.Version, "Encrypted": mode}, status)
				var result Entry
				if status == 200 {
					if err := json.Unmarshal(body, &result); err != nil || result.Encrypted == nil || *result.Encrypted != mode {
						t.Fatalf("wrong mode after conversion: %+v (%v)", result, err)
					}
				}
				return result
			}
			encrypted := set(listed[0], true, 200)
			set(listed[0], false, 409)
			onDisk, err := root.ReadFile(encrypted.Path)
			if err != nil || !bytes.HasPrefix(onDisk, []byte(ageHeader)) || bytes.Contains(onDisk, plain) {
				t.Fatal("expected age ciphertext", err)
			}
			if got := call("GET", "preview?path="+encrypted.Path, nil, 200); !bytes.Equal(got, plain) {
				t.Fatal("encrypted preview changed the file")
			}
			stored := set(encrypted, false, 200)
			onDisk, err = root.ReadFile(stored.Path)
			if err != nil || !bytes.Equal(onDisk, plain) || stored.EncryptionWarning != defaultEncrypted {
				t.Fatal("expected plaintext and correct warning", err)
			}
			encrypted = set(stored, true, 200)
			if err := root.WriteFile(encrypted.Path, []byte("broken header"), 0600); err != nil {
				t.Fatal(err)
			}
			call("GET", "download?path="+encrypted.Path, nil, 422)
		})
	}
}
