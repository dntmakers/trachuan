package releaseverify

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestEmbeddedTrust_MatchesSources(t *testing.T) {
	for _, tc := range []struct {
		path string
		data []byte
	}{
		{"../../deploy/host/deploy-policy.json", embeddedPolicy},
		{"../../deploy/sigstore/cosign-checksums.json", embeddedChecksums},
	} {
		b, err := os.ReadFile(tc.path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(b, tc.data) {
			t.Errorf("embedded copy differs from %s", tc.path)
		}
	}
}

func TestExecutable_RejectsUnpinned(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("executable ACL inspection requires macOS")
	}
	path := filepath.Join(t.TempDir(), "cosign")
	if err := os.WriteFile(path, []byte("not cosign"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := stagePinned(path, filepath.Join(t.TempDir(), "copy"), "bad"); err == nil {
		t.Fatal("accepted unpinned executable")
	}
}
