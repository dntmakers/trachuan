//go:build darwin

package releasefetch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/releaseverify"
)

func TestObjectGet_StreamsAndRefusesExtraBytes(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(root, "aws")
	script := `#!/bin/sh
if [ "$1" = "--version" ]; then printf 'aws-cli/2.40.0 test\n'; exit 0; fi
printf '%s' "$BODY" > /dev/fd/3
printf '{"ETag":"test","ContentRange":"bytes 0-3/4"}'
`
	if err = os.WriteFile(tool, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("dump"))
	digest := hex.EncodeToString(sum[:])
	for _, tc := range []struct {
		body string
		ok   bool
	}{{"dump", true}, {"dumps", false}, {"dum", false}, {"evil", false}} {
		t.Run(tc.body, func(t *testing.T) {
			c := transport{path: tool, kind: "aws", check: releaseverify.CheckTransportExecutable, run: runCommand, env: []string{"BODY=" + tc.body}}
			var dst bytes.Buffer
			_, err := runGet(context.Background(), c, []string{"get"}, &dst, 4, digest)
			if (err == nil) != tc.ok {
				t.Fatalf("unexpected result: %v", err)
			}
			if dst.Len() > 4 {
				t.Fatal("copied overflow")
			}
		})
	}
}
