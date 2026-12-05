package adminform

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"sync"
	"time"
)

type tokenError string

func (e tokenError) Error() string { return string(e) }

const ErrInvalidToken tokenError = "invalid form token"

type Stage string

const (
	StageForm    Stage = "form"
	StageConfirm Stage = "confirm"
)

type Binding struct {
	Issuer   string
	Audience string
	Subject  string
	Email    string
	Route    string
	TargetID int64
	Stage    Stage
}

type entry struct {
	token   [sha256.Size]byte
	binding [sha256.Size]byte
	expires time.Time
}

type Tokens struct {
	mu      sync.Mutex
	clock   func() time.Time
	random  io.Reader
	entries []entry
}

func New(clock func() time.Time, random io.Reader) *Tokens {
	return &Tokens{clock: clock, random: random}
}

func bindingHash(b Binding) [sha256.Size]byte {
	var data []byte
	for _, field := range []string{b.Issuer, b.Audience, b.Subject, b.Email, b.Route, string(b.Stage)} {
		data = binary.BigEndian.AppendUint64(data, uint64(len(field)))
		data = append(data, field...)
	}
	data = binary.BigEndian.AppendUint64(data, uint64(b.TargetID))
	return sha256.Sum256(data)
}

func (s *Tokens) Issue(b Binding) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b.Stage != StageForm && b.Stage != StageConfirm {
		return "", ErrInvalidToken
	}
	now := s.clock()
	expires := now.Add(5 * time.Minute)
	var raw [32]byte
	if _, err := io.ReadFull(s.random, raw[:]); err != nil {
		return "", fmt.Errorf("generate form token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	digest := sha256.Sum256([]byte(token))
	for _, e := range s.entries {
		if subtle.ConstantTimeCompare(digest[:], e.token[:]) == 1 {
			return "", fmt.Errorf("generate form token: duplicate random value")
		}
	}
	if len(s.entries) == 512 {
		live := s.entries[:0]
		for _, e := range s.entries {
			if now.Before(e.expires) {
				live = append(live, e)
			}
		}
		s.entries = live
		if len(s.entries) == 512 {
			s.entries = s.entries[1:]
		}
	}
	s.entries = append(s.entries, entry{token: digest, binding: bindingHash(b), expires: expires})
	return token, nil
}

func (s *Tokens) Consume(token string, b Binding) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock()
	digest := sha256.Sum256([]byte(token))
	binding := bindingHash(b)
	match := -1
	for i, e := range s.entries {
		equal := subtle.ConstantTimeCompare(digest[:], e.token[:]) & subtle.ConstantTimeCompare(binding[:], e.binding[:])
		if equal == 1 && now.Before(e.expires) {
			match = i
		}
	}
	if match < 0 {
		return ErrInvalidToken
	}
	copy(s.entries[match:], s.entries[match+1:])
	s.entries = s.entries[:len(s.entries)-1]
	return nil
}
