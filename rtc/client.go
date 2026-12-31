package rtc

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
)

// Peer is shared by concurrent requests from the Android client.
type Peer struct {
	endpoint endpoint
	ctx      context.Context
	stop     context.CancelFunc
	mu       sync.Mutex
	pc       *webrtc.PeerConnection
}

func NewPeer(origin, room string) *Peer {
	ctx, cancel := context.WithCancel(context.Background())
	return &Peer{endpoint: endpoint{origin: origin, room: room}, ctx: ctx, stop: cancel}
}
func (p *Peer) Close() {
	p.stop()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pc != nil {
		p.pc.Close()
		p.pc = nil
	}
}
func (p *Peer) connect() (*webrtc.PeerConnection, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ctx.Err() != nil || !ValidOrigin(p.endpoint.origin) {
		return nil, ErrConnect
	}
	if p.pc != nil {
		if p.pc.ConnectionState() == webrtc.PeerConnectionStateConnected {
			return p.pc, nil
		}
		p.pc.Close()
		p.pc = nil
	}
	ctx, cancel := context.WithTimeout(p.ctx, 50*time.Second)
	defer cancel()
	pc, e := p.endpoint.peer()
	if e != nil {
		return nil, ErrConnect
	}
	defer func() {
		if p.pc == nil {
			pc.Close()
		}
	}()
	ready := make(chan struct{})
	dc, e := pc.CreateDataChannel("control", nil)
	if e != nil {
		return nil, ErrConnect
	}
	dc.OnOpen(func() { close(ready) })
	offer, e := pc.CreateOffer(nil)
	if e != nil {
		return nil, ErrConnect
	}
	sdp, e := gather(ctx, pc, offer)
	if e != nil {
		return nil, ErrConnect
	}
	key := make([]byte, 16)
	rand.Read(key)
	id := hex.EncodeToString(key)
	if _, e = p.endpoint.post(ctx, message{Op: "offer", ID: id, SDP: sdp}); e != nil {
		return nil, ErrConnect
	}
	for {
		select {
		case <-ctx.Done():
			return nil, ErrConnect
		case <-time.After(time.Second):
		}
		answer, e := p.endpoint.post(ctx, message{Op: "wait", ID: id})
		if e != nil {
			return nil, ErrConnect
		}
		if answer.SDP == "" {
			continue
		}
		answer.ID = id
		answer.Offer = hash([]byte(sdp))
		if !answer.valid(p.endpoint.room) || pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer.SDP}) != nil {
			return nil, ErrConnect
		}
		break
	}
	select {
	case <-ctx.Done():
		return nil, ErrConnect
	case <-ready:
	}
	p.pc = pc
	return pc, nil
}

type Stream struct {
	dc     *webrtc.DataChannel
	ctx    context.Context
	cancel context.CancelFunc
	inbox  chan webrtc.DataChannelMessage
	head   head
}

func (s *Stream) Close()          { s.cancel(); s.dc.Close() }
func (s *Stream) Status() int     { return s.head.Status }
func (s *Stream) Headers() string { data, _ := json.Marshal(s.head.Headers); return string(data) }
func (s *Stream) receive() (webrtc.DataChannelMessage, error) {
	select {
	case <-s.ctx.Done():
	case <-time.After(2 * time.Minute):
	case msg := <-s.inbox:
		return msg, nil
	}
	return webrtc.DataChannelMessage{}, io.ErrUnexpectedEOF
}
func (s *Stream) Next() ([]byte, error) {
	msg, e := s.receive()
	if e != nil {
		return nil, e
	}
	if msg.IsString {
		if string(msg.Data) == "end" {
			return nil, nil
		}
		return nil, io.ErrUnexpectedEOF
	}
	if e = s.dc.SendText("ack"); e != nil {
		return nil, e
	}
	return msg.Data, nil
}
func (p *Peer) Fetch(path, method, auth, byteRange string, body []byte) (*Stream, error) {
	pc, e := p.connect()
	if e != nil {
		return nil, e
	}
	dc, e := pc.CreateDataChannel("api", nil)
	if e != nil {
		return nil, ErrConnect
	}
	ctx, cancel := context.WithCancel(p.ctx)
	s := &Stream{dc: dc, ctx: ctx, cancel: cancel, inbox: make(chan webrtc.DataChannelMessage, window+2)}
	ready := make(chan struct{})
	dc.OnOpen(func() { close(ready) })
	dc.OnClose(cancel)
	dc.OnError(func(error) { cancel() })
	dc.OnMessage(func(m webrtc.DataChannelMessage) {
		select {
		case s.inbox <- m:
		default:
			cancel()
		}
	})
	ok := false
	defer func() {
		if !ok {
			s.Close()
		}
	}()
	select {
	case <-ready:
	case <-ctx.Done():
		return nil, ErrConnect
	case <-time.After(15 * time.Second):
		return nil, ErrConnect
	}
	data, _ := json.Marshal(request{path, method, auth, byteRange, "minicloud Android"})
	if dc.SendText(string(data)) != nil {
		return nil, ErrConnect
	}
	for len(body) > 0 {
		n := min(len(body), frameSize)
		if dc.Send(body[:n]) != nil {
			return nil, ErrConnect
		}
		body = body[n:]
	}
	if dc.SendText("end") != nil {
		return nil, ErrConnect
	}
	m, e := s.receive()
	if e != nil || !m.IsString || json.Unmarshal(m.Data, &s.head) != nil || s.head.Status < 200 {
		return nil, ErrConnect
	}
	ok = true
	return s, nil
}
