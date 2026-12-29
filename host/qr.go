package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

func approvalKey(encoded string) *ecdsa.PublicKey {
	raw, err := b64.DecodeString(encoded)
	if err != nil {
		return nil
	}
	k, err := x509.ParsePKIXPublicKey(raw)
	pub, ok := k.(*ecdsa.PublicKey)
	if err != nil || !ok || pub.Curve != elliptic.P256() {
		return nil
	}
	return pub
}

func (d *devices) qr(w http.ResponseWriter, r *http.Request) {
	var msg struct{ ID, Action, Signature string }
	if json.NewDecoder(r.Body).Decode(&msg) != nil {
		http.Error(w, "잘못된 요청입니다.", 400)
		return
	}
	s := client(r)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.expire()
	key := approvalKey(d.registry.Keys[s.ID].Approver)
	if key == nil || s.ctx.Err() != nil || s.Approver != d.registry.Keys[s.ID].Approver {
		http.Error(w, "Mac에서 QR 승인 권한을 등록하세요.", 403)
		return
	}
	p := d.pending[msg.ID]
	if p == nil || !p.verified || p.approved || p.Approver != "" || p.ID == s.ID {
		http.Error(w, "다른 Mac의 요청이거나 이미 처리 또는 만료된 요청입니다.", 410)
		return
	}
	// The transcript digest binds the host, browser identity, session keys and persistence.
	challenge := fmt.Sprintf("minicloud/qr/v1\n%s\n%x\n%d", msg.ID, p.digest, p.expires.Unix())
	if msg.Action == "inspect" {
		json.NewEncoder(w).Encode(struct {
			Name, Code, Challenge string
			Remember              bool
			Seconds               int
		}{p.Name, p.Code, challenge, p.Remember, int(time.Until(p.expires).Seconds())})
		return
	}
	sig, err := b64.DecodeString(msg.Signature)
	digest := sha256.Sum256([]byte(challenge + "\n" + msg.Action))
	if (msg.Action != "approve" && msg.Action != "deny") || err != nil || !ecdsa.VerifyASN1(key, digest[:], sig) {
		http.Error(w, "승인 서명을 확인할 수 없습니다.", 403)
		return
	}
	if msg.Action == "approve" {
		p.approved = true
	} else {
		delete(d.pending, msg.ID)
	}
	d.notify()
	w.WriteHeader(204)
}
