package main

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	kc "github.com/keybase/go-keychain"
	"github.com/skip2/go-qrcode"
)

var b64 = base64.StdEncoding

const identityService = "org.minicloud.host.signing"

var deviceError = errors.New("기기 등록 정보 또는 호스트 신원 키를 확인하세요.")

type device struct {
	ID, Name, Code, Approver string
	Remember, Online         bool
	Registered, CanUpdate    bool
}
type registry struct {
	Host string
	Keys map[string]device
}
type handshake struct {
	device
	public             *ecdsa.PublicKey
	digest             [32]byte
	secret             []byte
	expires            time.Time
	verified, approved bool
}
type session struct {
	watchQueue sync.Once
	device
	secret  []byte
	ctx     context.Context
	stop    context.CancelFunc
	seen    map[string]int64
	expires time.Time
}
type devices struct {
	mu       sync.Mutex
	dir      *os.Root
	file     string
	key      *ecdsa.PrivateKey
	registry registry
	pending  map[string]*handshake
	active   map[string]*session
	notice   string
	wake     chan struct{}
}
type decision struct{ Action, ID string }

func openDevices(dir *os.Root, storage string) (*devices, error) {
	file := fmt.Sprintf("devices-%x.json", sha256.Sum256([]byte(storage)))
	reg := registry{}
	data, err := dir.ReadFile(file)
	fresh := errors.Is(err, fs.ErrNotExist)
	if !fresh && (err != nil || json.Unmarshal(data, &reg) != nil || reg.Host == "" || reg.Keys == nil) {
		return nil, deviceError
	}
	raw, err := kc.GetGenericPassword(identityService, storage, "", "")
	if err != nil {
		return nil, deviceError
	}
	if raw == nil && fresh {
		k, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if e != nil {
			return nil, deviceError
		}
		raw = k.D.FillBytes(make([]byte, 32))
		item := kc.NewGenericPassword(identityService, storage, "minicloud host", raw, "")
		item.SetSynchronizable(kc.SynchronizableNo)
		item.SetAccessible(kc.AccessibleWhenUnlockedThisDeviceOnly)
		if kc.AddItem(item) != nil {
			return nil, deviceError
		}
	}
	key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	if err != nil {
		return nil, deviceError
	}
	return newDevices(dir, file, key, reg)
}
func newDevices(dir *os.Root, file string, key *ecdsa.PrivateKey, reg registry) (*devices, error) {
	pub, _ := key.PublicKey.Bytes()
	host := b64.EncodeToString(pub)
	if reg.Host == "" {
		reg = registry{host, map[string]device{}}
		if save(dir, file, reg) != nil {
			return nil, deviceError
		}
	}
	if reg.Host != host {
		return nil, deviceError
	}
	return &devices{dir: dir, file: file, key: key, registry: reg, pending: map[string]*handshake{}, active: map[string]*session{}, wake: make(chan struct{}, 1)}, nil
}
func (d *devices) notify() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}
func (d *devices) expire() {
	now := time.Now()
	for id, p := range d.pending {
		if now.After(p.expires) {
			delete(d.pending, id)
		}
	}
	for id, s := range d.active {
		if now.After(s.expires) {
			s.stop()
			delete(d.active, id)
			continue
		}
		for nonce, until := range s.seen {
			if until < now.Unix() {
				delete(s.seen, nonce)
			}
		}
	}
}
func (d *devices) report() ([]device, []device, string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.expire()
	requests, connected := []device{}, []device{}
	for id, p := range d.pending {
		if p.verified && !p.approved {
			v := p.device
			v.ID = id
			requests = append(requests, v)
		}
	}
	list := map[string]device{}
	for id, v := range d.registry.Keys {
		v.Registered = true
		list[id] = v
	}
	for _, s := range d.active {
		v := s.device
		v.Online = true
		if registered, ok := d.registry.Keys[v.ID]; ok {
			v.Registered, v.CanUpdate = true, registered.CanUpdate
		}
		list[v.ID] = v
	}
	for _, v := range list {
		connected = append(connected, v)
	}
	return requests, connected, d.notice
}
func (d *devices) decide(cmd decision) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.expire()
	d.notice = ""
	defer d.notify()
	switch cmd.Action {
	case "allow-update", "deny-update":
		original, ok := d.registry.Keys[cmd.ID]
		if !ok {
			d.notice = "등록 기기만 업데이트를 허용할 수 있습니다."
			return
		}
		changed := original
		changed.CanUpdate = cmd.Action == "allow-update"
		d.registry.Keys[cmd.ID] = changed
		if replaceJSON(d.dir, d.file, d.registry) != nil {
			d.registry.Keys[cmd.ID] = original
			d.notice = "업데이트 권한을 저장하지 못했습니다."
		}
	case "approve", "deny":
		p := d.pending[cmd.ID]
		if p == nil || !p.verified || p.approved {
			d.notice = "이미 처리했거나 만료된 요청입니다."
			return
		}
		if cmd.Action == "deny" {
			delete(d.pending, cmd.ID)
			return
		}
		p.approved = true
	case "revoke":
		if original, ok := d.registry.Keys[cmd.ID]; ok {
			delete(d.registry.Keys, cmd.ID)
			if replaceJSON(d.dir, d.file, d.registry) != nil {
				d.registry.Keys[cmd.ID] = original
				d.notice = "등록 해제를 저장하지 못했습니다. 권한을 확인하세요."
				return
			}
		}
		for id, s := range d.active {
			if s.ID == cmd.ID {
				s.stop()
				delete(d.active, id)
			}
		}
		for id, p := range d.pending {
			if p.ID == cmd.ID {
				delete(d.pending, id)
			}
		}
	}
}
func shortName(agent string) string {
	browser := "웹 브라우저"
	for _, v := range []struct{ match, label string }{{"Edg/", "Edge"}, {"Firefox/", "Firefox"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"}} {
		if strings.Contains(agent, v.match) {
			browser = v.label
			break
		}
	}
	for _, os := range []string{"Android", "iPhone", "iPad", "Mac", "Windows", "Linux"} {
		if strings.Contains(agent, os) {
			return os + " · " + browser
		}
	}
	return browser
}
func (d *devices) connect(w http.ResponseWriter, r *http.Request) {
	var msg struct {
		Public, Ephemeral, ID, Signature, Approver string
		Remember, Reconnect                        bool
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&msg) != nil {
		http.Error(w, "잘못된 요청입니다.", 400)
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	reply := json.NewEncoder(w)
	if r.URL.Path == "/api/device/start" {
		d.expire()
		if len(d.pending) >= 32 || len(d.active) >= 128 {
			http.Error(w, "연결 요청이 많습니다. 잠시 후 다시 시도하세요.", 429)
			return
		}
		raw, decodeErr := b64.DecodeString(msg.Public)
		if decodeErr != nil || b64.EncodeToString(raw) != msg.Public {
			http.Error(w, "등록 키 오류", 400)
			return
		}
		pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), raw)
		if err != nil {
			http.Error(w, "등록 키 오류", 400)
			return
		}
		raw, decodeErr = b64.DecodeString(msg.Ephemeral)
		if decodeErr != nil || b64.EncodeToString(raw) != msg.Ephemeral {
			http.Error(w, "세션 키 오류", 400)
			return
		}
		peer, err := ecdh.P256().NewPublicKey(raw)
		if err != nil {
			http.Error(w, "세션 키 오류", 400)
			return
		}
		key, err := ecdh.P256().GenerateKey(rand.Reader)
		if err != nil {
			http.Error(w, "키 생성 실패", 500)
			return
		}
		shared, err := key.ECDH(peer)
		if err != nil {
			http.Error(w, "키 교환 실패", 400)
			return
		}
		id := rand.Text()
		ephemeral := b64.EncodeToString(key.PublicKey().Bytes())
		transcript := fmt.Sprintf("minicloud/v1\n%s\n%s\n%s\n%s\n%s\n%t", id, d.registry.Host, ephemeral, msg.Public, msg.Ephemeral, msg.Remember)
		if msg.Approver != "" {
			if !msg.Remember || approvalKey(msg.Approver) == nil {
				http.Error(w, "승인 키 오류", 400)
				return
			}
			transcript += "\n" + msg.Approver
		}
		digest := sha256.Sum256([]byte(transcript))
		hostDigest := sha256.Sum256([]byte("host/" + transcript))
		a, b, err := ecdsa.Sign(rand.Reader, d.key, hostDigest[:])
		if err != nil {
			http.Error(w, "서명 오류", 500)
			return
		}
		secret, _ := hkdf.Key(sha256.New, shared, digest[:], "minicloud/session/v1", 32)
		fingerprint := fmt.Sprintf("%x", sha256.Sum256([]byte(msg.Public)))
		if registered, ok := d.registry.Keys[fingerprint]; (msg.Reconnect && !ok) || (ok && registered.Approver != msg.Approver) {
			http.Error(w, "등록이 해제되었습니다. 이 브라우저 등록 정보를 지운 뒤 다시 요청하세요.", 403)
			return
		}
		code := fmt.Sprintf("%06d", new(big.Int).Mod(new(big.Int).SetBytes(digest[:]), big.NewInt(1000000)))
		name := shortName(r.UserAgent())
		var qr []byte
		if msg.Approver != "" {
			name = "QR 승인 권한 요청"
		} else {
			qr, _ = qrcode.Encode("minicloud:v1:"+id, qrcode.Medium, 222)
		}
		d.pending[id] = &handshake{device: device{ID: fingerprint, Name: name, Approver: msg.Approver, Remember: msg.Remember, Code: code}, public: pub, digest: digest, secret: secret, expires: time.Now().Add(2 * time.Minute)}
		reply.Encode(map[string]string{"ID": id, "QR": b64.EncodeToString(qr), "Host": d.registry.Host, "Ephemeral": ephemeral, "Signature": b64.EncodeToString(append(a.FillBytes(make([]byte, 32)), b.FillBytes(make([]byte, 32))...))})
		return
	}
	p := d.pending[msg.ID]
	if p == nil || time.Now().After(p.expires) {
		http.Error(w, "연결이 거절되었거나 만료되었습니다.", 410)
		return
	}
	sig, _ := b64.DecodeString(msg.Signature)
	if len(sig) != 64 || !ecdsa.Verify(p.public, p.digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		http.Error(w, "기기 서명을 확인할 수 없습니다.", 403)
		return
	}
	if !p.verified {
		p.verified = true
		d.notify()
	}
	registered, known := d.registry.Keys[p.ID]
	if known && registered.Approver != p.Approver {
		delete(d.pending, msg.ID)
		http.Error(w, "등록 키 불일치", 403)
		return
	}

	if !known && !p.approved {
		w.WriteHeader(202)
		return
	}
	delete(d.pending, msg.ID)
	if p.Approver != "" {
		p.Name = "Android · QR 승인 권한"
	}
	if p.Remember && !known {
		record := p.device
		record.Code = ""
		d.registry.Keys[p.ID] = record
		if replaceJSON(d.dir, d.file, d.registry) != nil {
			delete(d.registry.Keys, p.ID)
			http.Error(w, "기기 정보를 저장할 수 없습니다.", 500)
			return
		}
	}
	expires := time.Now().Add(12 * time.Hour)
	ctx, stop := context.WithDeadline(context.Background(), expires)
	p.Code = ""
	d.active[msg.ID] = &session{device: p.device, secret: p.secret, ctx: ctx, stop: stop, seen: map[string]int64{}, expires: expires}
	d.notify()
	w.WriteHeader(204)
}
