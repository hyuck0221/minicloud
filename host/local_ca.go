package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"time"

	kc "github.com/keybase/go-keychain"
)

const localCAService = "org.minicloud.host.https-ca"

type browserTrust struct {
	Certificate []byte
	Fingerprint string
}

func localTLS(profile, host string) (*tls.Config, *browserTrust, error) {
	now := time.Now()
	ca, signer, err := loadLocalCA(profile, now)
	if err != nil {
		return nil, nil, errors.New("신뢰용 인증서를 준비할 수 없습니다. 로그인 Keychain의 잠금과 접근 권한을 확인하세요.")
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	leaf := &x509.Certificate{
		NotBefore:   now.Add(-5 * time.Minute),
		NotAfter:    now.AddDate(1, 0, 0),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if leaf.NotAfter.After(ca.NotAfter) {
		leaf.NotAfter = ca.NotAfter
	}
	if ip := net.ParseIP(host); ip != nil {
		leaf.IPAddresses = []net.IP{ip}
	} else {
		leaf.DNSNames = []string{host}
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, ca, key.Public(), signer)
	if err != nil {
		return nil, nil, err
	}
	pair := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	trust := &browserTrust{Certificate: ca.Raw, Fingerprint: fmt.Sprintf("%X", sha256.Sum256(ca.Raw))}
	return &tls.Config{Certificates: []tls.Certificate{pair}}, trust, nil
}

func loadLocalCA(profile string, now time.Time) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	resolved, err := filepath.EvalSymlinks(profile)
	if err != nil {
		return nil, nil, err
	}
	account := fmt.Sprintf("%x", sha256.Sum256([]byte(resolved)))
	data, err := kc.GetGenericPassword(localCAService, account, "", "")
	if err != nil {
		return nil, nil, err
	}
	defer clear(data)
	type identity struct {
		Certificate []byte
		Key         []byte
	}
	if data != nil {
		var saved identity
		if err := json.Unmarshal(data, &saved); err != nil {
			return nil, nil, err
		}
		defer clear(saved.Key)
		cert, err := x509.ParseCertificate(saved.Certificate)
		if err != nil {
			return nil, nil, err
		}
		key, err := x509.ParseECPrivateKey(saved.Key)
		if err != nil || !key.PublicKey.Equal(cert.PublicKey) || cert.CheckSignatureFrom(cert) != nil || now.Before(cert.NotBefore) {
			return nil, nil, errors.New("invalid minicloud CA identity")
		}
		if now.Before(cert.NotAfter) {
			return cert, key, nil
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	root := &x509.Certificate{
		Subject:               pkix.Name{CommonName: "minicloud Local CA " + rand.Text()[:6]},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.AddDate(5, 0, 0),
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
		KeyUsage:              x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, root, root, key.Public(), key)
	if err != nil {
		return nil, nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, err
	}
	keyBytes, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	defer clear(keyBytes)
	encoded, err := json.Marshal(identity{Certificate: der, Key: keyBytes})
	if err != nil {
		return nil, nil, err
	}
	defer clear(encoded)
	if data == nil {
		item := kc.NewGenericPassword(localCAService, account, "minicloud Local HTTPS CA", encoded, "")
		item.SetSynchronizable(kc.SynchronizableNo)
		item.SetAccessible(kc.AccessibleWhenUnlockedThisDeviceOnly)
		err = kc.AddItem(item)
	} else {
		query := kc.NewItem()
		query.SetSecClass(kc.SecClassGenericPassword)
		query.SetService(localCAService)
		query.SetAccount(account)
		update := kc.NewItem()
		update.SetData(encoded)
		err = kc.UpdateItem(query, update)
	}
	if err != nil {
		return nil, nil, err
	}
	return cert, key, nil
}
