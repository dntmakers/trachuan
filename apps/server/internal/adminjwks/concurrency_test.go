package adminjwks

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestNew_RejectsNonCanonicalOrigins(t *testing.T) {
	for _, origin := range []string{"http://team.cloudflareaccess.com", "https://team.cloudflareaccess.com/", "https://team.cloudflareaccess.com:443", "https://x@team.cloudflareaccess.com", "https://team.cloudflareaccess.com?", "https://team.cloudflareaccess.com#fragment", "https://evil.cloudflareaccess.com.example.com", "https://TEAM.cloudflareaccess.com"} {
		t.Run(origin, func(t *testing.T) {
			if _, err := New(context.Background(), origin); err == nil {
				t.Fatal("accepted invalid origin")
			}
		})
	}
}

func TestCache_ConcurrentMissesCoalesce(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	finished := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.WriteHeader(http.StatusServiceUnavailable)
		close(finished)
	}))
	defer server.Close()
	c := newCacheForTest(server.URL, server.Client(), time.Now)
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			if _, err := c.Key("unknown"); err != ErrUnavailable {
				t.Errorf("unexpected key error: %v", err)
			}
		})
	}
	wg.Wait()
	<-started
	close(release)
	<-finished
}
