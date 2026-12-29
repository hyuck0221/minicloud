package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestQRApprovalBoundary(t *testing.T) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	key := b64.EncodeToString(raw)
	for _, test := range []struct {
		name                         string
		registered, session, target  string
		expired, unverified, revoked bool
		want                         int
	}{
		{name: "pending browser", registered: key, session: key, want: 200},
		{name: "ordinary browser", want: 403},
		{name: "unregistered signer", session: key, want: 403},
		{name: "wrong session", registered: key, want: 403},
		{name: "revoked session", registered: key, session: key, revoked: true, want: 403},
		{name: "another approver", registered: key, session: key, target: key, want: 410},
		{name: "expired", registered: key, session: key, expired: true, want: 410},
		{name: "missing proof", registered: key, session: key, unverified: true, want: 410},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if test.revoked {
				cancel()
			}
			s := &session{device: device{ID: "phone", Approver: test.session}, ctx: ctx}
			p := &handshake{device: device{ID: "browser", Approver: test.target}, verified: !test.unverified, expires: time.Now().Add(time.Minute)}
			if test.expired {
				p.expires = time.Now().Add(-time.Minute)
			}
			d := &devices{registry: registry{Keys: map[string]device{"phone": {Approver: test.registered}}}, pending: map[string]*handshake{"request": p}}
			req := httptest.NewRequestWithContext(context.WithValue(context.Background(), clientKey{}, s), "POST", "/api/device/qr", strings.NewReader(`{"ID":"request","Action":"inspect"}`))
			w := httptest.NewRecorder()
			d.qr(w, req)
			if w.Code != test.want || p.approved {
				t.Fatalf("status %d, approved %v", w.Code, p.approved)
			}
		})
	}
}
