package main

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Keep the replacement on the same volume. RENAME_SWAP leaves one complete
// app at the original path even if the machine shuts down during the swap.
type stagedHost struct {
	app, dir, version string
}

const stagePrefix = ".minicloud-update-"

func currentApp() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return "", err
	}
	app := filepath.Dir(filepath.Dir(filepath.Dir(exe)))
	if filepath.Ext(app) != ".app" || exe != filepath.Join(app, "Contents/MacOS/minicloud-server") {
		return "", errors.New("설치된 minicloud 앱에서 업데이트하세요.")
	}
	return app, nil
}

func validateHost(ctx context.Context, app, version string) error {
	badBundle := errors.New("앱 서명 또는 버전이 올바르지 않습니다.")
	if versionNumber(version) <= versionNumber(hostVersion) {
		return badBundle
	}
	plist := filepath.Join(app, "Contents/Info.plist")
	for field, want := range map[string]string{
		"CFBundleIdentifier":         "org.minicloud.host",
		"CFBundleExecutable":         "minicloud",
		"CFBundleShortVersionString": version,
	} {
		value, err := exec.CommandContext(ctx, "/usr/bin/plutil", "-extract", field, "raw", "-o", "-", plist).Output()
		if err != nil || strings.TrimSpace(string(value)) != want {
			return badBundle
		}
	}
	for _, file := range []string{"minicloud", "minicloud-server"} {
		i, err := os.Lstat(filepath.Join(app, "Contents/MacOS", file))
		if err != nil || !i.Mode().IsRegular() || i.Mode()&0111 == 0 {
			return badBundle
		}
	}
	if exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--deep", "--strict", app).Run() != nil {
		return badBundle
	}
	return nil
}

// Only called with a verified Ed25519 signature over the entire archive.
func prepareHost(ctx context.Context, archive []byte, version string, storage, profile string) (stagedHost, error) {
	app, err := currentApp()
	if err != nil {
		return stagedHost{}, err
	}
	for _, path := range []string{storage, profile} {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil || overlap(app, resolved) {
			return stagedHost{}, errors.New("앱을 저장소와 설정 폴더 밖으로 옮긴 뒤 다시 시도하세요.")
		}
	}
	return stageBundle(ctx, app, archive, version)
}

func stageBundle(ctx context.Context, app string, archive []byte, version string) (stagedHost, error) {
	dir, err := os.MkdirTemp(filepath.Dir(app), stagePrefix)
	if err != nil {
		return stagedHost{}, errors.New("앱 폴더에 쓸 수 없습니다. 앱을 쓰기 가능한 로컬 폴더로 옮기세요.")
	}
	zip := filepath.Join(dir, hostAsset)
	if os.WriteFile(zip, archive, 0600) != nil || exec.CommandContext(ctx, "/usr/bin/ditto", "-x", "-k", zip, dir).Run() != nil {
		os.RemoveAll(dir)
		return stagedHost{}, errors.New("설치 파일을 준비하지 못했습니다. 디스크 공간과 권한을 확인하세요.")
	}
	os.Remove(zip)
	if err := validateHost(ctx, filepath.Join(dir, "minicloud.app"), version); err != nil {
		os.RemoveAll(dir)
		return stagedHost{}, err
	}
	return stagedHost{app, dir, version}, nil
}

func (s stagedHost) start(port int, profile *os.Root) error {
	// Swift owns host.lock until its server has stopped and the app exits.
	// Pass a different open file description so we can wait on the lock
	// without depending on PID reuse or how the parent process is reaped.
	lock, err := profile.OpenFile("host.lock", os.O_RDWR, 0)
	if err != nil {
		return errors.New("실행 중인 Mac 앱을 확인할 수 없습니다.")
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != syscall.EWOULDBLOCK {
		return errors.New("Mac 앱을 실행한 뒤 다시 시도하세요.")
	}
	// Run a second copy of the old, trusted server. No network command or
	// download URL enters its argv. Swift exits only after Start succeeds.
	helper := exec.Command(filepath.Join(s.app, "Contents/MacOS/minicloud-server"),
		"--apply-update", filepath.Base(s.dir), s.version, strconv.Itoa(port))
	helper.ExtraFiles = []*os.File{lock}
	helper.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if helper.Start() != nil {
		return errors.New("업데이트 설치 프로그램을 시작할 수 없습니다.")
	}
	go helper.Wait()
	return nil
}

func applyUpdate(args []string) error {
	app, err := currentApp()
	if err != nil {
		return err
	}
	base, version := args[0], args[1]
	port, err := strconv.Atoi(args[2])
	if err != nil || port < 1 || port > 65535 ||
		filepath.Base(base) != base || !strings.HasPrefix(base, stagePrefix) || versionNumber(version) <= versionNumber(hostVersion) {
		return errors.New("업데이트 정보를 확인할 수 없습니다.")
	}
	stage := stagedHost{app, filepath.Join(filepath.Dir(app), base), version}
	if err := syscall.Flock(3, syscall.LOCK_EX); err != nil {
		return err
	}
	syscall.Close(3)
	return stage.replace(port, 90*time.Second)
}

func launchApp(app, result, probe string) (*exec.Cmd, error) {
	cmd := exec.Command(filepath.Join(app, "Contents/MacOS/minicloud"))
	cmd.Env = append(os.Environ(), "MINICLOUD_UPDATE_RESULT="+result, "MINICLOUD_UPDATE_PROBE="+probe)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd, cmd.Start()
}

func healthy(port int, version, probe string) bool {
	client := http.Client{Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	req, err := http.NewRequest("GET", "http://"+loopback(port)+"/api/health", nil)
	if err != nil {
		return false
	}
	req.Header.Set("X-Minicloud-Probe", probe)
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32))
	return err == nil && resp.StatusCode == 200 && resp.Header.Get("X-Minicloud-Version") == version && string(data) == "minicloud-ok"
}

func (s stagedHost) startAndVerify(port int, timeout time.Duration) bool {
	// Another copy listening on the same port must not trigger backup deletion.
	probe := rand.Text()
	cmd, err := launchApp(s.app, "updated", probe)
	if err != nil {
		return false
	}
	exited := make(chan struct{})
	go func() {
		cmd.Wait()
		close(exited)
	}()
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.After(timeout)
	for {
		select {
		case <-exited:
			return false
		case <-ticker.C:
			if healthy(port, s.version, probe) {
				return true
			}
		case <-deadline:
			cmd.Process.Kill()
			<-exited
			return false
		}
	}
}

func (s stagedHost) replace(port int, timeout time.Duration) error {
	next := filepath.Join(s.dir, "minicloud.app")
	swap := func() error { return unix.RenamexNp(s.app, next, unix.RENAME_SWAP) }
	if err := swap(); err == nil {
		if s.startAndVerify(port, timeout) {
			return os.RemoveAll(s.dir)
		}
		// Never delete the backup if the filesystem cannot undo the swap.
		if err := swap(); err != nil {
			return err
		}
	}
	os.RemoveAll(s.dir)
	cmd, err := launchApp(s.app, "rollback", "")
	if err == nil {
		go cmd.Wait()
	}
	return err
}
