package rtc

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pion/turn/v5"
)

func TestSignalingIdentity(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	room := Room(&key.PublicKey)
	answer := message{ID: strings.Repeat("1", 32), SDP: "answer", Offer: hash([]byte("offer"))}
	if answer.sign(key) != nil || !answer.valid(room) {
		t.Fatal("bad signature")
	}
	for _, part := range []*string{&answer.ID, &answer.SDP, &answer.Offer, &room} {
		old := *part
		*part += "a"
		if answer.valid(room) {
			t.Fatal("modified negotiation accepted")
		}
		*part = old
	}
	if !ValidOrigin("https://minicloud.hshim.dev") {
		t.Fatal("production signaling origin rejected")
	}
	for _, s := range []string{"https://x.invalid", "https://minicloud.hshim.dev:8888", "https://x.invalid/p", "https://x.invalid?token=a", "https://x.invalid#id", "http://example.com", "https://a@b", "https:///"} {
		if ValidOrigin(s) {
			t.Errorf("invalid origin %q", s)
		}
	}
}

// Run the Android transport and the host on two real Pion peer connections.
func TestPeer(t *testing.T) { testPeer(t, nil) }

func TestTURN(t *testing.T) {
	// The host is forced to use a local authenticated relay. No public traffic.
	conn, e := net.ListenPacket("udp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	relay, e := NewRelay("turn:"+conn.LocalAddr().String(), "owner", "test-only")
	if e != nil {
		t.Fatal(e)
	}
	server, e := turn.NewServer(turn.ServerConfig{
		Realm: "minicloud.test",
		AuthHandler: func(a *turn.RequestAttributes) (string, []byte, bool) {
			return a.Username, turn.GenerateAuthKey(relay.user, "minicloud.test", relay.password), a.Username == relay.user
		},
		PacketConnConfigs: []turn.PacketConnConfig{{PacketConn: conn, RelayAddressGenerator: &turn.RelayAddressGeneratorStatic{
			RelayAddress: net.ParseIP("127.0.0.1"), Address: "127.0.0.1",
		}}},
	})
	if e != nil {
		t.Fatal(e)
	}
	defer server.Close()
	testPeer(t, relay)
}

func testPeer(t *testing.T, relay *Relay) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	room := Room(&key.PublicKey)
	offers := make(chan message, 1)
	answers := make(chan message, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req, reply message
		if r.URL.Path != "/api/signal" || json.NewDecoder(r.Body).Decode(&req) != nil || req.Room != room {
			t.Error("unexpected HTTP request")
			w.WriteHeader(400)
			return
		}
		switch req.Op {
		case "offer":
			offers <- req
		case "wait":
			select {
			case reply = <-answers:
			case <-time.After(500 * time.Millisecond):
			}
		case "answer":
			answers <- req
		default:
			t.Error("unexpected operation")
		}
		json.NewEncoder(w).Encode(reply)
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ep := endpoint{origin: server.URL, room: room, relay: relay, relayOnly: relay != nil}
	data := bytes.Repeat([]byte("test-data"), 250000)
	go func() {
		select {
		case offer := <-offers:
			ep.serve(ctx, key, offer, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "test" {
					http.Error(w, "denied", 401)
					return
				}
				if r.Method != "POST" || r.Header.Get("Range") != "bytes=0-1" || r.RequestURI != "/api/preview?path=a%20b" {
					t.Error("incorrect path or headers")
				}
				b, e := io.ReadAll(r.Body)
				if e != nil || !bytes.Equal(b, data) {
					t.Error("upload mismatch")
				}
				w.Header().Set("X-Test", "yes")
				w.WriteHeader(206)
				if _, e = w.Write(data); e != nil {
					t.Error(e)
				}
			}))
		case <-ctx.Done():
		}
	}()
	peer := NewPeer(server.URL, room)
	defer peer.Close()
	denied, e := peer.Fetch("/api/files", "GET", "", "", nil)
	if e != nil {
		t.Fatal(e)
	}
	if denied.Status() != 401 {
		t.Fatal("unexpected status")
	}
	denied.Close()
	stream, e := peer.Fetch("/api/preview?path=a%20b", "POST", "test", "bytes=0-1", data)
	if e != nil {
		t.Fatal(e)
	}
	defer stream.Close()
	if stream.Status() != 206 || !strings.Contains(stream.Headers(), "X-Test") {
		t.Fatal("lost response headers")
	}
	var buf bytes.Buffer
	for {
		b, e := stream.Next()
		if e != nil {
			t.Fatal(e)
		}
		if b == nil {
			break
		}
		buf.Write(b)
	}
	if !bytes.Equal(buf.Bytes(), data) {
		t.Fatal("download mismatch")
	}
}
