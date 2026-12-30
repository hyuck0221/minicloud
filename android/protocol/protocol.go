// Package protocol implements minicloud's authenticated wire format.
// Android owns TLS, the persistent signing keys and all local file handles.
package protocol

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/asn1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"filippo.io/age"
	"fmt"
	"io"
	"math/big"
	"strings"
)

var b64 = base64.StdEncoding
var invalid = errors.New("Mac의 연결 서명을 확인할 수 없습니다.")

type Session struct {
	key                  *ecdh.PrivateKey
	public, approver, id string
	remember             bool
	secret               []byte
}

func NewSession(der []byte, approver string, remember bool) (*Session, error) {
	parsed, err := x509.ParsePKIXPublicKey(der)
	pub, ok := parsed.(*ecdsa.PublicKey)
	if err != nil || !ok || pub.Curve != elliptic.P256() {
		return nil, invalid
	}
	raw, err := pub.Bytes()
	if err != nil {
		return nil, err
	}
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return &Session{key: key, public: b64.EncodeToString(raw), approver: approver, remember: remember}, nil
}
func (s *Session) Hello(known bool) string {
	data, _ := json.Marshal(map[string]any{"Public": s.public, "Ephemeral": b64.EncodeToString(s.key.PublicKey().Bytes()), "Remember": s.remember, "Reconnect": known, "Approver": s.approver})
	return string(data)
}
func (s *Session) Verify(reply string, pinned string) (string, error) {
	var r struct{ ID, Host, Ephemeral, Signature string }
	if json.Unmarshal([]byte(reply), &r) != nil || s.key == nil || len(r.ID) != 26 {
		return "", invalid
	}
	if pinned != "" && pinned != r.Host {
		return "", errors.New("Mac의 호스트 키가 변경되었습니다. Mac에서 확인하세요.")
	}
	raw, _ := b64.DecodeString(r.Host)
	host, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), raw)
	if err != nil {
		return "", invalid
	}
	transcript := fmt.Sprintf("minicloud/v1\n%s\n%s\n%s\n%s\n%s\n%t", r.ID, r.Host, r.Ephemeral, s.public, b64.EncodeToString(s.key.PublicKey().Bytes()), s.remember)
	if s.approver != "" {
		transcript += "\n" + s.approver
	}
	sig, _ := b64.DecodeString(r.Signature)
	hash := sha256.Sum256([]byte("host/" + transcript))
	if len(sig) != 64 || !ecdsa.Verify(host, hash[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		return "", invalid
	}
	raw, _ = b64.DecodeString(r.Ephemeral)
	peer, err := ecdh.P256().NewPublicKey(raw)
	if err != nil {
		return "", invalid
	}
	shared, err := s.key.ECDH(peer)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256([]byte(transcript))
	s.secret, err = hkdf.Key(sha256.New, shared, digest[:], "minicloud/session/v1", 32)
	s.id = r.ID
	s.key = nil
	return transcript, err
}
func Code(transcript string) string {
	d := sha256.Sum256([]byte(transcript))
	return fmt.Sprintf("%06d", new(big.Int).Mod(new(big.Int).SetBytes(d[:]), big.NewInt(1000000)))
}
func FinishSignature(der []byte) (string, error) {
	var sig struct{ R, S *big.Int }
	if rest, err := asn1.Unmarshal(der, &sig); err != nil || len(rest) != 0 || sig.R == nil || sig.S == nil || sig.R.BitLen() > 256 || sig.S.BitLen() > 256 {
		return "", invalid
	}
	return b64.EncodeToString(append(sig.R.FillBytes(make([]byte, 32)), sig.S.FillBytes(make([]byte, 32))...)), nil
}

type Request struct {
	auth string
	keys []byte
}

func (s *Session) Authorize(stamp, nonce, method, path, span string) *Request {
	msg := strings.Join([]string{s.id, stamp, nonce, method, path, span}, "\n")
	key, _ := hkdf.Key(sha256.New, s.secret, nil, "minicloud/request-mac", 32)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(msg))
	keys, _ := hkdf.Key(sha256.New, s.secret, nil, "minicloud/body/"+msg, 64)
	return &Request{strings.Join([]string{"Mini", s.id, stamp, nonce, b64.EncodeToString(mac.Sum(nil))}, " "), keys}
}
func (r *Request) Header() string { return r.auth }
func (r *Request) Seal(body []byte) ([]byte, error) {
	recipient, _ := age.NewScryptRecipient(b64.EncodeToString(r.keys[:32]))
	recipient.SetWorkFactor(10)
	var buf bytes.Buffer
	w, err := age.Encrypt(&buf, recipient)
	if err != nil {
		return nil, err
	}
	if _, err = w.Write(body); err != nil {
		return nil, err
	}
	if err = w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type Source interface{ Next() ([]byte, error) }
type input struct {
	src     Source
	pending []byte
}

func (i *input) Read(p []byte) (int, error) {
	if len(i.pending) == 0 {
		b, err := i.src.Next()
		if err != nil {
			return 0, err
		}
		if len(b) == 0 {
			return 0, io.EOF
		}
		i.pending = bytes.Clone(b)
	}
	n := copy(p, i.pending)
	i.pending = i.pending[n:]
	return n, nil
}

type Stream struct{ reader io.Reader }

func (r *Request) Open(src Source) (*Stream, error) {
	identity, _ := age.NewScryptIdentity(b64.EncodeToString(r.keys[32:]))
	identity.SetMaxWorkFactor(10)
	reader, err := age.Decrypt(&input{src: src}, identity)
	if err != nil {
		return nil, err
	}
	return &Stream{reader}, nil
}
func (s *Stream) Next() ([]byte, error) {
	buf := make([]byte, 65536)
	n, err := s.reader.Read(buf)
	if err == io.EOF {
		err = nil
	}
	return buf[:n], err
}
