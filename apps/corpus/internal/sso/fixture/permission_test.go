package fixture

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLoadPermission_PrivateFile(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(dir, "private")
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "permission.json")
	body := `{"source":"https://sso.agc.gov.sg/Terms-of-Use","reviewed":"2026-12-13","terms_sha256":"` + strings.Repeat("a", 64) + `","uses":["fixtures"]}`
	if err = os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	_, err = LoadPermission(path)
	if runtime.GOOS != "darwin" {
		if err == nil {
			t.Fatal("accepted unsupported ACL inspection")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = LoadPermission(path); err == nil {
		t.Fatal("accepted public permission file")
	}
}
