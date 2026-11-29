package output

import (
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

const childEnv = "TRACHUAN_FRAMEWORKS_INTERNAL_CHILD_3A649C2F"

func ChildEnvName() string { return childEnv }

func OpenChild(out, errout io.Writer) (*Gate, func()) {
	token := os.Getenv(childEnv)
	data, err := hex.DecodeString(token)
	if err != nil || len(token) != 32 || len(data) != 16 || token != strings.ToLower(token) {
		return nil, nil
	}
	var st unix.Stat_t
	if statErr := unix.Fstat(3, &st); statErr != nil || st.Mode&unix.S_IFMT != unix.S_IFSOCK {
		return nil, nil
	}
	for _, stream := range []io.Writer{out, errout} {
		file, ok := stream.(*os.File)
		if !ok {
			return nil, nil
		}
		if statErr := unix.Fstat(int(file.Fd()), &st); statErr != nil || st.Mode&unix.S_IFMT != unix.S_IFIFO {
			return nil, nil
		}
	}
	challenge := make([]byte, len(data))
	n, _, err := unix.Recvfrom(3, challenge, unix.MSG_DONTWAIT)
	if err != nil || n != len(data) || subtle.ConstantTimeCompare(challenge, data) != 1 {
		return nil, nil
	}
	pipe := os.NewFile(3, "frameworks classification")
	if pipe == nil {
		return nil, nil
	}
	_ = os.Unsetenv(childEnv)
	gate := New(out, errout, false)
	gate.forward = true
	done := make(chan struct{})
	gate.parentDone = done
	go func() {
		_, _ = io.Copy(io.Discard, pipe)
		close(done)
	}()
	gate.report = func(private bool) {
		classification := "public"
		if private {
			classification = "private"
		}
		_, _ = fmt.Fprintln(pipe, classification)
	}
	return gate, func() { _ = pipe.Close() }
}
