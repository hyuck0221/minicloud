package main

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// Set by build.sh. Source builds can check versions without trusting an
// arbitrary signing key on first use.
var hostVersion = "0.1.0"
var updatePublicKey string

const releaseAPI = "https://api.github.com/repos/hyuck0221/minicloud/releases"
const hostAsset = "minicloud-host.zip"

type hostRelease struct {
	version            string
	archive, signature int64
}

func versionNumber(value string) int {
	parts := strings.Split(value, ".")
	if len(parts) != 3 {
		return -1
	}
	number := 0
	for _, s := range parts {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 || n > 999 || strconv.Itoa(n) != s {
			return -1
		}
		number = number*1000 + n
	}
	return number
}

var githubClient = &http.Client{
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || req.URL.Scheme != "https" {
			return errors.New("GitHub 다운로드 주소를 확인할 수 없습니다.")
		}
		return nil
	},
}

func releaseData(ctx context.Context, client *http.Client, path, accept string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseAPI+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "minicloud-host/"+hostVersion)
	response, err := client.Do(req)
	if err != nil {
		return nil, errors.New("GitHub에 연결할 수 없습니다. 네트워크를 확인하세요.")
	}
	defer response.Body.Close()
	if response.StatusCode == 429 || response.StatusCode == 403 {
		return nil, errors.New("GitHub 요청이 제한되었습니다. 잠시 후 다시 확인하세요.")
	}
	if response.StatusCode != 200 || response.ContentLength > limit {
		return nil, errors.New("GitHub 릴리스를 가져오지 못했습니다.")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New("GitHub 다운로드가 완료되지 않았습니다.")
	}
	return data, nil
}

func latestHost(ctx context.Context, client *http.Client) (hostRelease, error) {
	var best hostRelease
	for page := 1; ; page++ {
		data, err := releaseData(ctx, client, fmt.Sprintf("?per_page=100&page=%d", page), "application/vnd.github+json", 8<<20)
		if err != nil {
			return hostRelease{}, err
		}
		var releases []struct {
			Tag               string `json:"tag_name"`
			Draft, Prerelease bool
			Assets            []struct {
				ID          int64
				Name, State string
			}
		}
		if json.Unmarshal(data, &releases) != nil || releases == nil {
			return hostRelease{}, errors.New("GitHub 릴리스 정보를 읽을 수 없습니다.")
		}
		for _, release := range releases {
			version, ok := strings.CutPrefix(release.Tag, "host/v")
			if !ok || release.Draft || release.Prerelease || versionNumber(version) <= versionNumber(best.version) {
				continue
			}
			best = hostRelease{version: version}
			for _, asset := range release.Assets {
				if asset.State != "uploaded" {
					continue
				}
				switch asset.Name {
				case hostAsset:
					best.archive = asset.ID
				case hostAsset + ".sig":
					best.signature = asset.ID
				}
			}
		}
		if len(releases) < 100 {
			break
		}
	}
	if best.version == "" {
		return best, errors.New("아직 공개된 호스트 릴리스가 없습니다.")
	}
	if best.archive <= 0 || best.signature <= 0 {
		return hostRelease{}, errors.New("최신 릴리스의 설치 파일 또는 서명이 없습니다.")
	}
	return best, nil
}

func (r hostRelease) download(ctx context.Context, client *http.Client, key ed25519.PublicKey) ([]byte, error) {
	// Resolve only numeric asset IDs under this repository. The signed bundle
	// itself must also assert the exact selected version before installation.
	fetch := func(id, limit int64) ([]byte, error) {
		return releaseData(ctx, client, fmt.Sprintf("/assets/%d", id), "application/octet-stream", limit)
	}
	sig, err := fetch(r.signature, ed25519.SignatureSize)
	if err != nil {
		return nil, err
	}
	zip, err := fetch(r.archive, 160<<20)
	if err != nil {
		return nil, err
	}
	if len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, zip, sig) {
		return nil, errors.New("호스트 업데이트 서명이 올바르지 않습니다. 설치를 중단했습니다.")
	}
	return zip, nil
}
