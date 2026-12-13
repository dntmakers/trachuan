//go:build integration

package admission

import "time"

func EnableSyntheticClock(s *Session) {
	s.gate.hasMonotonic = func(time.Time) bool { return true }
}
