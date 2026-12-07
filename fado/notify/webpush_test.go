package notify

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"
)

// The example of RFC 8291, Appendix A: a message encrypted with its
// keys and its salt is, byte for byte, the body the standard prints. A
// phone reads nothing that differs from it by one bit.
func TestEncryptsAsTheStandardPrints(t *testing.T) {
	raw := func(text string) []byte {
		t.Helper()
		b, err := b64.DecodeString(text)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	sender, err := ecdh.P256().NewPrivateKey(raw("yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	if got := b64.EncodeToString(sender.PublicKey().Bytes()); got != "BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8" {
		t.Fatalf("the sender's public key is %s", got)
	}
	body, err := encrypt([]byte("When I grow up, I want to be a watermelon"),
		raw("BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"),
		raw("BTBZMqHH6r4Tts7J_aSIgg"), sender, raw("DGv6ra1nlYgDCS1FRnbzlw"))
	if err != nil {
		t.Fatal(err)
	}
	const want = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if got := b64.EncodeToString(body); got != want {
		t.Errorf("the body is\n%s\nand the standard prints\n%s", got, want)
	}
	// And the phone of the example reads it.
	phone, err := ecdh.P256().NewPrivateKey(raw("q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94"))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := decrypt(body, phone, raw("BTBZMqHH6r4Tts7J_aSIgg"))
	if err != nil || string(plain) != "When I grow up, I want to be a watermelon" {
		t.Errorf("the phone reads %q, %v", plain, err)
	}
	if _, err := encrypt(make([]byte, maxPlain+1), phone.PublicKey().Bytes(), raw("BTBZMqHH6r4Tts7J_aSIgg"), sender, raw("DGv6ra1nlYgDCS1FRnbzlw")); err == nil {
		t.Error("a message longer than a push holds was encrypted")
	}
}

// decrypt reads a push as the phone it was written for does (RFC 8291).
func decrypt(body []byte, phone *ecdh.PrivateKey, secret []byte) ([]byte, error) {
	if len(body) < 21 {
		return nil, errors.New("too short")
	}
	salt, size, n := body[:16], binary.BigEndian.Uint32(body[16:20]), int(body[20])
	if size != 4096 || len(body) < 21+n {
		return nil, errors.New("the header does not read")
	}
	senderKey := body[21 : 21+n]
	sender, err := ecdh.P256().NewPublicKey(senderKey)
	if err != nil {
		return nil, err
	}
	shared, err := phone.ECDH(sender)
	if err != nil {
		return nil, err
	}
	info := append(append([]byte("WebPush: info\x00"), phone.PublicKey().Bytes()...), senderKey...)
	ikm := hkdf(secret, shared, info, 32)
	block, err := aes.NewCipher(hkdf(salt, ikm, []byte("Content-Encoding: aes128gcm\x00"), 16))
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, hkdf(salt, ikm, []byte("Content-Encoding: nonce\x00"), 12), body[21+n:], nil)
	if err != nil {
		return nil, err
	}
	if len(plain) == 0 || plain[len(plain)-1] != 2 {
		return nil, errors.New("the record does not end as the last one does")
	}
	return plain[:len(plain)-1], nil
}

// vouched checks the Authorization of a request to a push service as
// the service does (RFC 8292): the token is signed with the key it
// names, is for this service, has not ended, and says whom to write to.
// It answers the key.
func vouched(header, service string, now time.Time) (string, error) {
	rest, ok := strings.CutPrefix(header, "vapid t=")
	token, key, found := strings.Cut(rest, ", k=")
	if !ok || !found {
		return "", errors.New("it is no vapid header: " + header)
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", errors.New("the token has not three parts")
	}
	point, err := b64.DecodeString(key)
	if err != nil {
		return "", err
	}
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), point)
	if err != nil {
		return "", err
	}
	sig, err := b64.DecodeString(parts[2])
	if err != nil || len(sig) != 64 {
		return "", errors.New("the signature is not 64 bytes")
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(pub, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		return "", errors.New("the signature is not of the key the header names")
	}
	var head struct{ Typ, Alg string }
	var claims struct {
		Aud, Sub string
		Exp      int64
	}
	h, _ := b64.DecodeString(parts[0])
	c, _ := b64.DecodeString(parts[1])
	if json.Unmarshal(h, &head) != nil || json.Unmarshal(c, &claims) != nil {
		return "", errors.New("the token does not read")
	}
	switch {
	case head.Typ != "JWT" || head.Alg != "ES256":
		return "", errors.New("the token is not an ES256 JWT")
	case claims.Aud != service:
		return "", errors.New("the token is for " + claims.Aud + ", not for " + service)
	case claims.Exp <= now.Unix() || claims.Exp > now.Add(24*time.Hour).Unix():
		return "", errors.New("the token ends at a moment a push service refuses")
	case !strings.HasPrefix(claims.Sub, "https://") && !strings.HasPrefix(claims.Sub, "mailto:"):
		return "", errors.New("the token names nobody to write to: " + claims.Sub)
	}
	return key, nil
}
