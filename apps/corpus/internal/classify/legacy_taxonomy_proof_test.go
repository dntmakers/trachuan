package classify

import (
	"context"
	"encoding/json"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/taxonomy"
)

func TestLegacyTaxonomyProof_RejectsCaseAliasedModel(t *testing.T) {
	mapping, custom, overrides := []byte("mapping"), []byte("custom"), []byte("overrides")
	full := taxonomy.Version(mapping, custom, overrides)
	policy := ClassificationPolicy{Document: Recipe{Model: "model"}, Article: json.RawMessage(`{"Model":"other","model":"model"}`)}
	hash, err := policy.Hash()
	if err != nil {
		t.Fatal(err)
	}
	set := ClassificationSet{Version: 1, Source: ClassificationBuild{Country: "vn"}, Taxonomy: full, Policy: policy, PolicyHash: hash}
	raw, err := json.Marshal(set)
	if err != nil {
		t.Fatal(err)
	}
	store := artifact.Store{Root: t.TempDir()}
	digest, err := writePackSet(context.Background(), store, raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = VerifyLegacyTaxonomySet(context.Background(), store, digest, "vn", LegacyTaxonomyBinding{full, mapping, custom, overrides}); err == nil {
		t.Fatal("accepted case-aliased model")
	}
}

func TestLegacyTaxonomyProof_VerifiesSetWithoutArchives(t *testing.T) {
	mapping, custom, overrides := []byte("mapping"), []byte("custom"), []byte("overrides")
	full := taxonomy.Version(mapping, custom, overrides)
	policy := ClassificationPolicy{Document: Recipe{Model: "model"}, Article: json.RawMessage(`{"model":"model"}`)}
	policyHash, err := policy.Hash()
	if err != nil {
		t.Fatal(err)
	}
	set := ClassificationSet{Version: 1, Source: ClassificationBuild{Country: "vn"}, Taxonomy: full, Policy: policy, PolicyHash: policyHash, Documents: []PackedDocument{{Key: "doc", RequestHash: digest([]byte("request"))}}, Articles: []PackedArticle{{Key: "doc", Anchor: "a", OwnTextSHA256: digest([]byte("text"))}}}
	raw, err := json.Marshal(set)
	if err != nil {
		t.Fatal(err)
	}
	store := artifact.Store{Root: t.TempDir()}
	hash, err := writePackSet(context.Background(), store, raw)
	if err != nil {
		t.Fatal(err)
	}
	binding := LegacyTaxonomyBinding{FullHash: full, Mapping: mapping, Custom: custom, Overrides: overrides}
	proof, err := VerifyLegacyTaxonomySet(context.Background(), store, hash, "vn", binding)
	if err != nil {
		t.Fatal(err)
	}
	if proof.TreeHash != taxonomy.TreeVersion(mapping, custom) || len(proof.DocumentLocks) != 1 || proof.DocumentLocks[0].RequestHash != set.Documents[0].RequestHash || len(proof.OpaqueArticles) != 1 || proof.OpaqueArticles[0].Model != "model" {
		t.Fatalf("unexpected proof: %+v", proof)
	}
	for _, tc := range []struct {
		name    string
		binding LegacyTaxonomyBinding
	}{
		{"missing mapping", LegacyTaxonomyBinding{full, nil, custom, overrides}},
		{"missing custom", LegacyTaxonomyBinding{full, mapping, nil, overrides}},
		{"missing overrides", LegacyTaxonomyBinding{full, mapping, custom, nil}},
		{"forged mapping", LegacyTaxonomyBinding{full, []byte("forged"), custom, overrides}},
		{"forged custom", LegacyTaxonomyBinding{full, mapping, []byte("forged"), overrides}},
		{"forged overrides", LegacyTaxonomyBinding{full, mapping, custom, []byte("forged")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, verifyErr := VerifyLegacyTaxonomySet(context.Background(), store, hash, "vn", tc.binding); verifyErr == nil {
				t.Fatal("accepted invalid bytes")
			}
		})
	}
	if _, err = VerifyLegacyTaxonomySet(context.Background(), store, digest([]byte("other")), "vn", binding); err == nil {
		t.Fatal("accepted missing set")
	}
	if _, err = VerifyLegacyTaxonomySet(context.Background(), store, hash, "sg", binding); err == nil {
		t.Fatal("accepted wrong country")
	}
}
