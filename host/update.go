package main

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"sync"
	"time"
)

type updateStatus struct {
	Current, Latest, Status, Message   string
	Available, CanUpdate, HasUpdateKey bool
}

type hostUpdater struct {
	auth   *devices
	queue  *uploadQueue
	key    ed25519.PublicKey
	client *http.Client
	config Config

	mu              sync.Mutex
	release         hostRelease
	status, message string

	mutations sync.RWMutex
	stopping  bool
}

func newHostUpdater(auth *devices, queue *uploadQueue, config Config) *hostUpdater {
	key, err := b64.DecodeString(updatePublicKey)
	if err != nil {
		key = nil
	}
	u := &hostUpdater{auth: auth, queue: queue, key: key, client: githubClient, config: config, status: "idle"}
	switch os.Getenv("MINICLOUD_UPDATE_RESULT") {
	case "updated":
		u.status, u.message = "current", "새 버전을 설치하고 서버를 재시작했습니다."
	case "rollback":
		u.status, u.message = "failed", "업데이트에 실패해 이전 버전으로 재시작했습니다."
	}
	return u
}

// Only the private stdin channel from the Mac uses a nil session. Always
// consult the live registry so permission changes take effect without re-pairing.
func (u *hostUpdater) allowed(s *session) bool {
	if s == nil {
		return true
	}
	u.auth.mu.Lock()
	defer u.auth.mu.Unlock()
	return s.ctx.Err() == nil && time.Now().Before(s.expires) && u.auth.registry.Keys[s.ID].CanUpdate
}

const noUpdateKey = "이 빌드에는 업데이트 검증 키가 없습니다. GitHub 릴리스에서 호스트를 설치하세요."

func (u *hostUpdater) snapshot(s *session) updateStatus {
	authorized := u.allowed(s)
	u.mu.Lock()
	defer u.mu.Unlock()
	v := u.release.version
	state := updateStatus{
		Current: hostVersion, Latest: v, Status: u.status, Message: u.message,
		Available:    versionNumber(v) > versionNumber(hostVersion),
		CanUpdate:    authorized && len(u.key) == ed25519.PublicKeySize,
		HasUpdateKey: len(u.key) == ed25519.PublicKeySize,
	}
	if !state.HasUpdateKey {
		switch state.Status {
		case "ready":
			state.Message = "최신 버전은 " + v + "입니다. " + noUpdateKey
		case "idle":
			state.Message = noUpdateKey
		}
	}
	return state
}

func (u *hostUpdater) set(status, message string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.status, u.message = status, message
	u.auth.notify()
}

func (u *hostUpdater) check() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	release, err := latestHost(ctx, u.client)
	u.mu.Lock()
	defer u.mu.Unlock()
	if err != nil {
		u.status, u.message = "failed", err.Error()
	} else {
		u.release = release
		if versionNumber(release.version) > versionNumber(hostVersion) {
			u.status, u.message = "ready", "새 버전 "+release.version+"을 설치할 수 있습니다."
		} else {
			u.status, u.message = "current", "최신 버전을 사용하고 있습니다."
		}
	}
	u.auth.notify()
}

var deniedUpdate = errors.New("Mac의 연결 기기에서 이 기기에 업데이트를 허용하세요.")
var pendingSettings = errors.New("Mac에서 저장한 설정을 적용하거나 취소한 후 다시 시도하세요.")

func (u *hostUpdater) preflight(s *session) error {
	if !u.allowed(s) {
		return deniedUpdate
	}
	if _, err := u.auth.dir.Lstat("pending.json"); !os.IsNotExist(err) {
		return pendingSettings
	}
	return nil
}

func (u *hostUpdater) install(s *session, release hostRelease, drained <-chan struct{}) error {
	// The HTTP request finishes immediately. A disconnected client can
	// reconnect, but revoking its session or permission stops installation.
	var revoked <-chan struct{}
	if s != nil {
		revoked = s.ctx.Done()
	}
	select {
	case <-drained:
	case <-revoked:
		return deniedUpdate
	}
	if err := u.preflight(s); err != nil {
		return err
	}
	u.set("downloading", "업데이트를 다운로드하고 서명을 확인하는 중입니다.")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	archive, err := release.download(ctx, u.client, u.key)
	if err != nil {
		return err
	}
	stage, err := prepareHost(ctx, archive, release.version, u.config.Path, u.auth.dir.Name())
	if err != nil {
		return err
	}

	u.mutations.Lock()
	defer u.mutations.Unlock()
	if err = u.preflight(s); err == nil {
		err = stage.start(u.config.Port, u.auth.dir)
	}
	if err != nil {
		os.RemoveAll(stage.dir)
		return err
	}
	u.stopping = true
	u.set("installing", "앱을 교체하고 서버를 재시작합니다.")
	return nil
}

func (u *hostUpdater) request(s *session, action, version string) error {
	if !u.allowed(s) {
		return deniedUpdate
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	switch u.status {
	case "checking", "waiting", "downloading", "installing":
		return errors.New("이미 업데이트를 진행하고 있습니다.")
	}
	switch action {
	case "update-check":
		u.release = hostRelease{}
		u.status, u.message = "checking", "GitHub에서 최신 버전을 확인하고 있습니다."
		go u.check()
	case "update-install":
		if len(u.key) != ed25519.PublicKeySize {
			return errors.New(noUpdateKey)
		}
		if version != u.release.version || versionNumber(version) <= versionNumber(hostVersion) {
			return errors.New("새 버전을 다시 확인하세요.")
		}
		u.status, u.message = "waiting", "진행 중이거나 예약된 업로드가 끝나면 업데이트를 시작합니다."
		drained := u.queue.drain()
		go func(release hostRelease) {
			if err := u.install(s, release, drained); err != nil {
				u.queue.resume()
				u.set("failed", err.Error())
			}
		}(u.release)
	default:
		return errors.New("잘못된 업데이트 요청입니다.")
	}
	u.auth.notify()
	return nil
}

func (u *hostUpdater) serve(w http.ResponseWriter, r *http.Request) {
	s := client(r)
	if s == nil {
		http.Error(w, "기기 인증이 필요합니다.", 401)
		return
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /api/update":
	case "POST /api/update/check", "POST /api/update/install":
		var msg struct{ Version string }
		action := "update-check"
		if r.URL.Path == "/api/update/install" {
			action = "update-install"
			if json.NewDecoder(r.Body).Decode(&msg) != nil {
				http.Error(w, "업데이트할 버전을 확인하세요.", 400)
				return
			}
		}
		if err := u.request(s, action, msg.Version); err != nil {
			code := 409
			if errors.Is(err, deniedUpdate) {
				code = 403
			}
			http.Error(w, err.Error(), code)
			return
		}
	default:
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(u.snapshot(s))
}
