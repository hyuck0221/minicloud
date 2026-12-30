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
	"encoding/json"
	"fmt"
	"io"
	"testing"

	"filippo.io/age"
)

type chunks struct{ b []byte }

func (c *chunks) Next() ([]byte, error) {
	n := min(len(c.b), 8191)
	b := c.b[:n]
	c.b = c.b[n:]
	return b, nil
}

func TestStream(t *testing.T) {
	r := (&Session{id: "test", secret: make([]byte, 32)}).Authorize("1", "nonce", "GET", "/api/download?path=x", "")
	for _, size := range []int{0, 1, 65536, 200000} {
		data := bytes.Repeat([]byte{42}, size)
		rec, _ := age.NewScryptRecipient(b64.EncodeToString(r.keys[32:]))
		rec.SetWorkFactor(10)
		var sealed bytes.Buffer
		w, err := age.Encrypt(&sealed, rec)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(data); err != nil {
			t.Fatal(err)
		}
		if err = w.Close(); err != nil {
			t.Fatal(err)
		}
		for _, cut := range []int{0, 1} {
			s, err := r.Open(&chunks{sealed.Bytes()[:sealed.Len()-cut]})
			var out []byte
			for err == nil {
				var b []byte
				b, err = s.Next()
				if len(b) == 0 {
					break
				}
				out = append(out, b...)
			}
			if cut == 0 && (err != nil || !bytes.Equal(out, data)) {
				t.Fatalf("size %d: %v", size, err)
			}
			if cut != 0 && err == nil {
				t.Fatal("truncated stream accepted")
			}
		}
	}
}

func TestDeviceSignature(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	pub, _ := x509.MarshalPKIXPublicKey(key.Public())
	s, err := NewSession(pub, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Verify("{}", "stored"); err == nil {
		t.Fatal("missing host accepted")
	}
	digest := sha256.Sum256([]byte("transcript"))
	der, _ := ecdsa.SignASN1(rand.Reader, key, digest[:])
	signature, err := FinishSignature(der)
	raw, _ := b64.DecodeString(signature)
	if err != nil || len(raw) != 64 {
		t.Fatal(err)
	}
}

// Exercise the Android side against a host constructed from the wire contract in host/devices.go.
func TestHandshakeAndUpload(t *testing.T) {
	host, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	pub, _ := host.PublicKey.Bytes()
	pinned := b64.EncodeToString(pub)
	phone, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(phone.Public())
	session, err := NewSession(der, "approval", true)
	if err != nil {
		t.Fatal(err)
	}
	var hello struct {
		Public, Ephemeral, Approver string
		Remember, Reconnect         bool
	}
	if json.Unmarshal([]byte(session.Hello(true)), &hello) != nil || !hello.Reconnect || !hello.Remember || hello.Approver != "approval" {
		t.Fatal("invalid hello")
	}
	ephemeral, _ := ecdh.P256().GenerateKey(rand.Reader)
	encoded := b64.EncodeToString(ephemeral.PublicKey().Bytes())
	id := rand.Text()
	transcript := fmt.Sprintf("minicloud/v1\n%s\n%s\n%s\n%s\n%s\ntrue\napproval", id, pinned, encoded, hello.Public, hello.Ephemeral)
	digest := sha256.Sum256([]byte("host/" + transcript))
	a, b, _ := ecdsa.Sign(rand.Reader, host, digest[:])
	signature := append(a.FillBytes(make([]byte, 32)), b.FillBytes(make([]byte, 32))...)
	reply := map[string]string{"ID": id, "Host": pinned, "Ephemeral": encoded, "Signature": b64.EncodeToString(signature)}
	data, _ := json.Marshal(reply)
	if _, err = session.Verify(string(data), "different host"); err == nil {
		t.Fatal("changed host accepted")
	}
	got, err := session.Verify(string(data), pinned)
	if err != nil || got != transcript {
		t.Fatal("host proof failed", err)
	}
	raw, _ := b64.DecodeString(hello.Ephemeral)
	peer, err := ecdh.P256().NewPublicKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	shared, _ := ephemeral.ECDH(peer)
	salt := sha256.Sum256([]byte(transcript))
	secret, _ := hkdf.Key(sha256.New, shared, salt[:], "minicloud/session/v1", 32)
	macKey, _ := hkdf.Key(sha256.New, secret, nil, "minicloud/request-mac", 32)
	mac := hmac.New(sha256.New, macKey)
	path := "/api/upload?id=abc&offset=0"
	msg := id + "\n1\nnonce\nPOST\n" + path + "\n"
	mac.Write([]byte(msg))
	request := session.Authorize("1", "nonce", "POST", path, "")
	if request.Header() != "Mini "+id+" 1 nonce "+b64.EncodeToString(mac.Sum(nil)) {
		t.Fatal("wrong authorization")
	}
	keys, _ := hkdf.Key(sha256.New, secret, nil, "minicloud/body/"+msg, 64)
	identity, _ := age.NewScryptIdentity(b64.EncodeToString(keys[:32]))
	identity.SetMaxWorkFactor(10)
	body, err := request.Seal([]byte("파일"))
	if err != nil {
		t.Fatal(err)
	}
	reader, err := age.Decrypt(bytes.NewReader(body), identity)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := io.ReadAll(reader)
	if err != nil || string(plain) != "파일" {
		t.Fatal("upload failed", err)
	}
}
