package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"filippo.io/age"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

// Existing storage tests call the inner routes. Device tests use the production handler.
func handler(s Store, port int) http.Handler {
	return serveFiles(s, port, &updates{next: make(chan struct{})})
}
func serveFiles(s Store, port int, changes *updates) http.Handler {
	return webHandler(port, fileRoutes(s, changes))
}

func TestDeviceTransport(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth, err := newDevices(root, "devices.json", key, registry{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	secret := make([]byte, 32)
	rand.Read(secret)
	s := &session{device: device{ID: "test"}, secret: secret, ctx: ctx, stop: stop, seen: map[string]int64{}, expires: time.Now().Add(time.Hour)}
	auth.active["tab"] = s
	h := webHandler(defaultPort, authenticatedFiles(Store{Root: root}, &updates{next: make(chan struct{})}, auth))
	do := func(body []byte, authHeader string, status int) {
		t.Helper()
		r := httptest.NewRequest("POST", "http://"+address+"/api/folder?name=private", bytes.NewReader(body))
		r.Header.Set("Authorization", authHeader)
		r.Header.Set("X-Minicloud", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("got %d, expected %d", w.Code, status)
		}
	}
	sign := func() (string, []byte) {
		return sealedPost(t, secret, "/api/folder?name=private", nil)
	}
	do(nil, "", 401)
	sig, _ := sign()
	do([]byte("plain"), sig, 400)
	sig, data := sign()
	do(data[:len(data)-1], sig, 400)
	sig, data = sign()
	data[len(data)-1] ^= 1
	do(data, sig, 400)
	if _, e := root.Stat("private"); !os.IsNotExist(e) {
		t.Fatal("invalid message changed files")
	}
	sig, data = sign()
	do(data, sig, 201)
	do(data, sig, 401)
	sig, data = sign()
	auth.decide(decision{"revoke", "test"})
	do(data, sig, 401)
	if ctx.Err() == nil {
		t.Fatal("session not canceled")
	}
}

func TestExpiredApproval(t *testing.T) {
	d := devices{pending: map[string]*handshake{"old": {verified: true, expires: time.Now().Add(-time.Second)}}}
	d.decide(decision{"approve", "old"})
	if len(d.pending) != 0 {
		t.Fatal("expired approval retained")
	}
}

func sealedPost(t *testing.T, secret []byte, uri string, body []byte) (string, []byte) {
	t.Helper()
	timestamp := time.Now().Unix()
	nonce := fmt.Sprintf("%036x", rand.Text()[:18])
	message := fmt.Sprintf("tab\n%d\n%s\nPOST\n%s\n", timestamp, nonce, uri)
	k, _ := hkdf.Key(sha256.New, secret, nil, "minicloud/request-mac", 32)
	mac := hmac.New(sha256.New, k)
	mac.Write([]byte(message))
	signature := fmt.Sprintf("Mini tab %d %s %s", timestamp, nonce, b64.EncodeToString(mac.Sum(nil)))
	keys, _ := hkdf.Key(sha256.New, secret, nil, "minicloud/body/"+message, 64)
	rec, _ := age.NewScryptRecipient(b64.EncodeToString(keys[:32]))
	rec.SetWorkFactor(workFactor)
	var b bytes.Buffer
	dst, e := age.Encrypt(&b, rec)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = dst.Write(body); e != nil {
		t.Fatal(e)
	}
	if e = dst.Close(); e != nil {
		t.Fatal(e)
	}
	return signature, b.Bytes()
}
