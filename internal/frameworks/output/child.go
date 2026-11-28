package output

import (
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
	if err := unix.Fstat(3, &st); err != nil || st.Mode&unix.S_IFMT != unix.S_IFIFO {
		return nil, nil
	}
	pipe := os.NewFile(3, "frameworks classification")
	if pipe == nil {
		return nil, nil
	}
	_ = os.Unsetenv(childEnv)
	gate := New(out, errout, false)
	gate.forward = true
	gate.report = func(private bool) {
		classification := "public"
		if private {
			classification = "private"
		}
		_, _ = fmt.Fprintln(pipe, classification)
	}
	return gate, func() { _ = pipe.Close() }
}
