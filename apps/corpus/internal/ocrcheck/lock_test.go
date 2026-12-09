package ocrcheck

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkshopLockKey_IsDistinct(t *testing.T) {
	sum := sha256.Sum256([]byte("trachuan/ocr-check/workshop"))
	if got := int64(binary.BigEndian.Uint64(sum[:8])); got != workshopLockKey {
		t.Fatalf("workshop key %d, derived %d", workshopLockKey, got)
	}
	for _, other := range []int64{-8039503068947233327, 861785302} {
		if workshopLockKey == other {
			t.Fatalf("workshop key collides with %d", other)
		}
	}
}

func TestLockStore_ExcludesASecondHolderOfTheRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "ocr")
	if _, err := LockStore(root, false); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read-only guard created an uninitialized root: %v", err)
	}
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("root created: %v", err)
	}
	unlock, err := LockStore(root, true)
	if err != nil {
		t.Fatal(err)
	}
	for path, mode := range map[string]os.FileMode{root: 0700, filepath.Join(root, "check.lock"): 0600} {
		if info, statErr := os.Stat(path); statErr != nil || info.Mode().Perm() != mode {
			t.Fatalf("%s mode %v error %v", path, info.Mode(), statErr)
		}
	}
	if _, err = LockStore(root, false); err == nil || !strings.Contains(err.Error(), "another OCR check command holds this store") {
		t.Fatalf("a second command shared the OCR store: %v", err)
	}
	unlock()
	unlockRead, err := LockStore(root, false)
	if err != nil {
		t.Fatalf("read-only guard on an initialized root: %v", err)
	}
	unlockRead()
}
