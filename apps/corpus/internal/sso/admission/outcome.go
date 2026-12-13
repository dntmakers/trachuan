package admission

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func retryDeadline(value string, now time.Time) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	if value != strings.TrimSpace(value) {
		return time.Time{}, errors.New("invalid retry-after")
	}
	if n, err := strconv.ParseUint(value, 10, 31); err == nil {
		return now.Add(time.Duration(n) * time.Second), nil
	}
	t, err := http.ParseTime(value)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid retry-after: %w", err)
	}
	return t, nil
}

func (s *Session) record(out Outcome) error {
	denied := out.Status == 401 || out.Status == 403 || out.Status == 429 || out.Challenge
	deadline, err := retryDeadline(out.RetryAfter, time.Now())
	if denied || err != nil || out.RetryAfter != "" {
		s.current.Load().stop(ErrPaused)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if denied || err != nil || out.RetryAfter != "" {
		s.state.Paused = true
	}
	changed := denied || err != nil || out.RetryAfter != ""
	if deadline.After(s.state.RetryAfter) {
		s.state.RetryAfter = deadline.UTC()
		changed = true
	}
	if changed {
		if persistErr := s.persistLocked(); persistErr != nil {
			return persistErr
		}
	}
	if err != nil {
		return err
	}
	return nil
}
