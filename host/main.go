package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"filippo.io/age"
	kc "github.com/keybase/go-keychain"
)

const defaultPort = 47831

func loopback(port int) string { return fmt.Sprintf("127.0.0.1:%d", port) }

const service = "org.minicloud.host.age"
const marker = ".minicloud.json"

type Metadata struct {
	ID          string
	Encrypted   bool
	Fingerprint string
}
type Config struct {
	Metadata
	Path string
	Port int
}
type Setup struct {
	Port      int
	Path      string
	Encrypted bool
}
type Store struct {
	*os.Root
	key   *age.X25519Identity
	lock  *os.File
	trash *trashStore
}

func save(r *os.Root, name string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp := ".tmp-" + rand.Text()
	defer r.Remove(tmp)
	if err = r.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	return publish(r, tmp, name)
}

var keyError = errors.New("Keychain 키가 없거나 일치하지 않습니다. 로그인 키체인과 접근 권한을 확인하세요.")
var storageError = errors.New("저장 위치에 접근하거나 쓸 수 없습니다. 디스크 연결과 폴더 권한을 확인하세요.")

func loadKey(m Metadata) (*age.X25519Identity, error) {
	data, e := kc.GetGenericPassword(service, m.ID, "", "")
	if e != nil {
		return nil, keyError
	}
	k, e := age.ParseX25519Identity(string(data))
	if e != nil || fingerprint(k) != m.Fingerprint {
		return nil, keyError
	}
	return k, nil
}
func fingerprint(k *age.X25519Identity) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(k.Recipient().String())))
}
func readConfig(dir *os.Root, s Setup) (Config, bool, error) {
	var c Config
	raw, e := dir.ReadFile("config.json")
	fresh := os.IsNotExist(e)
	if fresh {
		c = Config{Path: s.Path, Port: s.Port, Metadata: Metadata{Encrypted: s.Encrypted}}
	} else if e != nil || json.Unmarshal(raw, &c) != nil {
		return c, false, errors.New("저장된 설정을 읽을 수 없습니다. config.json을 확인하세요.")
	}
	if c.Port == 0 {
		c.Port = defaultPort
	}
	if !filepath.IsAbs(c.Path) {
		return c, false, errors.New("저장 폴더를 선택하세요.")
	}
	return c, fresh, nil
}

// Never expose a second repository inside the current file tree.
func overlap(a, b string) bool {
	a = strings.ToLower(filepath.Clean(a))
	b = strings.ToLower(filepath.Clean(b))
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}
func candidate(old Config, next Setup) (Config, bool, error) {
	if !filepath.IsAbs(next.Path) || next.Port < 1 || next.Port > 65535 {
		return old, false, errors.New("저장 위치와 웹 포트(1~65535)를 확인하세요.")
	}
	if next.Path == old.Path {
		if next.Encrypted != old.Encrypted {
			return old, false, errors.New("암호화 방식을 바꾸려면 다른 빈 폴더를 선택하세요.")
		}
		old.Port = next.Port
		return old, false, nil
	}
	if overlap(next.Path, old.Path) {
		return old, false, errors.New("기존 저장소와 겹치지 않는 폴더를 선택하세요.")
	}
	return Config{Path: next.Path, Port: next.Port, Metadata: Metadata{Encrypted: next.Encrypted}}, true, nil
}
func openStore(c Config, fresh bool) (Config, Store, error) {
	if fresh {
		// A repository inside another one would expose its files through the parent.
		resolved, err := filepath.EvalSymlinks(c.Path)
		if err != nil {
			return c, Store{}, storageError
		}
		for parent := filepath.Dir(resolved); parent != "/"; parent = filepath.Dir(parent) {
			if _, err = os.Lstat(filepath.Join(parent, marker)); err == nil {
				return c, Store{}, errors.New("다른 minicloud 저장소 내부에는 저장소를 만들 수 없습니다.")
			}
		}
	}
	info, e := os.Lstat(c.Path)
	if e != nil || !info.IsDir() {
		return c, Store{}, storageError
	}
	r, e := os.OpenRoot(c.Path)
	if e != nil {
		return c, Store{}, storageError
	}
	defer r.Close()
	lock, e := r.Open(".")
	if e != nil {
		return c, Store{}, storageError
	}
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		lock.Close()
		return c, Store{}, errors.New("저장소가 이미 사용 중이거나 잠금을 지원하지 않습니다.")
	}
	keepLock := false
	defer func() {
		if !keepLock {
			lock.Close()
		}
	}()
	entries, e := lock.ReadDir(-1)
	if e != nil {
		return c, Store{}, storageError
	}
	empty := true
	for _, v := range entries {
		if v.Name() != ".DS_Store" {
			empty = false
		}
	}
	if fresh && empty {
		c.Metadata = Metadata{ID: rand.Text(), Encrypted: c.Encrypted}
		if r.Mkdir("files", 0700) != nil {
			return c, Store{}, storageError
		}
		initialized := false
		defer func() {
			if !initialized {
				r.Remove("files")
			}
		}()
		if c.Encrypted {
			k, err := age.GenerateX25519Identity()
			if err != nil {
				return c, Store{}, keyError
			}
			item := kc.NewGenericPassword(service, c.ID, "minicloud", []byte(k.String()), "")
			item.SetSynchronizable(kc.SynchronizableNo)
			item.SetAccessible(kc.AccessibleWhenUnlockedThisDeviceOnly)
			if kc.AddItem(item) != nil {
				return c, Store{}, keyError
			}
			c.Fingerprint = fingerprint(k)
		}
		if save(r, marker, c.Metadata) != nil {
			if c.Encrypted {
				kc.DeleteGenericPasswordItem(service, c.ID)
			}
			return c, Store{}, storageError
		}
		initialized = true
	} else {
		var m Metadata
		fi, err := r.Lstat(marker)
		if err != nil || !fi.Mode().IsRegular() {
			return c, Store{}, errors.New("빈 폴더 또는 minicloud가 초기화한 폴더를 선택하세요.")
		}
		b, err := r.ReadFile(marker)
		if err != nil || json.Unmarshal(b, &m) != nil || len(m.ID) < 26 || m.Encrypted != (m.Fingerprint != "") || (!fresh && c.Metadata != m) || (fresh && c.Encrypted != m.Encrypted) {
			return c, Store{}, errors.New("저장소 정보 또는 암호화 모드가 일치하지 않습니다. 기존 설정을 확인하세요.")
		}
		c.Metadata = m
	}
	var k *age.X25519Identity
	if c.Encrypted {
		k, e = loadKey(c.Metadata)
		if e != nil {
			return c, Store{}, e
		}
	}
	fi, e := r.Lstat("files")
	if e != nil || !fi.IsDir() {
		return c, Store{}, storageError
	}
	data, e := r.OpenRoot("files")
	if e != nil {
		return c, Store{}, storageError
	}
	probe := ".check-" + rand.Text()
	if data.WriteFile(probe, []byte{1}, 0600) != nil || data.Remove(probe) != nil {
		data.Close()
		return c, Store{}, storageError
	}
	store := Store{data, k, lock, new(trashStore)}
	if store.loadTrash() != nil {
		data.Close()
		return c, Store{}, errors.New("휴지통 인덱스를 읽을 수 없습니다. 저장소와 백업을 확인하세요.")
	}
	keepLock = true
	return c, store, nil
}
func (s Store) closeAll() { s.Close(); s.lock.Close() }

type running struct {
	Config
	store    Store
	listener net.Listener
	warning  string
}

func (a running) close() { a.listener.Close(); a.store.closeAll() }

func activate(dir *os.Root, c Config, fresh, apply bool) (running, error) {
	if c.Port < 1 || c.Port > 65535 {
		return running{}, errors.New("웹 포트는 1~65535 범위로 입력하세요.")
	}
	l, e := net.Listen("tcp4", loopback(c.Port))
	if e != nil {
		return running{}, fmt.Errorf("%d 포트를 열 수 없습니다. 포트를 변경하거나 사용 중인 앱을 종료하세요.", c.Port)
	}
	c, store, e := openStore(c, fresh)
	if e != nil {
		l.Close()
		return running{}, e
	}
	a := running{Config: c, store: store, listener: l}
	if apply {
		tmp := ".config-" + rand.Text()
		defer dir.Remove(tmp)
		if e = save(dir, tmp, c); e == nil {
			e = dir.Rename(tmp, "config.json")
		}
	} else if fresh {
		e = save(dir, "config.json", c)
	}
	if e != nil {
		a.close()
		return running{}, errors.New("앱 설정을 저장할 수 없습니다. 설정 폴더 권한을 확인하세요.")
	}
	if apply {
		dir.Remove("pending.json")
	}
	return a, nil
}

func launch(dir *os.Root, s Setup) (running, error) {
	old, fresh, e := readConfig(dir, s)
	if e != nil {
		return running{}, e
	}
	raw, e := dir.ReadFile("pending.json")
	if fresh || os.IsNotExist(e) {
		return activate(dir, old, fresh, false)
	}
	var next Setup
	if e != nil || json.Unmarshal(raw, &next) != nil {
		e = errors.New("대기 중인 설정을 읽지 못했습니다.")
	} else {
		var c Config
		var different bool
		c, different, e = candidate(old, next)
		if e == nil {
			var a running
			a, e = activate(dir, c, different, true)
			if e == nil {
				return a, nil
			}
		}
	}
	fallback, err := activate(dir, old, false, false)
	if err != nil {
		return running{}, fmt.Errorf("%v 이전 설정으로도 시작하지 못했습니다. %v", e, err)
	}
	fallback.warning = e.Error() + " 이전 설정으로 실행 중입니다."
	return fallback, nil
}

func run() error {
	if len(os.Args) != 2 {
		return errors.New("설정 폴더가 필요합니다.")
	}
	dir, e := os.OpenRoot(os.Args[1])
	if e != nil {
		return storageError
	}
	defer dir.Close()
	var s Setup
	dec := json.NewDecoder(os.Stdin)
	if dec.Decode(&s) != nil {
		return errors.New("시작 정보를 읽지 못했습니다.")
	}
	a, e := launch(dir, s)
	if e != nil {
		return e
	}
	defer a.close()
	c, store, l := a.Config, a.store, a.listener
	go func() { io.Copy(io.Discard, os.Stdin); l.Close() }()
	go func() {
		for {
			var st syscall.Statfs_t
			if syscall.Statfs(c.Path, &st) == nil {
				used, count, err := store.usage()
				if err == nil {
					json.NewEncoder(os.Stdout).Encode(map[string]any{"Files": count, "Port": c.Port, "Warning": a.warning, "Path": c.Path, "Encrypted": c.Encrypted, "Used": used, "Total": st.Blocks * uint64(st.Bsize), "Free": st.Bavail * uint64(st.Bsize)})
				} else {
					fmt.Println(`{"Error":"파일 목록을 확인할 수 없습니다."}`)
				}
			} else {
				fmt.Println(`{"Error":"저장 볼륨 연결을 확인하세요."}`)
			}
			time.Sleep(5 * time.Second)
		}
	}()
	srv := http.Server{Handler: handler(store, c.Port, os.Getenv("MINICLOUD_PROXY_HOST")), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute, ErrorLog: log.New(io.Discard, "", 0)}
	srv.Serve(l)
	return nil
}
func main() {
	if e := run(); e != nil {
		json.NewEncoder(os.Stdout).Encode(map[string]string{"Error": e.Error()})
		os.Exit(1)
	}
}
