package classify

import (
	"context"
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/taxonomy"
	"danny.vn/trachuan/internal/exactjson"
)

type LegacyTaxonomyBinding struct {
	FullHash                   string
	Mapping, Custom, Overrides []byte
}

type LegacyDocumentLock struct {
	DocumentKey, RequestHash string
}

type LegacyOpaqueArticle struct {
	DocumentKey, Anchor, Model string
}

type LegacyTaxonomyProof struct {
	TreeHash       string
	Set            ClassificationSet
	DocumentLocks  []LegacyDocumentLock
	OpaqueArticles []LegacyOpaqueArticle
}

func VerifyLegacyTaxonomySet(ctx context.Context, store artifact.Store, hash, country string, binding LegacyTaxonomyBinding) (LegacyTaxonomyProof, error) {
	var proof LegacyTaxonomyProof
	if !validKey(binding.FullHash) || len(binding.Mapping) == 0 || binding.Custom == nil || binding.Overrides == nil || taxonomy.Version(binding.Mapping, binding.Custom, binding.Overrides) != binding.FullHash {
		return proof, fmt.Errorf("invalid legacy taxonomy byte proof")
	}
	set, err := ReadClassificationSet(ctx, store, hash, country, binding.FullHash)
	if err != nil {
		return proof, fmt.Errorf("verify legacy set: %w", err)
	}
	fields, err := exactjson.KeyObject(set.Policy.Article)
	var model string
	var article Recipe
	if err != nil || !exactjson.ExactFieldNames(fields, []string{"model"}) || json.Unmarshal(set.Policy.Article, &article) != nil || json.Unmarshal(fields["model"], &model) != nil || model == "" {
		return proof, fmt.Errorf("invalid legacy article model")
	}
	seenLocks := map[LegacyDocumentLock]bool{}
	seenArticles := map[LegacyOpaqueArticle]bool{}
	collect := func(documents []PackedDocument, articles []PackedArticle) error {
		docKeys := make(map[string]bool, len(documents))
		for _, document := range documents {
			if document.Key == "" || !validKey(document.RequestHash) || docKeys[document.Key] {
				return fmt.Errorf("invalid legacy document lock")
			}
			docKeys[document.Key] = true
			lock := LegacyDocumentLock{document.Key, document.RequestHash}
			if !seenLocks[lock] {
				seenLocks[lock] = true
				proof.DocumentLocks = append(proof.DocumentLocks, lock)
			}
		}
		localArticles := map[[2]string]bool{}
		for _, item := range articles {
			key := [2]string{item.Key, item.Anchor}
			if !docKeys[item.Key] || item.Anchor == "" || !validKey(item.OwnTextSHA256) || localArticles[key] {
				return fmt.Errorf("invalid legacy article history")
			}
			localArticles[key] = true
			history := LegacyOpaqueArticle{item.Key, item.Anchor, model}
			if !seenArticles[history] {
				seenArticles[history] = true
				proof.OpaqueArticles = append(proof.OpaqueArticles, history)
			}
		}
		return nil
	}
	if err = collect(set.Documents, set.Articles); err != nil {
		return LegacyTaxonomyProof{}, err
	}
	for _, reference := range set.References {
		if err = collect(reference.Documents, reference.Articles); err != nil {
			return LegacyTaxonomyProof{}, err
		}
	}
	proof.TreeHash = taxonomy.TreeVersion(binding.Mapping, binding.Custom)
	proof.Set = set
	return proof, nil
}
