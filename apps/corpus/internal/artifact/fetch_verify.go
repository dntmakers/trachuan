package artifact

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"

	"golang.org/x/sys/unix"
)

func VerifyFetchBounded(ctx context.Context, dir, manifestHash string, maxManifestBytes int64) (members map[string]string, err error) {
	if ctx == nil || maxManifestBytes < -1 || maxManifestBytes == math.MaxInt64 {
		return nil, fmt.Errorf("invalid fetch verification input")
	}
	fd, err := extentOpenDir(ctx, dir)
	if err != nil {
		return nil, err
	}
	defer func() {
		err = errors.Join(err, unix.Close(fd))
		if err != nil {
			members = nil
		}
	}()
	raw, err := extentReadManifest(ctx, fd, maxManifestBytes)
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != manifestHash {
		return nil, ErrManifestHashMismatch
	}
	entries, err := parseManifest(raw)
	if err != nil {
		return nil, err
	}
	if err = strictManifestCheck(raw, entries); err != nil {
		return nil, err
	}
	walk := newMemberWalk(entries, "files", func(dirfd int, name, _, digest string) error {
		return extentReadMember(ctx, dirfd, name, digest, -1, func(r io.Reader) error { _, copyErr := io.Copy(io.Discard, r); return copyErr })
	})
	if err = walk.run(ctx, fd, ""); err != nil {
		return nil, err
	}
	if err = walk.complete(); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	return entries, nil
}
