package adminportal

import (
	"crypto/sha256"
	"io"
	"sync"
	"time"

	"danny.vn/trachuan/apps/server/internal/adminform"
)

type formPayload struct {
	email, scope, after string
}

type stateEntry struct {
	digest  [sha256.Size]byte
	payload formPayload
	expires time.Time
}

type formState struct {
	mu      sync.Mutex
	clock   func() time.Time
	tokens  *adminform.Tokens
	entries []stateEntry
}

func newFormState(clock func() time.Time, random io.Reader) *formState {
	return &formState{clock: clock, tokens: adminform.New(clock, random)}
}

func (s *formState) issue(binding adminform.Binding, payload formPayload) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	token, err := s.tokens.Issue(binding)
	if err != nil {
		return "", err
	}
	now := s.clock()
	if len(s.entries) == 512 {
		live := s.entries[:0]
		for _, entry := range s.entries {
			if now.Before(entry.expires) {
				live = append(live, entry)
			}
		}
		s.entries = live
		if len(s.entries) == 512 {
			s.entries = s.entries[1:]
		}
	}
	s.entries = append(s.entries, stateEntry{digest: sha256.Sum256([]byte(token)), payload: payload, expires: now.Add(5 * time.Minute)})
	return token, nil
}

func (s *formState) consume(token string, binding adminform.Binding) (formPayload, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.tokens.Consume(token, binding); err != nil {
		return formPayload{}, err
	}
	digest := sha256.Sum256([]byte(token))
	for i, entry := range s.entries {
		if entry.digest == digest && s.clock().Before(entry.expires) {
			s.entries = append(s.entries[:i], s.entries[i+1:]...)
			return entry.payload, nil
		}
	}
	return formPayload{}, adminform.ErrInvalidToken
}
