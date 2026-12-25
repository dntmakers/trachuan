package testfixture

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval"
)

const (
	PairReadable = "readable"
	PairUnlisted = "unlisted"
	PairBadStep  = "step"
	PairBadDense = "dense"
)

type PairCase struct {
	Name    string `json:"name"`
	Dense   string `json:"dense"`
	Embed   string `json:"embed"`
	Verdict string `json:"verdict"`
}

func ListedPairs(t *testing.T) (reference, candidate embedding.Pair) {
	t.Helper()
	registry, err := embedding.EmbeddedRegistry()
	if err != nil {
		t.Fatal(err)
	}
	find := func(document, query string) embedding.Pair {
		pair, ok := registry.Lookup(embedding.PairHashes{Document: document, Query: query})
		if !ok {
			t.Fatalf("pair %s, %s is not listed", document, query)
		}
		return pair
	}
	return find("13a832d5b076a4ecac77ea73c35c5fae8fe735c7aa2763c6b74dfef65d14d5ec", "63ac35af615196ceda67fda05fb5abdbfd30128ef7275899f4cf621fcaed333c"),
		find("9b33033e9ce96afe73fe0e709a4937e6734f4fe082fefd732ee0076323d19351", "7c6ed8c0bceeb7f0ef7e88d368bc7b354939f781bea119c1825dc1270dfda886")
}

func EmbeddedRegistry() *embedding.Registry {
	registry, err := embedding.EmbeddedRegistry()
	if err != nil {
		return nil
	}
	return registry
}

func RegistryOf(t *testing.T, service, writer int, pairs ...embedding.PairHashes) *embedding.Registry {
	t.Helper()
	reference, candidate := ListedPairs(t)
	reports := map[string]embedding.Recipe{}
	for _, report := range []embedding.Recipe{reference.Document, reference.Query, candidate.Document, candidate.Query} {
		reports[report.Hash()] = report
	}
	directory := fstest.MapFS{}
	listed := make([]map[string]string, len(pairs))
	for i, pair := range pairs {
		listed[i] = map[string]string{"id": fmt.Sprintf("pair-%d", i), "document_hash": pair.Document, "query_hash": pair.Query}
		for _, hash := range []string{pair.Document, pair.Query} {
			report, ok := reports[hash]
			if !ok {
				t.Fatalf("no report has digest %s", hash)
			}
			directory[hash+".json"] = &fstest.MapFile{Data: encodeRecipe(t, report)}
		}
	}
	directory["compatibility.json"] = &fstest.MapFile{Data: encodeRecipe(t, map[string]any{
		"version": 1, "revision": 1, "service_pair": fmt.Sprintf("pair-%d", service), "writer_pair": fmt.Sprintf("pair-%d", writer), "pairs": listed, "classes": []any{},
	})}
	registry, err := embedding.LoadRegistry(directory)
	if err != nil {
		t.Fatal(err)
	}
	return registry
}

func DenseFor(document, query embedding.Recipe) retrieval.DenseRecipe {
	return retrieval.DenseRecipe{Version: 1, Model: document.Model, Dimensions: document.Dimensions, Document: document, DocumentHash: document.Hash(), Query: query, QueryHash: query.Hash()}
}

func EmbedStepFor(document embedding.Recipe) steprecipe.Step {
	return embedStep(document.Hash(), embedding.StageRecipeHash(document))
}

func embedStep(document, stage string) steprecipe.Step {
	return steprecipe.Step{Name: "embed", Version: 1, Parameters: map[string]any{"embedding_recipe_hash": document, "law_stage_recipe_hash": stage}}
}

func PairCases(t *testing.T) []PairCase {
	t.Helper()
	reference, candidate := ListedPairs(t)
	oldDocument, oldQuery := reference.Document, reference.Query
	newDocument, newQuery := candidate.Document, candidate.Query
	changed := func(recipe embedding.Recipe, change func(*embedding.Recipe)) embedding.Recipe {
		change(&recipe)
		return recipe
	}
	language := func(value string) func(*embedding.Recipe) {
		return func(r *embedding.Recipe) { r.Language = value }
	}
	otherModel := func(r *embedding.Recipe) { r.Model = "example/other" }
	pooling := func(r *embedding.Recipe) { r.Pooling = "mean" }

	var cases []PairCase
	add := func(name, verdict string, dense retrieval.DenseRecipe, step steprecipe.Step) {
		cases = append(cases, PairCase{name, string(encodeRecipe(t, dense)), string(encodeRecipe(t, step)), verdict})
	}
	pair := func(name, verdict string, document, query embedding.Recipe) {
		add(name, verdict, DenseFor(document, query), EmbedStepFor(document))
	}
	pair("reference", PairReadable, oldDocument, oldQuery)
	pair("candidate", PairReadable, newDocument, newQuery)

	pair("reference document with candidate query", PairUnlisted, oldDocument, newQuery)
	pair("candidate document with reference query", PairUnlisted, newDocument, oldQuery)
	pair("later document patch", PairUnlisted, changed(newDocument, language("python 3.14.12")), newQuery)
	pair("later query patch", PairUnlisted, newDocument, changed(newQuery, language("go 1.27.6")))
	pair("later model", PairUnlisted, changed(newDocument, otherModel), changed(newQuery, otherModel))

	oldStage, newStage := embedding.StageRecipeHash(oldDocument), embedding.StageRecipeHash(newDocument)
	oldDense, newDense := DenseFor(oldDocument, oldQuery), DenseFor(newDocument, newQuery)
	add("reference row with candidate step", PairBadStep, oldDense, EmbedStepFor(newDocument))
	add("candidate row with reference step", PairBadStep, newDense, EmbedStepFor(oldDocument))
	add("candidate row with reference stage hash", PairBadStep, newDense, embedStep(newDocument.Hash(), oldStage))
	add("candidate row with reference document hash", PairBadStep, newDense, embedStep(oldDocument.Hash(), newStage))
	add("unlisted row with reference step", PairBadStep, DenseFor(newDocument, oldQuery), EmbedStepFor(oldDocument))

	edit := func(dense retrieval.DenseRecipe, change func(*retrieval.DenseRecipe)) retrieval.DenseRecipe {
		change(&dense)
		return dense
	}
	for _, tc := range []struct {
		name            string
		document, query func(*embedding.Recipe)
	}{
		{"empty model on both sides", func(r *embedding.Recipe) { r.Model = "" }, func(r *embedding.Recipe) { r.Model = "" }},
		{"document revision with a newline", func(r *embedding.Recipe) { r.Revision += "\n" }, nil},
		{"empty query tokenizer revision", nil, func(r *embedding.Recipe) { r.TokenizerRevision = "" }},
		{"document language with a newline", language("python 3.14.11\n"), nil},
		{"query language without a version", nil, language("go")},
		{"document tokenizer library with a third word", func(r *embedding.Recipe) { r.TokenizerLibrary += " x" }, nil},
		{"query runtime library without a version", nil, func(r *embedding.Recipe) { r.RuntimeLibrary = "onnxruntime" }},
		{"short document weights digest", func(r *embedding.Recipe) { r.WeightsSHA256 = r.WeightsSHA256[1:] }, nil},
		{"uppercase query weights digest", nil, func(r *embedding.Recipe) { r.WeightsSHA256 = strings.Repeat("A", 64) }},
		{"short tokenizer digest on both sides", func(r *embedding.Recipe) { r.TokenizerSHA256 = "ab" }, func(r *embedding.Recipe) { r.TokenizerSHA256 = "ab" }},
	} {
		document, query := newDocument, newQuery
		if tc.document != nil {
			tc.document(&document)
		}
		if tc.query != nil {
			tc.query(&query)
		}
		pair(tc.name, PairBadDense, document, query)
	}
	add("reference report with candidate document digest", PairBadDense, edit(oldDense, func(d *retrieval.DenseRecipe) { d.DocumentHash = newDense.DocumentHash }), EmbedStepFor(oldDocument))
	add("candidate report with reference query digest", PairBadDense, edit(newDense, func(d *retrieval.DenseRecipe) { d.QueryHash = oldDense.QueryHash }), EmbedStepFor(newDocument))
	add("version 2", PairBadDense, edit(newDense, func(d *retrieval.DenseRecipe) { d.Version = 2 }), EmbedStepFor(newDocument))
	add("other row model", PairBadDense, edit(newDense, func(d *retrieval.DenseRecipe) { d.Model = "example/other" }), EmbedStepFor(newDocument))
	add("other row dimensions", PairBadDense, edit(newDense, func(d *retrieval.DenseRecipe) { d.Dimensions = 512 }), EmbedStepFor(newDocument))
	pair("sides swapped", PairBadDense, newQuery, newDocument)
	pair("sides with different models", PairBadDense, newDocument, changed(newQuery, otherModel))
	pair("other pooling on both sides", PairBadDense, changed(newDocument, pooling), changed(newQuery, pooling))
	pair("truncating query", PairBadDense, newDocument, changed(newQuery, func(r *embedding.Recipe) { r.Truncation = true }))
	pair("no document token cap", PairBadDense, changed(newDocument, func(r *embedding.Recipe) { r.TokenCap = 0 }), newQuery)

	text := func(name, verdict, dense, step, old, replacement string) {
		target := &dense
		if verdict == PairBadStep {
			target = &step
		}
		if strings.Count(*target, old) != 1 {
			t.Fatalf("%s: %q does not occur once", name, old)
		}
		*target = strings.Replace(*target, old, replacement, 1)
		if !json.Valid([]byte(*target)) {
			t.Fatalf("%s: invalid JSON", name)
		}
		cases = append(cases, PairCase{name, dense, step, verdict})
	}
	denseText, stepText := cases[1].Dense, cases[1].Embed
	for _, tc := range []struct{ name, verdict, old, replacement string }{
		{"missing language", PairBadDense, `"language":"go 1.27.5",`, ``},
		{"null language", PairBadDense, `"language":"go 1.27.5"`, `"language":null`},
		{"extra report field", PairBadDense, `"language":"go 1.27.5"`, `"language":"go 1.27.5","extra":1`},
		{"language alias", PairBadDense, `"language":"go 1.27.5"`, `"LANGUAGE":"go 1.27.5"`},
		{"decimal token cap", PairBadDense, `"token_cap":256`, `"token_cap":256.0`},
		{"extra step parameter", PairBadStep, `"parameters":{`, `"parameters":{"extra":1,`},
		{"step parameter alias", PairBadStep, `"law_stage_recipe_hash"`, `"LAW_STAGE_RECIPE_HASH"`},
		{"missing stage hash", PairBadStep, `,"law_stage_recipe_hash":"` + newStage + `"`, ``},
		{"null document hash", PairBadStep, `"embedding_recipe_hash":"` + newDocument.Hash() + `"`, `"embedding_recipe_hash":null`},
		{"step version 2", PairBadStep, `"version":1`, `"version":2`},
		{"other step name", PairBadStep, `"name":"embed"`, `"name":"chunk"`},
	} {
		text(tc.name, tc.verdict, denseText, stepText, tc.old, tc.replacement)
	}
	return cases
}
