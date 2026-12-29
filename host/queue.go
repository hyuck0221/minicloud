package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"path"
	"sync"
	"time"
)

// Only the head may stream a body. Queued browsers retain the original File objects.
type ticket struct {
	ID, Batch                    string
	Name, Path                   string
	Size                         int64
	running, canceled, committed bool
	abort                        func()
}
type uploadQueue struct {
	mu     sync.Mutex
	jobs   []*ticket
	expiry *time.Timer
}

func (q *uploadQueue) arm() {
	if q.expiry != nil {
		q.expiry.Stop()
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
		jobs[i] = &ticket{ID: ids[i], Batch: batch, Name: v.Name, Path: v.Path, Size: v.Size}
	}
	q.mu.Lock()
	if len(q.jobs)+len(jobs) > 10000 {
		q.mu.Unlock()
		http.Error(w, "업로드 대기열이 가득 찼습니다.", 429)
		return
	}
	q.jobs = append(q.jobs, jobs...)
	if len(q.jobs) == len(jobs) {
		q.arm()
	}
	q.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(ids)
}
func (q *uploadQueue) control(w http.ResponseWriter, id string, cancel bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for i, t := range q.jobs {
		if t.ID != id {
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

type timedBody struct {
	io.Reader
	c *http.ResponseController
	q *uploadQueue
	t *ticket
}

func (b timedBody) Read(p []byte) (int, error) {
	b.q.mu.Lock()
	if b.t.canceled {
		b.q.mu.Unlock()
		return 0, fs.ErrClosed
	}
	b.c.SetReadDeadline(time.Now().Add(2 * time.Minute))
	b.q.mu.Unlock()
	return b.Reader.Read(p)
}
func (q *uploadQueue) receive(w http.ResponseWriter, r *http.Request, s Store, changes *updates) {
	q.mu.Lock()
	if len(q.jobs) == 0 || q.jobs[0].ID != r.URL.Query().Get("id") || q.jobs[0].running {
		q.mu.Unlock()
		http.Error(w, "업로드 순서를 확인하세요.", 409)
		return
	}
	t := q.jobs[0]
	t.running = true
	q.arm()
	controller := http.NewResponseController(w)
	t.abort = func() { controller.SetReadDeadline(time.Now()) }
	q.mu.Unlock()
	changes.write.Lock()
	changes.uploading = t.Path
	changes.write.Unlock()
	target := path.Join(t.Path, t.Name)
	var err error
	if r.ContentLength != t.Size || !s.check(t.Path, false) {
		err = fs.ErrInvalid
	} else if existing, e := s.Lstat(target); e == nil && s.hidden(existing) {
		err = fs.ErrExist
	} else {
		err = s.stage(target, timedBody{r.Body, controller, q, t}, func(tmp string) (commitErr error) {
			changes.write.Lock()
			defer changes.write.Unlock()
			q.mu.Lock()
			defer q.mu.Unlock()
			defer func() { t.committed = commitErr == nil }()
			if t.canceled || r.Context().Err() != nil {
				return fs.ErrClosed
			}
			return publish(s.Root, tmp, target)
		})
	}
	changes.write.Lock()
	changes.uploading = ""
	changes.write.Unlock()
	q.mu.Lock()
	q.jobs = q.jobs[1:]
	q.arm()
	q.mu.Unlock()
	controller.SetReadDeadline(time.Time{})
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			http.Error(w, "같은 이름의 항목이 이미 있습니다. 휴지통도 확인하세요.", 409)
		} else {
			http.Error(w, "전송 중단 또는 저장 실패", 400)
		}
		return
	}
	changes.changed(s, target)
	w.WriteHeader(201)
}
