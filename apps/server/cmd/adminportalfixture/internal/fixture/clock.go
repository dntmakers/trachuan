package fixture

import (
	"errors"
	"sync"
	"time"
)

type fixtureClock struct {
	mu     sync.RWMutex
	offset time.Duration
	wall   func() time.Time
}

func newFixtureClock() *fixtureClock { return &fixtureClock{wall: time.Now} }

func (c *fixtureClock) now() time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.wall().Add(c.offset)
}

func (c *fixtureClock) advance(seconds int64) error {
	if seconds <= 0 || seconds > 3600 {
		return errors.New("invalid clock advance")
	}
	delta := time.Duration(seconds) * time.Second
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.offset > time.Duration(1<<63-1)-delta {
		return errors.New("clock advance overflow")
	}
	c.offset += delta
	return nil
}

func (c *fixtureClock) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.offset = 0
}
