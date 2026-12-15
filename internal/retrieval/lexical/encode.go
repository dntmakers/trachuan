package lexical

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"sort"
)

type Entry struct {
	Index int32
	Value float32
}

type Vector []Entry

func Document(text string, stats Stats, recipe Recipe) (Vector, error) {
	tokens, err := Tokenize(text, recipe)
	if err != nil {
		return nil, fmt.Errorf("tokenize document: %w", err)
	}
	tf := make(map[string]int)
	for _, token := range tokens {
		tf[token]++
	}
	return DocumentCounts(tf, stats, recipe)
}

func DocumentCounts(tf map[string]int, stats Stats, recipe Recipe) (Vector, error) {
	return DocumentCountsContext(context.Background(), tf, stats, recipe)
}

const checkInterval = 128

func DocumentCountsContext(ctx context.Context, tf map[string]int, stats Stats, recipe Recipe) (Vector, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := recipe.validate(); err != nil {
		return nil, err
	}
	length := 0
	terms := make([]string, 0, len(tf))
	for token, count := range tf {
		if len(terms)%checkInterval == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if count <= 0 {
			return nil, fmt.Errorf("invalid lexical frequency")
		}
		length += count
		terms = append(terms, token)
	}
	if err := sortDocument(ctx, terms, cmp.Compare[string]); err != nil {
		return nil, err
	}
	weights := make(map[int32]float64)
	cancellable := ctx.Done() != nil
	for i, token := range terms {
		if i%checkInterval == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		df := stats.DF[token]
		if stats.N <= 0 || df <= 0 || df > stats.N || stats.AvgDL <= 0 || math.IsNaN(stats.AvgDL) || math.IsInf(stats.AvgDL, 0) {
			return nil, fmt.Errorf("invalid lexical statistics")
		}
		freq := float64(tf[token])
		idf := math.Log(1 + (float64(stats.N-df)+0.5)/(float64(df)+0.5))
		var index int32
		if cancellable && len(token) > hashBlock {
			var err error
			index, err = dimensionBlocks(ctx, token, recipe)
			if err != nil {
				return nil, err
			}
		} else {
			index = Dimension(token, recipe)
		}
		weights[index] += idf * freq * (recipe.K1 + 1) / (freq + recipe.K1*(1-recipe.B+recipe.B*float64(length)/stats.AvgDL))
	}
	if len(weights) > 16000 {
		return nil, fmt.Errorf("lexical vector exceeds 16000 nonzeros")
	}
	result := make(Vector, 0, len(weights))
	for index, weight := range weights {
		if len(result)%checkInterval == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		value := float32(weight)
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) || value <= 0 {
			return nil, fmt.Errorf("invalid lexical weight")
		}
		result = append(result, Entry{index, value})
	}
	if err := sortDocument(ctx, result, func(a, b Entry) int { return cmp.Compare(a.Index, b.Index) }); err != nil {
		return nil, err
	}
	return result, nil
}

func sortDocument[T any](ctx context.Context, values []T, compare func(T, T) int) error {
	if len(values) <= checkInterval || ctx.Done() == nil {
		slices.SortFunc(values, compare)
		return ctx.Err()
	}
	sift := func(root, end int) {
		for child := 2*root + 1; child < end; child = 2*root + 1 {
			if child+1 < end && compare(values[child], values[child+1]) < 0 {
				child++
			}
			if compare(values[root], values[child]) >= 0 {
				break
			}
			values[root], values[child] = values[child], values[root]
			root = child
		}
	}
	for root := len(values)/2 - 1; root >= 0; root-- {
		if root%checkInterval == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		sift(root, len(values))
	}
	for end := len(values) - 1; end > 0; end-- {
		if end%checkInterval == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		values[0], values[end] = values[end], values[0]
		sift(0, end)
	}
	return ctx.Err()
}

func Query(text string, recipe Recipe) (Vector, error) {
	tokens, err := Tokenize(text, recipe)
	if err != nil {
		return nil, fmt.Errorf("tokenize query: %w", err)
	}
	dims := make(map[int32]struct{})
	for _, token := range tokens {
		dims[Dimension(token, recipe)] = struct{}{}
	}
	result := make(Vector, 0, len(dims))
	for d := range dims {
		result = append(result, Entry{d, 1})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Index < result[j].Index })
	return result, nil
}
