package lexical

import (
	"context"
	"hash/fnv"
)

func Dimension(token string, recipe Recipe) int32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(token))
	return dimensionIndex(h.Sum32(), recipe.Dimensions)
}

func dimensionIndex(sum uint32, dimensions int) int32 {
	return int32(sum%uint32(dimensions) + 1)
}

const hashBlock = 4096

func dimensionBlocks(ctx context.Context, token string, recipe Recipe) (int32, error) {
	h := fnv.New32a()
	for len(token) > 0 {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		n := min(len(token), hashBlock)
		_, _ = h.Write([]byte(token[:n]))
		token = token[n:]
	}
	return dimensionIndex(h.Sum32(), recipe.Dimensions), nil
}
