//go:build e2e

package e2e

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"danny.vn/trachuan/internal/testwait"
)

func TestGuardedTransport_RespectsBothCancellations(t *testing.T) {
	for _, cancelGuard := range []bool{false, true} {
		t.Run(map[bool]string{false: "request", true: "guard"}[cancelGuard], func(t *testing.T) {
			entered := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				close(entered)
				<-r.Context().Done()
			}))
			defer server.Close()
			guard, stopGuard := context.WithCancel(testwait.Context(t, context.Background()))
			defer stopGuard()
			requestCtx, stopRequest := context.WithCancel(context.Background())
			defer stopRequest()
			request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, server.URL, nil)
			if err != nil {
				t.Fatal(err)
			}
			client := &http.Client{Transport: guardedTransport{guard: guard}}
			result := make(chan error, 1)
			go func() {
				response, err := client.Do(request)
				if response != nil {
					_ = response.Body.Close()
				}
				result <- err
			}()
			select {
			case <-entered:
			case <-guard.Done():
				t.Fatal("request did not reach server")
			}
			if cancelGuard {
				stopGuard()
			} else {
				stopRequest()
			}
			select {
			case err := <-result:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("error = %v", err)
				}
			case <-testwait.Context(t, context.Background()).Done():
				t.Fatal("canceled request did not finish")
			}
		})
	}
}
