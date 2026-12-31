package protocol

import "minicloud/rtc"

// Expose only the streaming API to gomobile.
type Peer struct{ peer *rtc.Peer }
type RTCStream struct{ stream *rtc.Stream }

func NewPeer(origin, room string) *Peer { return &Peer{rtc.NewPeer(origin, room)} }
func (p *Peer) Close()                  { p.peer.Close() }
func (p *Peer) Fetch(path, method, auth, byteRange string, body []byte) (*RTCStream, error) {
	s, e := p.peer.Fetch(path, method, auth, byteRange, body)
	if e != nil {
		return nil, e
	}
	return &RTCStream{s}, nil
}
func (s *RTCStream) Close()                { s.stream.Close() }
func (s *RTCStream) Status() int           { return s.stream.Status() }
func (s *RTCStream) Headers() string       { return s.stream.Headers() }
func (s *RTCStream) Next() ([]byte, error) { return s.stream.Next() }
