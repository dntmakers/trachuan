//go:build frameworksproof

package proof

import (
	"context"

	"danny.vn/trachuan/internal/frameworks/parse"
)

func VerifySameGrowthCorpus(ctx context.Context, left, right PoolDatabase, table parse.Table) error {
	leftPool, err := ReadPoolSnapshot(ctx, left, table)
	if err != nil {
		return growthWrap("read left pool", err)
	}
	rightPool, err := ReadPoolSnapshot(ctx, right, table)
	if err != nil {
		return growthWrap("read right pool", err)
	}
	if code := ComparePools(leftPool, rightPool, nil); code != "" {
		return growthWrap("growth corpus pools differ", code)
	}
	return nil
}
