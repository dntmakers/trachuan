package artifact

import (
	"context"
	"errors"
	"fmt"
	"io"

	"golang.org/x/sys/unix"
)

func VerifyArtifactBoundedStream(ctx context.Context, dir, manifestHash string, maxManifestBytes int64, memberLimits map[string]int64, consume func(string, string, io.Reader) error) error {
	return verifyArtifactBoundedStream(ctx, dir, manifestHash, maxManifestBytes, memberLimits, recheckStructure, consume)
}

func VerifyArtifactBoundedStreamFinal(ctx context.Context, dir, manifestHash string, maxManifestBytes int64, memberLimits map[string]int64, consume func(string, string, io.Reader) error) error {
	return verifyArtifactBoundedStream(ctx, dir, manifestHash, maxManifestBytes, memberLimits, recheckContent, consume)
}

func verifyArtifactBoundedStream(ctx context.Context, dir, manifestHash string, maxManifestBytes int64, memberLimits map[string]int64, recheck recheckMode, consume func(string, string, io.Reader) error) (err error) {
	if ctx == nil || consume == nil || !validBoundedLimit(maxManifestBytes) || len(memberLimits) == 0 {
		return fmt.Errorf("invalid streaming verification input")
	}
	if err = validMemberLimits(memberLimits); err != nil {
		return err
	}
	fd, err := extentOpenDir(ctx, dir)
	if err != nil {
		return fmt.Errorf("open artifact directory: %w", err)
	}
	defer func() { err = errors.Join(err, unix.Close(fd)) }()
	return verifyBoundedFD(ctx, fd, manifestHash, maxManifestBytes, memberLimits, true, consume, recheck)
}
