package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type DirectHTTPS struct {
	BindIP, Host, Certificate, Key string
	Automatic                      bool `json:",omitempty"`
}

type directServer struct {
	listener  net.Listener
	tls       *tls.Config
	authority string
	trust     *browserTrust
}

var dnsHostname = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)

func openDirectHTTPS(s DirectHTTPS, port int, storePath, profile string) (*directServer, error) {
	ip, err := netip.ParseAddr(s.BindIP)
	if err != nil || ip.Zone() != "" || !ip.Unmap().IsGlobalUnicast() {
		return nil, errors.New("이 Mac에 할당된 네트워크 IP를 입력하세요.")
	}
	ip = ip.Unmap()
	host := strings.ToLower(s.Host)
	if s.Automatic && host == "" {
		host = ip.String()
	}
	hostIP, err := netip.ParseAddr(host)
	if (err == nil && hostIP.Zone() != "") || (err != nil && (len(host) > 253 || !dnsHostname.MatchString(host))) {
		return nil, errors.New("접속 주소에 사용할 DNS 이름 또는 IP만 입력하세요.")
	}
	if err == nil {
		host = hostIP.Unmap().String()
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(ip.String(), strconv.Itoa(port)))
	if err != nil {
		return nil, fmt.Errorf("%s의 HTTPS 포트 %d를 열 수 없습니다. Mac의 IP와 포트 사용 상태를 확인하세요.", ip, port)
	}
	remote := &directServer{listener: listener, authority: net.JoinHostPort(host, strconv.Itoa(port))}
	if port == 443 {
		remote.authority = strings.TrimSuffix(remote.authority, ":443")
	}
	if s.Automatic {
		remote.tls, remote.trust, err = localTLS(profile, host)
	} else {
		var pair tls.Certificate
		pair, err = readTLSFiles(s, host, storePath)
		remote.tls = &tls.Config{Certificates: []tls.Certificate{pair}}
	}
	if err != nil {
		listener.Close()
		return nil, err
	}
	return remote, nil
}

func readTLSFiles(s DirectHTTPS, host, storePath string) (tls.Certificate, error) {
	store, err := filepath.EvalSymlinks(storePath)
	if err != nil {
		return tls.Certificate{}, storageError
	}
	for _, path := range []string{s.Certificate, s.Key} {
		if !filepath.IsAbs(path) {
			return tls.Certificate{}, errors.New("PEM 인증서와 개인 키 파일을 선택하세요.")
		}
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return tls.Certificate{}, errors.New("인증서 또는 개인 키 파일을 찾을 수 없습니다.")
		}
		rel, err := filepath.Rel(store, resolved)
		if err != nil || filepath.IsLocal(rel) {
			return tls.Certificate{}, errors.New("인증서와 개인 키는 저장소 밖에 두세요.")
		}
	}
	pair, err := tls.LoadX509KeyPair(s.Certificate, s.Key)
	if err != nil {
		return tls.Certificate{}, errors.New("PEM 인증서와 개인 키를 읽을 수 없거나 서로 일치하지 않습니다.")
	}
	if pair.Leaf == nil {
		pair.Leaf, err = x509.ParseCertificate(pair.Certificate[0])
		if err != nil {
			return tls.Certificate{}, errors.New("PEM 인증서를 읽을 수 없습니다.")
		}
	}
	now := time.Now()
	if pair.Leaf.VerifyHostname(host) != nil || now.Before(pair.Leaf.NotBefore) || now.After(pair.Leaf.NotAfter) {
		return tls.Certificate{}, errors.New("인증서의 접속 주소와 유효기간을 확인하세요.")
	}
	return pair, nil
}
