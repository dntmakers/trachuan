package releasefetch

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"time"
)

func runGet(ctx context.Context, c transport, args []string, out io.Writer, size int64, digest string) ([]byte, error) {
	if err := c.version(ctx); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	read, write, err := os.Pipe()
	if err != nil {
		return nil, errors.New("cannot create object pipe")
	}
	defer func() { _ = read.Close() }()
	cmd := exec.CommandContext(ctx, c.path, args...)
	cmd.Env = c.env
	cmd.ExtraFiles = []*os.File{write}
	var metadata bytes.Buffer
	cmd.Stdout = &boundedWriter{out: &metadata, remaining: 1024 * 1024}
	if err = cmd.Start(); err != nil {
		_ = write.Close()
		return nil, errors.New("cannot start object download")
	}
	_ = write.Close()
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = read.Close()
		case <-done:
		}
	}()
	copyErr := copyDump(out, read, size, digest)
	close(done)
	if copyErr != nil {
		cancel()
		_ = read.Close()
	}
	waitErr := cmd.Wait()
	if copyErr != nil {
		return nil, copyErr
	}
	if waitErr != nil {
		return nil, errors.New("object download failed")
	}
	return metadata.Bytes(), nil
}
