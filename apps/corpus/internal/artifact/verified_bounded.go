package artifact

import (
	"context"
	"errors"
	"fmt"
	"io"
)

func ReadVerifiedMemberBoundedStrict(ctx context.Context, dir, name, manifestHash string, maxManifestBytes, maxMemberBytes int64) (bool, string, []byte, error) {
	var data []byte
	listed, digest, err := StreamVerifiedMemberBoundedStrict(ctx, dir, name, manifestHash, maxManifestBytes, maxMemberBytes, func(r io.Reader) error {
		var readErr error
		data, readErr = io.ReadAll(r)
		return readErr
	})
	if err != nil {
		return false, "", nil, err
	}
	return listed, digest, data, nil
}

func StreamVerifiedMemberBoundedStrict(ctx context.Context, dir, name, manifestHash string, maxManifestBytes, maxMemberBytes int64, consume func(io.Reader) error) (bool, string, error) {
	return streamVerifiedMemberBounded(ctx, dir, name, manifestHash, maxManifestBytes, maxMemberBytes, strictManifestCheck, consume)
}

func StreamVerifiedMemberBounded(ctx context.Context, dir, name, manifestHash string, maxManifestBytes, maxMemberBytes int64, consume func(io.Reader) error) (bool, string, error) {
	return streamVerifiedMemberBounded(ctx, dir, name, manifestHash, maxManifestBytes, maxMemberBytes, nil, consume)
}

func streamVerifiedMemberBounded(ctx context.Context, dir, name, manifestHash string, maxManifestBytes, maxMemberBytes int64, check func([]byte, map[string]string) error, consume func(io.Reader) error) (bool, string, error) {
	if consume == nil || !validBoundedLimit(maxManifestBytes) || !validBoundedLimit(maxMemberBytes) {
		return false, "", fmt.Errorf("invalid artifact limit or consumer")
	}
	return streamVerifiedExtentChecked(ctx, dir, name, manifestHash, maxManifestBytes, maxMemberBytes, check, requireFullConsumption(consume))
}

func requireFullConsumption(consume func(io.Reader) error) func(io.Reader) error {
	return func(r io.Reader) error {
		if err := consume(r); err != nil {
			return err
		}
		var probe [1]byte
		n, err := r.Read(probe[:])
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if n != 0 || !errors.Is(err, io.EOF) {
			return fmt.Errorf("member was not fully consumed")
		}
		return nil
	}
}
