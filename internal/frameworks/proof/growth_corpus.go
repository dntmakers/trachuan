//go:build frameworksproof

package proof

import (
	"context"
	"fmt"
)

func VerifySameGrowthCorpus(ctx context.Context, left, right PoolDatabase) error {
	leftPool, err := ReadPoolSnapshot(ctx, left)
	if err != nil {
		return fmt.Errorf("read left pool: %w", err)
	}
	rightPool, err := ReadPoolSnapshot(ctx, right)
	if err != nil {
		return fmt.Errorf("read right pool: %w", err)
	}
	if code := ComparePools(leftPool, rightPool, nil); code != "" {
		return fmt.Errorf("growth corpus pools differ: %w", code)
	}
	return nil
}
