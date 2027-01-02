package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"sync"
	"time"
)

// Only the head may stream a body. Queued browsers retain the original File objects.
type ticket struct {
	owner                        *session
	offset                       int64
	busy                         bool
	pipe                         *io.PipeWriter
	result                       chan error
	idle                         *time.Timer
	ID, Batch                    string
	Name, Path                   string
	Size                         int64
	running, canceled, committed bool
	abort                        func()
}
type uploadQueue struct {
	mu      sync.Mutex
	jobs    []*ticket
	expiry  *time.Timer
	drained chan struct{}
}

// Reserving the empty queue and pausing admission must be one operation.
// Every way a ticket can leave the head (including expiry) calls arm.
func (q *uploadQueue) drain() <-chan struct{} {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.drained = make(chan struct{})
	if len(q.jobs) == 0 {
		close(q.drained)
	}
	return q.drained
}

func (q *uploadQueue) resume() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.drained = nil
}

func (q *uploadQueue) arm() {
	if q.expiry != nil {
		q.expiry.Stop()
	}
	if len(q.jobs) == 0 && q.drained != nil {
		select {
		case <-q.drained:
		default:
			close(q.drained)
		}
	}
	if len(q.jobs) == 0 || q.jobs[0].running {
		return
	}
	head := q.jobs[0]
	// A closed tab must not block other batches indefinitely.
	q.expiry = time.AfterFunc(45*time.Second, func() {
		q.mu.Lock()
		defer q.mu.Unlock()
		if len(q.jobs) == 0 || q.jobs[0] != head || head.running {
			return
		}
		for len(q.jobs) > 0 && q.jobs[0].Batch == head.Batch {
			q.jobs = q.jobs[1:]
		}
		q.arm()
	})
}
func (q *uploadQueue) enqueue(w http.ResponseWriter, r *http.Request, s Store) {
	var specs []struct {
		Name, Path string
		Size       int64
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&specs) != nil || len(specs) == 0 || len(specs) > 5000 {
		http.Error(w, "한 번에 1~5000개까지 추가할 수 있습니다.", 400)
		return
	}
	batch := rand.Text()
	ids := make([]string, len(specs))
	jobs := make([]*ticket, len(specs))
	for i, v := range specs {
		if !valid(v.Name) || !s.check(v.Path, false) || v.Size < 0 {
			http.Error(w, "파일 이름 또는 대상 폴더를 확인하세요.", 400)
			return
		}
		ids[i] = rand.Text()
		jobs[i] = &ticket{owner: client(r), ID: ids[i], Batch: batch, Name: v.Name, Path: v.Path, Size: v.Size}
	}
	q.mu.Lock()
	if q.drained != nil && len(q.jobs) == 0 {
		q.mu.Unlock()
		http.Error(w, "호스트 업데이트 중입니다. 재시작 후 다시 업로드하세요.", http.StatusServiceUnavailable)
		return
	}
	if len(q.jobs)+len(jobs) > 10000 {
		q.mu.Unlock()
		http.Error(w, "업로드 대기열이 가득 찼습니다.", 429)
		return
	}
	q.jobs = append(q.jobs, jobs...)
	if owner := client(r); owner != nil {
		owner.watchQueue.Do(func() { context.AfterFunc(owner.ctx, func() { q.drop(owner) }) })
	}
	if len(q.jobs) == len(jobs) {
		q.arm()
	}
	q.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(ids)
}
func (q *uploadQueue) control(w http.ResponseWriter, id string, cancel bool, owner *session) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for i, t := range q.jobs {
		if t.ID != id || owner != t.owner {
			continue
		}
		if !cancel {
			if i == 0 && !t.running {
				w.WriteHeader(200)
			} else {
				w.WriteHeader(202)
			}
			return
		}
		if t.committed {
			http.Error(w, "이미 저장된 파일입니다.", 409)
			return
		}
		if t.running {
			t.canceled = true
			t.abort()
		} else {
			q.jobs = append(q.jobs[:i], q.jobs[i+1:]...)
			if i == 0 {
				q.arm()
			}
		}
		w.WriteHeader(204)
		return
	}
	http.Error(w, "대기 항목이 만료되었습니다.", 410)
}

func (q *uploadQueue) drop(owner *session) {
	q.mu.Lock()
	defer q.mu.Unlock()
	keep := q.jobs[:0]
	for _, t := range q.jobs {
		if t.owner == owner {
			if !t.running {
				continue
			}
			if !t.committed {
				t.canceled = true
				t.abort()
			}
		}
		keep = append(keep, t)
	}
	clear(q.jobs[len(keep):])
	q.jobs = keep
	q.arm()
}

// Exactly one staging writer consumes all authenticated blocks of a ticket.
// Acknowledging a block only after the pipe write applies disk backpressure.
func (q *uploadQueue) receive(w http.ResponseWriter, r *http.Request, s Store, changes *updates) {
	query := r.URL.Query()
	owner := client(r)
	var offset int64
	if owner != nil {
		var err error
		offset, err = strconv.ParseInt(query.Get("offset"), 10, 64)
		if err != nil || r.ContentLength > 1<<20 {
			http.Error(w, "잘못된 전송 구간입니다.", 400)
			return
		}
	}
	q.mu.Lock()
	if len(q.jobs) == 0 || q.jobs[0].ID != query.Get("id") || q.jobs[0].owner != owner {
		q.mu.Unlock()
		http.Error(w, "업로드 순서를 확인하세요.", 409)
		return
	}
	t := q.jobs[0]
	if t.busy || t.canceled || offset != t.offset || r.ContentLength < 0 || r.ContentLength > t.Size-offset || (r.ContentLength == 0 && t.Size > 0) || (owner == nil && t.Size != r.ContentLength) {
		q.mu.Unlock()
		http.Error(w, "전송 순서와 크기를 확인하세요.", 409)
		return
	}
	if !t.running {
		t.running = true
		q.arm()
		in, out := io.Pipe()
		t.pipe = out
		t.abort = func() { out.CloseWithError(fs.ErrClosed) }
		t.idle = time.AfterFunc(2*time.Minute, t.abort)
		t.result = make(chan error, 1)
		go q.writeFile(t, in, s, changes)
	}
	t.busy = true
	t.idle.Reset(2 * time.Minute)
	q.mu.Unlock()
	n, err := io.Copy(t.pipe, r.Body)
	q.mu.Lock()
	t.offset += n
	if err == nil && n == r.ContentLength && !t.canceled && r.Context().Err() == nil {
		if t.offset < t.Size {
			t.busy = false
			q.mu.Unlock()
			w.WriteHeader(202)
			return
		}
		t.pipe.Close()
	} else {
		t.canceled = true
		t.abort()
	}
	q.mu.Unlock()
	err = <-t.result
	if errors.Is(err, fs.ErrExist) {
		http.Error(w, "같은 이름의 항목이 이미 있습니다. 휴지통도 확인하세요.", 409)
		return
	}
	if err != nil {
		http.Error(w, "전송 중단 또는 저장 실패", 400)
		return
	}
	w.WriteHeader(201)
}

func (q *uploadQueue) writeFile(t *ticket, in *io.PipeReader, s Store, changes *updates) {
	changes.write.Lock()
	changes.uploading = t.Path
	changes.write.Unlock()
	target := path.Join(t.Path, t.Name)
	var err error
	if !s.check(t.Path, false) {
		err = fs.ErrInvalid
	} else if existing, e := s.Lstat(target); e == nil && s.hidden(existing) {
		err = fs.ErrExist
	} else {
		err = s.stage(target, in, func(tmp string) error {
			changes.write.Lock()
			defer changes.write.Unlock()
			q.mu.Lock()
			defer q.mu.Unlock()
			if t.canceled || t.offset != t.Size || (t.owner != nil && t.owner.ctx.Err() != nil) {
				return fs.ErrClosed
			}
			err := publish(s.Root, tmp, target)
			t.committed = err == nil
			return err
		})
	}
	in.CloseWithError(err)
	t.idle.Stop()
	changes.write.Lock()
	changes.uploading = ""
	changes.write.Unlock()
	q.mu.Lock()
	q.jobs = q.jobs[1:]
	q.arm()
	q.mu.Unlock()
	if err == nil {
		changes.changed(s, target)
	}
	t.result <- err
}
