//go:build integration

// Package testtemporal shares a Temporal development server in a test binary.
package testtemporal

import (
	"context"
	"os"
	"sync"
	"testing"

	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/testsuite"
)

var once sync.Once
var server *testsuite.DevServer
var startErr error

// Server starts the package's shared server on first use.
func Server(t *testing.T) *testsuite.DevServer {
	t.Helper()
	once.Do(func() {
		cacheDir := os.Getenv("TEMPORAL_CLI_CACHE")
		if cacheDir != "" {
			if startErr = os.MkdirAll(cacheDir, 0755); startErr != nil {
				return
			}
		}
		// Temporal delays each continued run to 1 s after the previous run started (history.workflowIdReuseMinimalInterval, server v1.32.2 common/dynamicconfig/constants.go).
		server, startErr = testsuite.StartDevServer(context.Background(), testsuite.DevServerOptions{CachedDownload: testsuite.CachedDownload{DestDir: cacheDir}, ClientOptions: &client.Options{Namespace: "corpus"}, ExtraArgs: []string{"--dynamic-config-value", `history.workflowIdReuseMinimalInterval="0s"`}})
	})
	if startErr != nil {
		t.Fatalf("start Temporal server: %v", startErr)
	}
	return server
}

// Stop stops the shared server after all tests have completed.
func Stop() error {
	if server == nil {
		return nil
	}
	return server.Stop()
}
