package ocr

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/releaseverify"
)

func TestAgentBundlePath_RejectsACLBeforeMissingChild(t *testing.T) {
	requireOCRFS(t)
	_, work, _, _ := testBundleStore(t)
	key, run := strings.Repeat("a", 64), strings.Repeat("b", 32)
	root := filepath.Join(work, "ocr")
	parent := filepath.Join(root, "agent-bundles", "vision_check", key)
	if err := os.MkdirAll(parent, 0700); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/bin/chmod", "+a", "everyone allow read", parent).CombinedOutput(); err != nil {
		t.Fatalf("ACL: %v %s", err, out)
	}
	_, err := checkedAgentPath(root, []string{"agent-bundles", "vision_check", key, run})
	if !errors.Is(err, releaseverify.ErrUnsafePath) {
		t.Fatalf("accepted ACL before missing child: %v", err)
	}
	source, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = source.Close() }()
	output, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = output.Close() }()
	_, err = sealResolvedCheck(source, output, root, filepath.Join(parent, run), strings.Repeat("c", 64), nil)
	if !errors.Is(err, releaseverify.ErrUnsafePath) {
		t.Fatalf("seal accepted ACL before missing child: %v", err)
	}
}
