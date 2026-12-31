// Package rtc carries minicloud's authenticated requests over WebRTC.
// Signaling transports only connection metadata, never HTTP requests.
package rtc

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/pion/stun/v4"
	"github.com/pion/webrtc/v4"
)

var ErrConnect = errors.New("WebRTC 연결 실패. Mac 상태와 시그널링 주소, 네트워크를 확인하세요.")
var b64 = base64.StdEncoding

const domain = "minicloud/rtc/v1\n"

const SignalingOrigin = "https://minicloud.hshim.dev"

func ValidOrigin(origin string) bool {
	if origin == SignalingOrigin {
		return true
	}
	// Isolated WebRTC integration tests run a local mailbox.
	u, e := url.Parse(origin)
	if e != nil || u.Hostname() == "" || u.User != nil || origin != u.Scheme+"://"+u.Host {
		return false
	}
	return u.Scheme == "http" && u.Hostname() == "127.0.0.1"
}

func hash(p []byte) string {
	h := sha256.Sum256(p)
	return base64.RawURLEncoding.EncodeToString(h[:])
}
func Room(k *ecdsa.PublicKey) string {
	raw, _ := k.Bytes()
	return hash(raw)
}

type message struct {
	Op    string `json:"op,omitempty"`
	Room  string `json:"room,omitempty"`
	ID    string `json:"id,omitempty"`
	SDP   string `json:"sdp,omitempty"`
	Time  int64  `json:"time,omitempty"`
	Offer string `json:"offer,omitempty"`
	Pub   string `json:"pub,omitempty"`
	Sig   string `json:"sig,omitempty"`
}

func (m message) digest() [32]byte {
	if m.Op == "take" {
		return sha256.Sum256(fmt.Appendf(nil, domain+"take\n%d", m.Time))
	}
	return sha256.Sum256([]byte(domain + "answer\n" + m.ID + "\n" + m.Offer + "\n" + m.SDP))
}
func (m *message) sign(key *ecdsa.PrivateKey) error {
	raw, _ := key.PublicKey.Bytes()
	m.Pub = b64.EncodeToString(raw)
	digest := m.digest()
	r, s, e := ecdsa.Sign(rand.Reader, key, digest[:])
	if e != nil {
		return e
	}
	m.Sig = b64.EncodeToString(append(r.FillBytes(make([]byte, 32)), s.FillBytes(make([]byte, 32))...))
	return nil
}
func (m message) valid(room string) bool {
	raw, e := b64.DecodeString(m.Pub)
	if e != nil || hash(raw) != room {
		return false
	}
	pub, e := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), raw)
	if e != nil {
		return false
	}
	sig, e := b64.DecodeString(m.Sig)
	if e != nil || len(sig) != 64 {
		return false
	}
	digest := m.digest()
	return ecdsa.Verify(pub, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:]))
}

var httpClient = &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type Relay struct{ url, user, password string }

func NewRelay(url, user, password string) (*Relay, error) {
	if url == "" && user == "" && password == "" {
		return nil, nil
	}
	u, e := stun.ParseURI(url)
	if e != nil || (u.Scheme != stun.SchemeTypeTURN && u.Scheme != stun.SchemeTypeTURNS) || u.Host == "" || user == "" || password == "" {
		return nil, errors.New("TURN 주소와 계정 설정을 확인하세요.")
	}
	return &Relay{url, user, password}, nil
}

type endpoint struct {
	origin, room string
	relay        *Relay
	relayOnly    bool
}

func (s endpoint) post(ctx context.Context, m message) (message, error) {
	m.Room = s.room
	p, _ := json.Marshal(m)
	req, e := http.NewRequestWithContext(ctx, "POST", s.origin+"/api/signal", bytes.NewReader(p))
	if e != nil {
		return message{}, ErrConnect
	}
	req.Header.Set("Content-Type", "application/json")
	res, e := httpClient.Do(req)
	if e != nil {
		return message{}, ErrConnect
	}
	defer res.Body.Close()
	var out message
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&out) != nil {
		return message{}, ErrConnect
	}
	return out, nil
}
func (s endpoint) peer() (*webrtc.PeerConnection, error) {
	config := webrtc.Configuration{}
	if !strings.HasPrefix(s.origin, "http://127.0.0.1:") {
		config.ICEServers = []webrtc.ICEServer{{URLs: []string{"stun:stun.cloudflare.com:3478"}}}
	}
	if s.relay != nil {
		config.ICEServers = append(config.ICEServers, webrtc.ICEServer{URLs: []string{s.relay.url}, Username: s.relay.user, Credential: s.relay.password})
		if s.relayOnly {
			config.ICETransportPolicy = webrtc.ICETransportPolicyRelay
		}
	}
	return webrtc.NewPeerConnection(config)
}
func gather(ctx context.Context, pc *webrtc.PeerConnection, local webrtc.SessionDescription) (string, error) {
	done := webrtc.GatheringCompletePromise(pc)
	if e := pc.SetLocalDescription(local); e != nil {
		return "", e
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-done:
	case <-time.After(6 * time.Second):
	}
	return pc.LocalDescription().SDP, nil
}
func Listen(ctx context.Context, origin string, key *ecdsa.PrivateKey, relay *Relay, handler http.Handler, status func(bool)) {
	s := endpoint{origin: origin, room: Room(&key.PublicKey), relay: relay}
	slots := make(chan struct{}, 12)
	delay := time.Duration(0)
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		req := message{Op: "take", Time: time.Now().Unix()}
		if req.sign(key) != nil {
			return
		}
		offer, e := s.post(ctx, req)
		status(e == nil)
		delay = 8 * time.Second
		if e != nil {
			delay = 25 * time.Second
			continue
		}
		if len(offer.ID) != 32 || offer.SDP == "" {
			continue
		}
		select {
		case slots <- struct{}{}:
			go func() { defer func() { <-slots }(); s.serve(ctx, key, offer, handler) }()
		default:
		}
		delay = time.Second
	}
}
func (s endpoint) serve(parent context.Context, key *ecdsa.PrivateKey, offer message, h http.Handler) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	pc, e := s.peer()
	if e != nil {
		return
	}
	defer pc.Close()
	connected := make(chan struct{}, 1)
	pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		switch state {
		case webrtc.PeerConnectionStateConnected:
			select {
			case connected <- struct{}{}:
			default:
			}
		case webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateClosed:
			cancel()
		}
	})
	slots := make(chan struct{}, 24)
	activity := make(chan struct{}, 1)
	var control atomic.Bool
	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		if dc.Label() == "control" && control.CompareAndSwap(false, true) {
			dc.OnClose(cancel)
			return
		}
		if dc.Label() != "api" || !dc.Ordered() || dc.MaxRetransmits() != nil || dc.MaxPacketLifeTime() != nil {
			dc.Close()
			return
		}
		select {
		case slots <- struct{}{}:
		default:
			dc.Close()
			return
		}
		serveChannel(ctx, dc, h, func() { <-slots }, func() {
			select {
			case activity <- struct{}{}:
			default:
			}
		})
	})
	if pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: offer.SDP}) != nil {
		return
	}
	local, e := pc.CreateAnswer(nil)
	if e != nil {
		return
	}
	sdp, e := gather(ctx, pc, local)
	if e != nil {
		return
	}
	answer := message{Op: "answer", ID: offer.ID, SDP: sdp, Offer: hash([]byte(offer.SDP))}
	if answer.sign(key) != nil {
		return
	}
	if _, e = s.post(ctx, answer); e != nil {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(30 * time.Second):
		return
	case <-connected:
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Minute):
			return
		case <-activity:
		}
	}
}
