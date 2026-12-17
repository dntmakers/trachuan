//go:build frameworksproof

package proof

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/evaluate"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval"
)

type vectorSource struct {
	vector  embedding.Vector
	calls   int
	failure error
	recipe  embedding.Recipe
}

func (s *vectorSource) Recipe(context.Context) (embedding.Recipe, error) { return s.recipe, s.failure }
func (s *vectorSource) Embed(context.Context, string) (embedding.Vector, error) {
	s.calls++
	return s.vector, s.failure
}
func validVectorSource() *vectorSource {
	r := embedding.QueryRecipe1()
	v := make([]float32, r.Dimensions)
	v[0] = 1
	return &vectorSource{recipe: r, vector: embedding.Vector{Values: v, TokenCount: 1, RecipeHash: r.Hash()}}
}
func denseBytes(t *testing.T) []byte {
	t.Helper()
	b, e := json.Marshal(steprecipe.Dense())
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func TestPinnedQueryCache_ValidationAndStickyFailure(t *testing.T) {
	cases := []struct {
		name   string
		change func(*embedding.Vector)
	}{
		{"hash", func(v *embedding.Vector) { v.RecipeHash = "wrong" }},
		{"zero tokens", func(v *embedding.Vector) { v.TokenCount = 0 }},
		{"too many tokens", func(v *embedding.Vector) { v.TokenCount = 100000 }},
		{"dimension", func(v *embedding.Vector) { v.Values = nil }},
		{"nonfinite", func(v *embedding.Vector) { v.Values[0] = float32(math.NaN()) }},
		{"norm", func(v *embedding.Vector) { v.Values[0] = 0 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := validVectorSource()
			tc.change(&src.vector)
			cache, err := NewPinnedQueryCache(context.Background(), denseBytes(t), src)
			if err != nil {
				t.Fatal(err)
			}
			if err = cache.cache.Prepare(context.Background(), []evaluate.GoldenCase{{Question: "invented"}}); err != nil {
				t.Fatalf("ordinary prepare: %v", err)
			}
			for range 2 {
				if _, err = cache.Embed(context.Background(), "invented"); !errors.Is(err, ErrProofRuntime) {
					t.Fatalf("got %v", err)
				}
			}
			if src.calls != 1 {
				t.Fatalf("calls %d", src.calls)
			}
			if err = cache.PrepareRequired(context.Background(), []evaluate.GoldenCase{{Question: "invented"}}); !errors.Is(err, ErrProofRuntime) {
				t.Fatalf("prepare %v", err)
			}
		})
	}
}
func TestPinnedQueryCache_RuntimeDrift(t *testing.T) {
	src := validVectorSource()
	cache, err := NewPinnedQueryCache(context.Background(), denseBytes(t), src)
	if err != nil {
		t.Fatal(err)
	}
	src.recipe.Runtime = "changed"
	if _, err = cache.Embed(context.Background(), "invented"); !errors.Is(err, ErrProofRuntime) {
		t.Fatalf("accepted changed runtime: %v", err)
	}
	if src.calls != 0 {
		t.Fatalf("calls %d", src.calls)
	}
}
func TestPinnedQueryCache_CancellationIsSticky(t *testing.T) {
	src := validVectorSource()
	cache, err := NewPinnedQueryCache(context.Background(), denseBytes(t), src)
	if err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err = cache.PrepareRequired(cancelled, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled preparation: %v", err)
	}
	if _, err = cache.Embed(cancelled, "cancelled"); err == nil {
		t.Fatal("accepted cancelled request")
	}
	if _, err = cache.Embed(context.Background(), "cancelled"); err == nil {
		t.Fatal("retried cancelled request")
	}
	if src.calls != 0 {
		t.Fatalf("calls %d", src.calls)
	}
}
func TestPinnedQueryCache_Shared(t *testing.T) {
	src := validVectorSource()
	cache, err := NewPinnedQueryCache(context.Background(), denseBytes(t), src)
	if err != nil {
		t.Fatal(err)
	}
	var evaluation, calibration retrieval.Embedder = cache, cache
	a, err := evaluation.Embed(context.Background(), "a")
	if err != nil {
		t.Fatal(err)
	}
	a.Values[0] = 0
	b, err := calibration.Embed(context.Background(), "a")
	if err != nil || b.Values[0] != 1 || src.calls != 1 {
		t.Fatalf("cache %v %d", err, src.calls)
	}
}
func TestPinnedQueryCache_Concurrent(t *testing.T) {
	src := validVectorSource()
	cache, err := NewPinnedQueryCache(context.Background(), denseBytes(t), src)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			v, e := cache.Embed(context.Background(), "same")
			if e != nil || v.Values[0] != 1 {
				t.Errorf("embed %v", e)
			}
		})
	}
	wg.Wait()
	if src.calls != 1 {
		t.Fatalf("calls %d", src.calls)
	}
}
func TestPinnedQueryCache_Runtime(t *testing.T) {
	ctx := context.Background()
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := NewPinnedQueryCache(cancelled, denseBytes(t), validVectorSource()); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled runtime: %v", err)
	}
	var missing *vectorSource
	if _, err := NewPinnedQueryCache(ctx, denseBytes(t), missing); !errors.Is(err, ErrProofRuntime) {
		t.Fatal(err)
	}
	src := validVectorSource()
	src.failure = errors.New("offline")
	if _, err := NewPinnedQueryCache(ctx, denseBytes(t), src); !errors.Is(err, ErrProofRuntime) {
		t.Fatal(err)
	}
	if _, err := NewPinnedQueryCache(ctx, []byte(`{}`), validVectorSource()); !errors.Is(err, ErrProofRuntime) {
		t.Fatal(err)
	}
}
func TestVectorRow_LittleEndianHash(t *testing.T) {
	src := validVectorSource()
	invalidRecipe := src.recipe
	invalidRecipe.Model = "other"
	invalid := src.vector
	invalid.RecipeHash = invalidRecipe.Hash()
	if _, err := NewVectorRow("20990101", "case", invalid, invalidRecipe); err == nil {
		t.Fatal("accepted unsupported recipe")
	}
	row, err := NewVectorRow("20990101", "case", src.vector, src.recipe)
	if err != nil {
		t.Fatal(err)
	}
	data := make([]byte, len(src.vector.Values)*4)
	for i, v := range src.vector.Values {
		binary.LittleEndian.PutUint32(data[i*4:], math.Float32bits(v))
	}
	digest := sha256.Sum256(data)
	if row.VectorSHA256 != hex.EncodeToString(digest[:]) {
		t.Fatalf("wrong vector hash %s", row.VectorSHA256)
	}
	src.vector.Values[1] = math.Float32frombits(0x80000000)
	negative, err := NewVectorRow("20990102", "case", src.vector, src.recipe)
	if err != nil {
		t.Fatal(err)
	}
	if err = CheckVectorRows([]VectorRow{row, negative}, map[VectorCaseKey]string{{Release: row.Release, CaseID: row.CaseID}: "query", {Release: negative.Release, CaseID: negative.CaseID}: "query"}); err == nil {
		t.Fatal("accepted signed zero drift")
	}
}
func TestVectorRows_SharedQueryAcrossCases(t *testing.T) {
	hash := strings.Repeat("a", 64)
	one := VectorRow{Release: "20990101", CaseID: "case-a", RecipeHash: embedding.QueryRecipe1().Hash(), TokenCount: 1, VectorSHA256: hash}
	two := one
	two.CaseID = "case-b"
	two.VectorSHA256 = strings.Repeat("b", 64)
	cases := map[VectorCaseKey]string{{Release: one.Release, CaseID: one.CaseID}: "same query", {Release: two.Release, CaseID: two.CaseID}: "same query"}
	if err := CheckVectorRows([]VectorRow{one, two}, cases); err == nil {
		t.Fatal("accepted drift across query aliases")
	}
	two.VectorSHA256 = one.VectorSHA256
	if err := CheckVectorRows([]VectorRow{one, two}, cases); err != nil {
		t.Fatal(err)
	}
	delete(cases, VectorCaseKey{Release: two.Release, CaseID: two.CaseID})
	if err := CheckVectorRows([]VectorRow{one, two}, cases); err == nil {
		t.Fatal("accepted missing query binding")
	}
}
func TestVectorRows_ClosedAndMatching(t *testing.T) {
	hash := strings.Repeat("a", 64)
	r := VectorRow{Release: "20990101", CaseID: "case", RecipeHash: embedding.QueryRecipe1().Hash(), TokenCount: 1, VectorSHA256: hash}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = DecodeVectorRow(strings.NewReader(string(b))); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{`{}`, string(b) + ` {}`, strings.Replace(string(b), `"release":`, `"release":"x","release":`, 1)} {
		if _, err = DecodeVectorRow(strings.NewReader(raw)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	cases := map[VectorCaseKey]string{{Release: "20990101", CaseID: "case"}: "query", {Release: "20990102", CaseID: "case"}: "query"}
	badCount := r
	badCount.TokenCount = embedding.QueryRecipe1().TokenCap + 1
	if err = CheckVectorRows([]VectorRow{badCount}, cases); err == nil {
		t.Fatal("accepted excessive token count")
	}
	badRecipe := r
	badRecipe.RecipeHash = hash
	if err = CheckVectorRows([]VectorRow{badRecipe}, cases); err == nil {
		t.Fatal("accepted unsupported recipe hash")
	}
	badID := r
	badID.CaseID = " \n"
	if err = CheckVectorRows([]VectorRow{badID}, cases); err == nil {
		t.Fatal("accepted invalid case ID")
	}
	other := r
	other.Release = "20990102"
	if err = CheckVectorRows([]VectorRow{r, other}, cases); err != nil {
		t.Fatal(err)
	}
	other.VectorSHA256 = strings.Repeat("b", 64)
	if err = CheckVectorRows([]VectorRow{r, other}, cases); err == nil {
		t.Fatal("accepted mismatched vector")
	}
}
