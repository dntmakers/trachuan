//go:build manual

package releasefetch

import (
	"context"
	"os"
	"os/user"
	"strconv"
	"testing"
	"time"

	"danny.vn/trachuan/internal/releaseverify"
)

func TestLiveAWSVersion(t *testing.T) {
	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil {
		t.Fatal(err)
	}
	aws := transport{path: os.Getenv("CORPUS_AWS"), kind: "aws", env: []string{"HOME=" + account.HomeDir, "PATH=/usr/bin:/bin"}, check: releaseverify.CheckTransportExecutable, run: runCommand}
	if err = aws.version(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestLiveLawRelease(t *testing.T) {
	p, err := releaseverify.TransportPolicy()
	if err != nil {
		t.Fatal(err)
	}
	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err = releaseverify.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	oras := transport{path: os.Getenv("CORPUS_ORAS"), kind: "oras", env: []string{"HOME=" + account.HomeDir, "PATH=/usr/bin:/bin"}, check: releaseverify.CheckTransportExecutable, run: runCommand}
	r := registry{oras: oras, repository: p.Repository}
	manifest, bundle, err := r.fetch(ctx, "vn-20261127_2")
	if err != nil {
		t.Fatal(err)
	}
	result, err := releaseverify.Verify(ctx, releaseverify.Law, "vn", "20261127_2", manifest, bundle)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("verified manifest SHA-256 %s", result.SHA256)
}
