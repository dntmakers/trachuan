package admission

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func retryDeadline(value string, received time.Time) (time.Time, error) {
	if received.IsZero() || value == "" || value != strings.TrimSpace(value) {
		return time.Time{}, errors.New("invalid retry-after")
	}
	digits := true
	for _, c := range value {
		if c < '0' || c > '9' {
			digits = false
			break
		}
	}
	if digits {
		n, err := strconv.ParseUint(value, 10, 64)
		if err != nil || n > uint64(math.MaxInt64/int64(time.Second)) {
			return time.Time{}, errors.New("invalid retry-after")
		}
		deadline := received.Add(time.Duration(n) * time.Second)
		if deadline.Year() < 1 || deadline.Year() > 9999 {
			return time.Time{}, errors.New("invalid retry-after")
		}
		return deadline, nil
	}
	t, err := http.ParseTime(value)
	if err != nil {
		return time.Time{}, errors.New("invalid retry-after")
	}
	return t, nil
}

func EvaluateRetryAfter(fields []RetryAfter) (time.Time, bool, error) {
	var latest time.Time
	var valid bool
	var invalid error
	for _, field := range fields {
		deadline, err := retryDeadline(field.Value, field.ReceivedAt)
		if err != nil {
			invalid = errors.Join(invalid, err)
			continue
		}
		if !valid || deadline.After(latest) {
			latest = deadline
		}
		valid = true
	}
	return latest, valid, invalid
}

func (s *Session) record(out Outcome) error {
	denied := out.Status == 401 || out.Status == 403 || out.Status == 429 || out.Challenge
	latest, _, invalid := EvaluateRetryAfter(out.RetryAfter)
	changed := denied || len(out.RetryAfter) > 0
	if changed {
		s.current.Load().stop(ErrPaused)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if changed {
		s.state.Paused = true
	}
	if invalid != nil {
		s.state.RetryAfterReview = true
	}
	if latest.After(s.state.RetryAfter) {
		s.state.RetryAfter = latest.UTC()
		changed = true
	}
	if changed {
		if err := s.persistLocked(); err != nil {
			return errors.Join(invalid, err)
		}
	}
	return invalid
}
