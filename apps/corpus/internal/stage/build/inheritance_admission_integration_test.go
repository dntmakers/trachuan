//go:build integration

package build

import (
	"context"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/taxonomy"
)

func TestInheritanceReference_ReadsReleaseArticles(t *testing.T) {
	f := fixture(t)
	taxonomyDocument(t, f)
	loadTaxonomyFixture(t, f, taxonomyInputFixture())
	var want referenceArticle
	err := f.corpus.QueryRow(context.Background(), `SELECT p.id,p.text FROM provision p JOIN document d ON d.id=p.document_id WHERE d.key='vn:vbpl:1' AND p.anchor='dieu-1'`).Scan(&want.id, &want.text)
	if err != nil {
		t.Fatal(err)
	}
	var clause bool
	err = f.corpus.QueryRow(context.Background(), `SELECT EXISTS(SELECT 1 FROM provision p JOIN document d ON d.id=p.document_id WHERE d.key='vn:vbpl:1' AND p.anchor='dieu-1-khoan-1' AND p.kind='khoan')`).Scan(&clause)
	if err != nil || !clause {
		t.Fatalf("clause fixture missing: %v", err)
	}
	labels := syntheticReference([]taxonomy.LabelArticle{
		{Key: "vn:vbpl:1", Anchor: "dieu-1", OwnTextSHA256: taxonomy.OwnTextSHA256(want.text), Codes: []string{"1.1.c1"}},
		{Key: "vn:vbpl:1", Anchor: "dieu-1-khoan-1", OwnTextSHA256: taxonomy.OwnTextSHA256("Synthetic clause"), Codes: []string{"1.1.c1"}},
		{Key: "vn:vbpl:1", Anchor: "dieu-9", OwnTextSHA256: taxonomy.OwnTextSHA256("absent"), Codes: []string{"1.1.c1"}},
		{Key: "vn:vbpl:404", Anchor: "dieu-1", OwnTextSHA256: taxonomy.OwnTextSHA256("absent"), Codes: []string{"1.1.c1"}},
	})
	got, err := readReferenceArticles(context.Background(), f.corpus, labels)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[taxonomy.ArticleID{Key: "vn:vbpl:1", Anchor: "dieu-1"}] != want {
		t.Fatalf("reference articles %+v, want only dieu-1 %+v", got, want)
	}
	empty, err := readReferenceArticles(context.Background(), f.corpus, taxonomy.FrozenLabels{})
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty reference read %v: %v", empty, err)
	}
}
