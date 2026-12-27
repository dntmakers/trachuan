package build

import (
	"bytes"
	"context"
	"crypto/sha256"
	"os"
	"os/exec"
	"sync"
)

type bridgeCache struct {
	mu      sync.Mutex
	outputs map[[sha256.Size]byte][]byte
}

var bridgeOutputs = &bridgeCache{outputs: map[[sha256.Size]byte][]byte{}}

func (c *bridgeCache) run(ctx context.Context, request []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	key := sha256.Sum256(request)
	c.mu.Lock()
	out, found := c.outputs[key]
	c.mu.Unlock()
	if found {
		return out, nil
	}
	command := exec.CommandContext(ctx, os.Getenv("FRAMEWORKS_TEST_BRIDGE_BINARY"), "-test.run=^TestFrameworksBridge$")
	command.Env = append(os.Environ(), "FRAMEWORKS_TEST_BRIDGE_MODE=1")
	command.Stdin = bytes.NewReader(request)
	out, err := command.Output()
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.outputs[key] = out
	c.mu.Unlock()
	return out, nil
}
