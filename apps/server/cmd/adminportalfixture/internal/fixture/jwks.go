package fixture

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"

	"danny.vn/trachuan/apps/server/internal/adminjwks"
	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

type keys struct {
	mu        sync.RWMutex
	key       *rsa.PrivateKey
	available bool
	mode      string
	now       func() time.Time
}

func newKeys() (*keys, error) {
	k := &keys{available: true, mode: "valid", now: time.Now}
	if err := k.rotate(); err != nil {
		return nil, err
	}
	return k, nil
}
func (k *keys) rotate() error {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return err
	}
	k.mu.Lock()
	k.key = key
	k.mu.Unlock()
	return nil
}
func (k *keys) Key(kid string) (*rsa.PublicKey, error) {
	k.mu.RLock()
	defer k.mu.RUnlock()
	if !k.available {
		return nil, adminjwks.ErrUnavailable
	}
	if kid != "fixture" {
		return nil, adminjwks.ErrUnknownKey
	}
	return &k.key.PublicKey, nil
}
func (k *keys) writeJWKS(w io.Writer) error {
	k.mu.RLock()
	defer k.mu.RUnlock()
	if !k.available {
		return adminjwks.ErrUnavailable
	}
	return json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &k.key.PublicKey, KeyID: "fixture", Algorithm: "RS256", Use: "sig"}}})
}
func (k *keys) Usable() bool { k.mu.RLock(); defer k.mu.RUnlock(); return k.available }
func (k *keys) assertion() (string, error) {
	k.mu.RLock()
	defer k.mu.RUnlock()
	if k.mode == "missing" {
		return "", nil
	}
	if k.mode == "invalid" {
		return "invalid", nil
	}
	kid := "fixture"
	if k.mode == "unknown_kid" {
		kid = "unknown"
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: k.key}, (&jose.SignerOptions{}).WithHeader("kid", kid))
	if err != nil {
		return "", err
	}
	now := k.now()
	issued, expires := now.Add(-time.Minute), now.Add(10*time.Minute)
	if k.mode == "expired" {
		issued, expires = now.Add(-10*time.Minute), now.Add(-5*time.Minute)
	}
	return jwt.Signed(signer).Claims(map[string]any{"iss": "https://fixture.cloudflareaccess.com", "aud": []string{"fixture"}, "sub": "fixture", "email": "owner@example.com", "type": "app", "iat": issued.Unix(), "exp": expires.Unix()}).Serialize()
}
func (k *keys) setMode(mode string) error {
	switch mode {
	case "valid", "missing", "invalid", "unknown_kid", "expired":
	default:
		return errors.New("invalid assertion mode")
	}
	k.mu.Lock()
	k.mode = mode
	k.mu.Unlock()
	return nil
}
func (k *keys) setAvailability(v bool) { k.mu.Lock(); k.available = v; k.mu.Unlock() }
