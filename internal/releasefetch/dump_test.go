package releasefetch

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestDump_EnforcesSignedBytes(t *testing.T) {
	sum := sha256.Sum256([]byte("dump"))
	hash := hex.EncodeToString(sum[:])
	cases := []struct {
		name, data, digest string
		size               int64
		ok                 bool
	}{{"valid", "dump", hash, 4, true}, {"wrong hash", "evil", hash, 4, false}, {"short", "dum", hash, 4, false}, {"oversized", "dumps", hash, 4, false}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			err := copyDump(&out, bytes.NewBufferString(tc.data), tc.size, tc.digest)
			if (err == nil) != tc.ok {
				t.Fatalf("unexpected result: %v", err)
			}
			if out.Len() > int(tc.size) {
				t.Fatal("copied excess data")
			}
		})
	}
}
