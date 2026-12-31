package rtc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"
)

const frameSize = 16384
const window = 64

// Bound aggregate memory even if several unapproved peers open many POSTs.
var bufferedRequests atomic.Int64

type request struct{ Path, Method, Authorization, Range, Agent string }
type head struct {
	Status  int
	Headers map[string]string
}

func serveChannel(parent context.Context, dc *webrtc.DataChannel, h http.Handler, release, touch func()) {
	ctx, cancel := context.WithCancel(parent)
	idle := time.AfterFunc(45*time.Second, cancel)
	var held atomic.Int64
	free := func() { bufferedRequests.Add(-held.Swap(0)) }
	context.AfterFunc(ctx, func() { idle.Stop(); dc.Close(); free(); release() })
	out := &response{ctx: ctx, dc: dc, headers: http.Header{}, credit: make(chan struct{}, window), touch: touch}
	var meta request
	var body bytes.Buffer
	started := false
	dc.OnClose(cancel)
	dc.OnError(func(error) { cancel() })
	dc.OnMessage(func(m webrtc.DataChannelMessage) {
		if ctx.Err() != nil {
			return
		}
		if started {
			if !m.IsString || string(m.Data) != "ack" {
				cancel()
				return
			}
			select {
			case <-out.credit:
			default:
				cancel()
			}
			return
		}
		if meta.Path == "" {
			if !m.IsString || len(m.Data) > frameSize || json.Unmarshal(m.Data, &meta) != nil ||
				!strings.HasPrefix(meta.Path, "/api/") || (meta.Method != "GET" && meta.Method != "POST") {
				cancel()
			}
			return
		}
		if !m.IsString {
			if len(m.Data) > frameSize || meta.Method != "POST" || body.Len()+len(m.Data) > 5<<20 {
				cancel()
				return
			}
			size := int64(len(m.Data))
			if bufferedRequests.Add(size) > 48<<20 {
				bufferedRequests.Add(-size)
				cancel()
				return
			}
			held.Add(size)
			if ctx.Err() != nil {
				free()
				return
			}
			body.Write(m.Data)
			return
		}
		if string(m.Data) != "end" {
			cancel()
			return
		}
		started = true
		idle.Stop()
		req, e := http.NewRequestWithContext(ctx, meta.Method, "https://minicloud.invalid"+meta.Path, &body)
		if e != nil || req.URL.RequestURI() != meta.Path {
			cancel()
			return
		}
		req.RequestURI = meta.Path
		req.Header.Set("X-Minicloud", "1")
		req.Header.Set("Authorization", meta.Authorization)
		req.Header.Set("User-Agent", meta.Agent)
		if meta.Range != "" {
			req.Header.Set("Range", meta.Range)
		}
		touch()
		go func() {
			// Match net/http's per-request panic boundary, including ErrAbortHandler.
			defer func() {
				if recover() != nil {
					cancel()
				}
			}()
			h.ServeHTTP(out, req)
			body = bytes.Buffer{}
			free()
			out.Flush()
			if dc.SendText("end") != nil {
				cancel()
				return
			}
			idle.Reset(45 * time.Second)
		}()
	})
}

type response struct {
	ctx     context.Context
	dc      *webrtc.DataChannel
	headers http.Header
	sent    bool
	credit  chan struct{}
	touch   func()
}

func (w *response) Header() http.Header { return w.headers }
func (w *response) WriteHeader(code int) {
	if w.sent {
		return
	}
	w.sent = true
	fields := make(map[string]string)
	for k := range w.headers {
		fields[k] = w.headers.Get(k)
	}
	data, _ := json.Marshal(head{code, fields})
	if len(data) > frameSize || w.dc.SendText(string(data)) != nil {
		panic(http.ErrAbortHandler)
	}
}
func (w *response) Flush() { w.WriteHeader(200) }
func (w *response) Write(p []byte) (n int, err error) {
	w.Flush()
	for len(p) > 0 {
		// Replenished by the reader, not when the network stack accepts the bytes.
		if w.ctx.Err() != nil || w.dc.BufferedAmount() > 2<<20 {
			return n, io.ErrClosedPipe
		}
		select {
		case w.credit <- struct{}{}:
		default:
			select {
			case <-w.ctx.Done():
				return n, io.ErrClosedPipe
			case <-time.After(90 * time.Second):
				return n, errors.New("slow reader")
			case w.credit <- struct{}{}:
			}
		}
		size := min(len(p), frameSize)
		if err = w.dc.Send(p[:size]); err != nil {
			return
		}
		n += size
		p = p[size:]
		w.touch()
	}
	return
}
