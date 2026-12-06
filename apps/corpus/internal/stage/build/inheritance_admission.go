package build

import (
	"context"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/taxonomy"
	"github.com/jackc/pgx/v5"
)

type referenceArticle struct {
	id   int64
	text string
}

type referenceArticleReader interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func (l *loader) admittedInheritance(ctx context.Context, input TaxonomyInput, nodes map[string]taxonomyNode) (inheritanceResult, error) {
	reference := input.inheritance
	if !reference.loaded {
		return inheritanceResult{}, fmt.Errorf("taxonomy inheritance reference is not loaded")
	}
	if err := reference.pinned(); err != nil {
		return inheritanceResult{}, err
	}
	result, err := l.inheritance(ctx, input, nodes)
	if err != nil {
		return inheritanceResult{}, err
	}
	articles, err := readReferenceArticles(ctx, l.tx, reference.labels)
	if err != nil {
		return inheritanceResult{}, err
	}
	result.gate = scoreInheritanceReference(reference, articles, result.assignments, nodes)
	return result, nil
}

func readReferenceArticles(ctx context.Context, db referenceArticleReader, labels taxonomy.FrozenLabels) (map[taxonomy.ArticleID]referenceArticle, error) {
	out := map[taxonomy.ArticleID]referenceArticle{}
	if len(labels.Articles) == 0 {
		return out, nil
	}
	keys := make([]string, 0, len(labels.Articles))
	anchors := make([]string, 0, len(labels.Articles))
	for _, article := range labels.Articles {
		keys = append(keys, article.Key)
		anchors = append(anchors, article.Anchor)
	}
	rows, err := db.Query(ctx, `SELECT d.key,p.anchor,p.id,p.text FROM unnest($1::text[],$2::text[]) AS r(key,anchor) JOIN document d ON d.key=r.key JOIN provision p ON p.document_id=d.id AND p.anchor=r.anchor WHERE p.kind='dieu'`, keys, anchors)
	if err != nil {
		return nil, fmt.Errorf("read inheritance reference articles: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id taxonomy.ArticleID
		var article referenceArticle
		if err = rows.Scan(&id.Key, &id.Anchor, &article.id, &article.text); err != nil {
			return nil, fmt.Errorf("scan inheritance reference article: %w", err)
		}
		out[id] = article
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("read inheritance reference articles: %w", err)
	}
	return out, nil
}

func scoreInheritanceReference(reference inheritanceReference, articles map[taxonomy.ArticleID]referenceArticle, predictions map[int64]map[int64]bool, nodes map[string]taxonomyNode) inheritanceGate {
	digest := reference.sha256
	all, fragments := inheritanceGateRows(), []taxonomy.ArticleID{}
	gate := inheritanceGate{Rows: inheritanceGateRows(), ReferenceSHA256: &digest, AllEntryRows: &all, ExcludedFragments: &fragments}
	if !reference.present {
		finishReferenceGate(&gate, false)
		return gate
	}
	byID := map[int64]taxonomyNode{}
	for _, n := range nodes {
		byID[n.id] = n
	}
	invalid := 0
	for _, label := range reference.labels.Articles {
		gate.Articles++
		id := taxonomy.ArticleID{Key: label.Key, Anchor: label.Anchor}
		article, present := articles[id]
		valid := present && taxonomy.OwnTextSHA256(article.text) == label.OwnTextSHA256
		truth := map[int64]bool{}
		for _, code := range label.Codes {
			n, known := nodes[code]
			valid = valid && known && n.status == "active" && (!label.NoNode || n.level == 2)
			if known {
				truth[n.id] = true
			}
		}
		if !valid {
			invalid++
		}
		fragment := valid && taxonomy.IsFragment(article.text)
		if fragment {
			fragments = append(fragments, id)
		}
		var predicted map[int64]bool
		if present {
			predicted = predictions[article.id]
		}
		predictedLevels, truthLevels := inheritanceLevels(predicted, byID), inheritanceLevels(truth, byID)
		for i := range gate.Rows {
			if label.NoNode && i > 0 {
				continue
			}
			hits, total := scoreReferenceLevel(predictedLevels[i], truthLevels[i], valid, i == 0)
			all[i].Numerator += hits
			all[i].Denominator += total
			if !fragment {
				gate.Rows[i].Numerator += hits
				gate.Rows[i].Denominator += total
			}
		}
	}
	finishReferenceGate(&gate, invalid*20 > gate.Articles)
	return gate
}

func scoreReferenceLevel(predicted, truth map[int64]bool, valid, levelTwo bool) (int, int) {
	if valid && !levelTwo && len(predicted) == 0 && len(truth) == 0 {
		return 0, 0
	}
	hits := 0
	for id := range predicted {
		if valid && truth[id] {
			hits++
		}
	}
	return hits, max(len(predicted), 1)
}
