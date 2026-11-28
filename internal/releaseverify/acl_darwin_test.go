package releaseverify

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestManaged_AncestorACLAndMode(t *testing.T) {
	for _, tc := range []struct {
		name   string
		acl    string
		mode   os.FileMode
		accept bool
	}{
		{"allow-acl", "everyone allow read", 0700, false},
		{"deny-only-acl", "everyone deny delete", 0700, true},
		{"group-writable", "", 0770, false},
		{"non-root-sticky", "", os.ModeSticky | 0700, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "non-root-sticky" && os.Getuid() == 0 {
				t.Skip("requires a non-root owner")
			}
			home, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err = os.Chmod(home, tc.mode); err != nil {
				t.Fatal(err)
			}
			if tc.acl != "" {
				if output, chmodErr := exec.Command("/bin/chmod", "+a", tc.acl, home).CombinedOutput(); chmodErr != nil {
					t.Fatalf("chmod ACL: %v: %s", chmodErr, output)
				}
				t.Cleanup(func() { _ = exec.Command("/bin/chmod", "-N", home).Run() })
			}
			m, err := openManaged(home, true)
			if err == nil {
				m.Close()
			}
			if (err == nil) != tc.accept {
				t.Fatalf("accepted=%t, error=%v", err == nil, err)
			}
		})
	}
}

func TestStickyAncestor_RequiresCurrentOwner(t *testing.T) {
	if err := checkStickyChild(true, 501, 501); err != nil {
		t.Fatal(err)
	}
	if err := checkStickyChild(true, 0, 501); err == nil {
		t.Fatal("accepted root-owned child beneath writable sticky ancestor")
	}
	if err := checkStickyChild(true, 502, 501); err == nil {
		t.Fatal("accepted foreign-owned child beneath writable sticky ancestor")
	}
	if err := checkStickyChild(false, 0, 501); err != nil {
		t.Fatal(err)
	}
}

func TestAncestorMode_StickyOwnership(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		owner, mode, current uint32
		wantSticky, accept   bool
	}{
		{"root-sticky", 0, 01777, 501, true, true},
		{"root-writable", 0, 0777, 501, false, false},
		{"user-sticky", 501, 01700, 501, false, false},
		{"group-writable", 501, 0770, 501, false, false},
		{"foreign-owner", 502, 0700, 501, false, false},
		{"user-private", 501, 0700, 501, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sticky, err := ancestorMode(tc.owner, tc.mode, tc.current)
			if (err == nil) != tc.accept || (err == nil && sticky != tc.wantSticky) {
				t.Fatalf("sticky=%t, error=%v", sticky, err)
			}
		})
	}
}

func TestManaged_RejectsACL(t *testing.T) {
	for _, target := range []string{"directory", "cache", "root"} {
		t.Run(target, func(t *testing.T) {
			home, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			m, err := openManaged(home, true)
			if err != nil {
				t.Fatal(err)
			}
			m.Close()
			base := filepath.Join(home, "Library", "Application Support", "trachuan", "release-verifier")
			path := base
			if target == "cache" {
				path = filepath.Join(base, "tuf")
			}
			if target == "root" {
				path = filepath.Join(base, "trusted_root.json")
				if err := os.WriteFile(path, []byte("root"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if output, err := exec.Command("/bin/chmod", "+a", "everyone allow read", path).CombinedOutput(); err != nil {
				t.Fatalf("chmod: %v: %s", err, output)
			}
			if _, err := openManaged(home, false); err == nil {
				t.Fatal("accepted ACL")
			}
		})
	}
}
