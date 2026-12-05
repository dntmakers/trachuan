package taxonomy

import (
	"crypto/sha256"
	"fmt"
	"testing"
)

func TestTreeVersion_LengthPrefixed(t *testing.T) {
	mapping := []byte("ab")
	custom := []byte("c")
	want := sha256.Sum256([]byte("\x00\x00\x00\x00\x00\x00\x00\x02ab\x00\x00\x00\x00\x00\x00\x00\x01c"))
	if got := TreeVersion(mapping, custom); got != fmt.Sprintf("%x", want) {
		t.Fatalf("got %s want %x", got, want)
	}
	if TreeVersion(mapping, custom) == TreeVersion([]byte("a"), []byte("bc")) {
		t.Fatal("length boundaries must affect tree identity")
	}
}

func TestTaxonomyHashes_DefaultBytesAndMissingMapping(t *testing.T) {
	mapping := []byte("mapping")
	defaults := []byte("[]\n")
	treeInput := append([]byte("\x00\x00\x00\x00\x00\x00\x00\x07mapping\x00\x00\x00\x00\x00\x00\x00\x03"), defaults...)
	treeWant := sha256.Sum256(treeInput)
	overridesWant := sha256.Sum256(defaults)
	if got := TreeVersion(mapping, defaults); got != fmt.Sprintf("%x", treeWant) {
		t.Fatalf("tree got %s want %x", got, treeWant)
	}
	if got := OverridesHash(mapping, defaults); got != fmt.Sprintf("%x", overridesWant) {
		t.Fatalf("overrides got %s want %x", got, overridesWant)
	}
	for _, missing := range [][]byte{nil, {}} {
		if TreeVersion(missing, defaults) != "" || OverridesHash(missing, defaults) != "" {
			t.Fatal("missing mapping produced a usable identity")
		}
	}
	if OverridesHash(mapping, nil) == OverridesHash(mapping, defaults) {
		t.Fatal("override hash must use exact bytes")
	}
}
