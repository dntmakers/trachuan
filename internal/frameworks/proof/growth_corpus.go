//go:build frameworksproof

package proof

import (
	"context"
)

func VerifySameGrowthCorpus(ctx context.Context, left, right PoolDatabase) error {
	leftPool, err := ReadPoolSnapshot(ctx, left)
	if err != nil {
		return growthWrap("read left pool", err)
	}
	rightPool, err := ReadPoolSnapshot(ctx, right)
	if err != nil {
		return growthWrap("read right pool", err)
	}
	if code := ComparePools(leftPool, rightPool, nil); code != "" {
		return growthWrap("growth corpus pools differ", code)
	}
	return nil
}
