package notify

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/FadoDB/fadodb/fado"
)

// A message to a phone goes by the Web Push standard (RFC 8030): a
// request to the address the phone gave, at its push service, with the
// message encrypted for that phone alone (RFC 8291, the content coding
// aes128gcm of RFC 8188) and the request signed with the server's own
// key (RFC 8292, VAPID), so that the push service knows the message
// comes from the server the phone allowed. All of it is in Go's
// standard library.

// b64 is how the standards write bytes: the URL alphabet, no padding.
var b64 = base64.RawURLEncoding

// hkdf is the key derivation of RFC 5869 with SHA-256, for one block of
// output, which is all a push needs: at most 32 bytes.
func hkdf(salt, ikm, info []byte, length int) []byte {
	extract := hmac.New(sha256.New, salt)
	extract.Write(ikm)
	prk := extract.Sum(nil)
	expand := hmac.New(sha256.New, prk)
	expand.Write(info)
	expand.Write([]byte{1})
	return expand.Sum(nil)[:length]
}

// maxPlain is the longest message one record of a push holds: a record
// of 4096 bytes, less its header, its tag and its end mark.
const maxPlain = 3900

// encrypt writes a message for a phone, as RFC 8291 says: the phone's
// public key and secret are the two keys of its subscription; sender is
// a key pair made for this one message, and salt 16 random bytes.
func encrypt(plain, phoneKey, phoneSecret []byte, sender *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	if len(plain) > maxPlain {
		return nil, fmt.Errorf("the message is %d bytes, and a push holds %d", len(plain), maxPlain)
	}
	phone, err := ecdh.P256().NewPublicKey(phoneKey)
	if err != nil {
		return nil, errors.New("the public key of the phone does not read")
	}
	shared, err := sender.ECDH(phone)
	if err != nil {
		return nil, errors.New("the public key of the phone does not fit")
	}
	senderKey := sender.PublicKey().Bytes()
	info := append(append([]byte("WebPush: info\x00"), phoneKey...), senderKey...)
	ikm := hkdf(phoneSecret, shared, info, 32)
	key := hkdf(salt, ikm, []byte("Content-Encoding: aes128gcm\x00"), 16)
	nonce := hkdf(salt, ikm, []byte("Content-Encoding: nonce\x00"), 12)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	// The header of the coding: the salt, the size of a record, and the
	// sender's key by its length. Then the one record: the message, the
	// mark of the last record, sealed.
	out := make([]byte, 0, 16+4+1+len(senderKey)+len(plain)+1+gcm.Overhead())
	out = append(out, salt...)
	out = binary.BigEndian.AppendUint32(out, 4096)
	out = append(out, byte(len(senderKey)))
	out = append(out, senderKey...)
	return gcm.Seal(out, nonce, append(append([]byte(nil), plain...), 2), nil), nil
}

// signer signs the requests of a server's pushes with its key.
type signer struct {
	key *ecdsa.PrivateKey
	// public is the key as a phone was given it when it was added, and
	// as every request names it.
	public string
}

// newSigner reads the key of the pushes: a P-256 private key, 32 bytes.
func newSigner(raw []byte) (*signer, error) {
	key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	if err != nil {
		return nil, errors.New("the key of the pushes does not read")
	}
	pub, err := key.PublicKey.Bytes()
	if err != nil {
		return nil, errors.New("the key of the pushes does not read")
	}
	return &signer{key: key, public: b64.EncodeToString(pub)}, nil
}

// authorization is the header that proves a request to a push service
// comes from this server (RFC 8292): a token good for that service
// alone, for twelve hours, naming whom the service may write to about
// the server's pushes.
func (s *signer) authorization(endpoint, contact string, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		return "", errors.New("the address of the phone does not read")
	}
	header, _ := json.Marshal(map[string]string{"typ": "JWT", "alg": "ES256"})
	claims, _ := json.Marshal(map[string]any{"aud": u.Scheme + "://" + u.Host, "exp": now.Add(12 * time.Hour).Unix(), "sub": contact})
	signed := b64.EncodeToString(header) + "." + b64.EncodeToString(claims)
	sum := sha256.Sum256([]byte(signed))
	r, sv, err := ecdsa.Sign(rand.Reader, s.key, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	sv.FillBytes(sig[32:])
	return "vapid t=" + signed + "." + b64.EncodeToString(sig) + ", k=" + s.public, nil
}

// The outcomes of a message to one phone.
var (
	// errGone: the push service says the phone takes no more messages.
	errGone = errors.New("the phone is gone")
	// errLater: the push service did not answer, or asks to wait.
	errLater = errors.New("the push service did not take the message")
)

// push sends one message to one phone. It answers nil when the push
// service took it, errGone when the phone is gone, errLater when asking
// again may help, and any other error for a refusal.
func (n *Notifier) push(ctx context.Context, s *signer, phone *fado.PhoneToReach, payload []byte) error {
	key, err1 := b64.DecodeString(phone.P256dh)
	secret, err2 := b64.DecodeString(phone.Auth)
	if err1 != nil || err2 != nil {
		return errors.New("the keys of the phone do not read")
	}
	sender, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	body, err := encrypt(payload, key, secret, sender, salt)
	if err != nil {
		return err
	}
	auth, err := s.authorization(phone.Endpoint, n.opts.Contact, n.now())
	if err != nil {
		return err
	}
	reply, err := n.opts.Push.Send(ctx, &fado.OutboundRequest{Method: "POST", URL: phone.Endpoint, Body: body, Headers: []fado.Header{
		{Name: "Authorization", Value: auth},
		{Name: "Content-Encoding", Value: "aes128gcm"},
		{Name: "Content-Type", Value: "application/octet-stream"},
		// A push service keeps the message for a phone that is off for a
		// day, and wakes a phone that sleeps.
		{Name: "TTL", Value: strconv.Itoa(24 * 60 * 60)},
		{Name: "Urgency", Value: "high"},
	}})
	if err != nil {
		var refused *fado.Error
		if errors.As(err, &refused) {
			return fmt.Errorf("the push service %s may not be called", phone.Service)
		}
		return errLater
	}
	switch {
	case reply.Status >= 200 && reply.Status < 300:
		return nil
	case reply.Status == 404 || reply.Status == 410:
		return errGone
	case reply.Status == 408 || reply.Status == 429 || reply.Status >= 500:
		return errLater
	}
	return fmt.Errorf("the push service %s refused the message with %d", phone.Service, reply.Status)
}
