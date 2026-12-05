package adminjwks

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"sync"
	"time"

	jose "github.com/go-jose/go-jose/v4"
)

const (
	refreshInterval = 5 * time.Minute
	refreshFloor    = 30 * time.Second
	maxAge          = 15 * time.Minute
	maxBody         = 64 << 10
)

var (
	ErrUnavailable = errors.New("access keys unavailable")
	ErrUnknownKey  = errors.New("access key unknown")
	teamHost       = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.cloudflareaccess\.com$`)
)

type Cache struct {
	mu        sync.Mutex
	url       string
	client    *http.Client
	now       func() time.Time
	keys      map[string]*rsa.PublicKey
	success   time.Time
	attempted time.Time
	fetching  bool
	lastErr   error
	ctx       context.Context
}

func New(ctx context.Context, origin string) (*Cache, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host != u.Hostname() || !teamHost.MatchString(u.Host) || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" {
		return nil, errors.New("invalid access team origin")
	}
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	c := newCacheForTest(origin+"/cdn-cgi/access/certs", client, time.Now)
	c.ctx = ctx
	go c.run()
	return c, nil
}

func newCacheForTest(endpoint string, client *http.Client, now func() time.Time) *Cache {
	return &Cache{url: endpoint, client: client, now: now, ctx: context.Background()}
}

func (c *Cache) run() {
	c.refreshBackground()
	ticker := time.NewTicker(refreshInterval)
	defer ticker.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-ticker.C:
			c.refreshBackground()
		}
	}
}

func (c *Cache) refreshBackground() {
	if err := c.refresh(c.ctx); err != nil {
		return
	}
}

func (c *Cache) fetchBackground() {
	if err := c.fetch(c.ctx); err != nil {
		return
	}
}

func (c *Cache) LastError() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lastErr
}

func (c *Cache) Usable() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.keys) > 0 && c.now().Sub(c.success) < maxAge
}

func (c *Cache) Key(kid string) (*rsa.PublicKey, error) {
	c.mu.Lock()
	if len(c.keys) == 0 || c.now().Sub(c.success) >= maxAge {
		c.mu.Unlock()
		c.scheduleRefresh()
		return nil, ErrUnavailable
	}
	key := c.keys[kid]
	if key != nil {
		clone := &rsa.PublicKey{N: new(big.Int).Set(key.N), E: key.E}
		c.mu.Unlock()
		return clone, nil
	}
	c.mu.Unlock()
	c.scheduleRefresh()
	return nil, ErrUnknownKey
}

func (c *Cache) scheduleRefresh() {
	c.mu.Lock()
	if c.fetching || (!c.attempted.IsZero() && c.now().Sub(c.attempted) < refreshFloor) || c.ctx.Err() != nil {
		c.mu.Unlock()
		return
	}
	c.fetching = true
	c.attempted = c.now()
	c.mu.Unlock()
	go c.fetchBackground()
}

func (c *Cache) refreshUnknown(ctx context.Context) error { return c.refresh(ctx) }

func (c *Cache) refresh(ctx context.Context) error {
	c.mu.Lock()
	if c.fetching || (!c.attempted.IsZero() && c.now().Sub(c.attempted) < refreshFloor) {
		c.mu.Unlock()
		return nil
	}
	c.fetching = true
	c.attempted = c.now()
	c.mu.Unlock()
	return c.fetch(ctx)
}

func (c *Cache) download(ctx context.Context) (data []byte, result error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return nil, fmt.Errorf("create key request: %w", err)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch keys: %w", err)
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			result = errors.Join(result, fmt.Errorf("close key response: %w", closeErr))
		}
	}()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch keys: HTTP %d", resp.StatusCode)
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, fmt.Errorf("read keys: %w", err)
	}
	if len(data) > maxBody {
		return nil, errors.New("key response too large")
	}
	return data, nil
}

func (c *Cache) fetch(ctx context.Context) (result error) {
	defer func() {
		c.mu.Lock()
		c.lastErr = result
		c.fetching = false
		c.mu.Unlock()
	}()
	data, err := c.download(ctx)
	if err != nil {
		return err
	}
	var set jose.JSONWebKeySet
	if err = json.Unmarshal(data, &set); err != nil {
		return fmt.Errorf("decode keys: %w", err)
	}
	keys := make(map[string]*rsa.PublicKey, len(set.Keys))
	seen := make(map[string]bool, len(set.Keys))
	for _, jwk := range set.Keys {
		if jwk.KeyID == "" || seen[jwk.KeyID] {
			return errors.New("missing or duplicate key ID")
		}
		seen[jwk.KeyID] = true
		key, ok := jwk.Key.(*rsa.PublicKey)
		if !ok || !jwk.Valid() || key.N.Sign() <= 0 || key.N.BitLen() < 2048 || key.E <= 1 || key.E%2 == 0 || (jwk.Algorithm != "" && jwk.Algorithm != "RS256") || (jwk.Use != "" && jwk.Use != "sig") {
			return errors.New("invalid signing key")
		}
		keys[jwk.KeyID] = key
	}
	if len(keys) == 0 {
		return errors.New("empty key set")
	}
	c.mu.Lock()
	c.keys = keys
	c.success = c.now()
	c.mu.Unlock()
	return nil
}
