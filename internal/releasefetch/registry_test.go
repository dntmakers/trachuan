package releasefetch

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
)

func TestArtifact_RejectsInvalidDescriptors(t *testing.T) {
	hash := strings.Repeat("a", 64)
	valid := fmt.Sprintf(`{"artifactType":"application/vnd.trachuan.corpus-release.v1","layers":[{"digest":"sha256:%s","size":1,"annotations":{"org.opencontainers.image.title":"manifest.json"}},{"digest":"sha256:%s","size":2,"annotations":{"org.opencontainers.image.title":"manifest.sigstore.json"}}]}`, hash, hash)
	cases := []struct {
		name, data string
		accept     bool
	}{
		{"valid", valid, true},
		{"wrong type", strings.Replace(valid, "corpus-release.v1", "release.v1", 1), false},
		{"wrong title", strings.Replace(valid, "manifest.json", "other.json", 1), false},
		{"duplicate title", strings.Replace(valid, "manifest.sigstore.json", "manifest.json", 1), false},
		{"zero size", strings.Replace(valid, `"size":1`, `"size":0`, 1), false},
		{"oversized", strings.Replace(valid, `"size":1`, `"size":1048577`, 1), false},
		{"bad digest", strings.Replace(valid, "sha256:"+hash, "sha256:bad", 1), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseArtifact([]byte(tc.data))
			if (err == nil) != tc.accept {
				t.Fatalf("accept=%t error=%v", err == nil, err)
			}
		})
	}
}
func TestLayer_RefusesSubstitutedBytes(t *testing.T) {
	sum := sha256.Sum256([]byte("good"))
	d := descriptor{Digest: "sha256:" + hex.EncodeToString(sum[:]), Size: 4}
	if err := checkLayer([]byte("good"), d); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"evil", "bad", "toolong"} {
		if checkLayer([]byte(v), d) == nil {
			t.Fatalf("accepted %q", v)
		}
	}
}
