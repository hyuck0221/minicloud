package main

import (
	"bytes"
	"context"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"filippo.io/age"
)

type clientKey struct{}

func client(r *http.Request) *session {
	s, _ := r.Context().Value(clientKey{}).(*session)
	return s
}

// The input to age is a per-message high entropy secret, never a user password.
const workFactor = 10

func (d *devices) authenticate(r *http.Request) (*session, []byte) {
	parts := strings.Fields(r.Header.Get("Authorization"))
	if len(parts) != 5 || parts[0] != "Mini" || len(parts[3]) != 36 {
		return nil, nil
	}
	stamp, err := strconv.ParseInt(parts[2], 10, 64)
	now := time.Now()
	if err != nil || stamp < now.Unix()-120 || stamp > now.Unix()+120 {
		return nil, nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	s := d.active[parts[1]]
	if s == nil || now.After(s.expires) || s.ctx.Err() != nil {
		return nil, nil
	}
	if _, used := s.seen[parts[3]]; used {
		return nil, nil
	}
	message := strings.Join([]string{parts[1], parts[2], parts[3], r.Method, r.URL.RequestURI(), r.Header.Get("Range")}, "\n")
	macKey, _ := hkdf.Key(sha256.New, s.secret, nil, "minicloud/request-mac", 32)
	mac := hmac.New(sha256.New, macKey)
	mac.Write([]byte(message))
	sig, _ := b64.DecodeString(parts[4])
	if !hmac.Equal(mac.Sum(nil), sig) {
		return nil, nil
	}
	s.seen[parts[3]] = stamp + 120
	keys, _ := hkdf.Key(sha256.New, s.secret, nil, "minicloud/body/"+message, 64)
	return s, keys
}

func readSealed(w http.ResponseWriter, r *http.Request, password string) error {
	// Authenticate the entire bounded message before any handler parses JSON.
	identity, _ := age.NewScryptIdentity(password)
	identity.SetMaxWorkFactor(workFactor)
	src, err := age.Decrypt(http.MaxBytesReader(w, r.Body, 5<<20), identity)
	if err != nil {
		return err
	}
	plain, err := io.ReadAll(src)
	if err != nil {
		return err
	}
	r.Body = io.NopCloser(bytes.NewReader(plain))
	r.ContentLength = int64(len(plain))
	return nil
}

type encryptedResponse struct {
	http.ResponseWriter
	ctx      context.Context
	password string
	stream   io.WriteCloser
	status   int
}

func (w *encryptedResponse) WriteHeader(code int) {
	if w.status != 0 {
		return
	}
	w.status = code
	if code != 200 && code != 206 {
		w.ResponseWriter.WriteHeader(code)
		return
	}
	h := w.Header()
	if n := h.Get("Content-Length"); n != "" {
		h.Set("X-Original-Length", n)
		h.Del("Content-Length")
	}
	// Ranges describe the decrypted representation, not the wire body.
	if code == http.StatusPartialContent {
		h.Set("X-Original-Range", h.Get("Content-Range"))
		h.Del("Content-Range")
		code = http.StatusOK
	}
	h.Set("X-Original-Type", h.Get("Content-Type"))
	h.Set("Content-Type", "application/octet-stream")
	h.Set("X-Minicloud-Sealed", "age")
	w.ResponseWriter.WriteHeader(code)
	rec, _ := age.NewScryptRecipient(w.password)
	rec.SetWorkFactor(workFactor)
	var err error
	w.stream, err = age.Encrypt(w.ResponseWriter, rec)
	if err != nil {
		panic(http.ErrAbortHandler)
	}
}
func (w *encryptedResponse) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	if w.status == 0 {
		w.WriteHeader(200)
	}
	if w.stream != nil {
		return w.stream.Write(p)
	}
	return w.ResponseWriter.Write(p)
}
func (w *encryptedResponse) finish() {
	if w.status == 0 {
		w.WriteHeader(200)
	}
	if w.stream != nil && (w.ctx.Err() != nil || w.stream.Close() != nil) {
		panic(http.ErrAbortHandler)
	}
}
