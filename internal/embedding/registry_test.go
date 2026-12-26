package embedding

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestEmbeddedRegistry_ListsBothPairsWithoutAdmission(t *testing.T) {
	registry, err := EmbeddedRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if registry.Revision() != 1 {
		t.Errorf("revision = %d, want 1", registry.Revision())
	}
	reference := PairHashes{
		Document: "13a832d5b076a4ecac77ea73c35c5fae8fe735c7aa2763c6b74dfef65d14d5ec",
		Query:    "63ac35af615196ceda67fda05fb5abdbfd30128ef7275899f4cf621fcaed333c",
	}
	candidate := PairHashes{
		Document: "9b33033e9ce96afe73fe0e709a4937e6734f4fe082fefd732ee0076323d19351",
		Query:    "7c6ed8c0bceeb7f0ef7e88d368bc7b354939f781bea119c1825dc1270dfda886",
	}
	for _, tc := range []struct {
		name                    string
		hashes                  PairHashes
		id                      string
		documentLang, queryLang string
		served                  bool
	}{
		{"reference", reference, "python-3-14-10_go-1-27-3", "python 3.14.10", "go 1.27.3", true},
		{"candidate", candidate, "python-3-14-11_go-1-27-5", "python 3.14.11", "go 1.27.5", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pair, ok := registry.Lookup(tc.hashes)
			if !ok || pair.ID != tc.id || pair.Hashes() != tc.hashes || pair.Document.Language != tc.documentLang || pair.Query.Language != tc.queryLang {
				t.Errorf("Lookup = %+v, %v", pair, ok)
			}
			if got := registry.ServiceAccepts(tc.hashes); got != tc.served {
				t.Errorf("service accepts the pair = %v, want %v", got, tc.served)
			}
			if registry.InOneApprovedClass(tc.hashes, reference) {
				t.Error("revision 1 has an approved class")
			}
		})
	}
	for _, crossed := range []PairHashes{{reference.Document, candidate.Query}, {candidate.Document, reference.Query}} {
		if _, ok := registry.Lookup(crossed); ok || registry.ServiceAccepts(crossed) || registry.InOneApprovedClass(crossed, crossed) || registry.InOneApprovedClass(candidate, crossed) {
			t.Errorf("crossed pair %+v was accepted", crossed)
		}
	}
}

func TestEmbeddedRegistry_SelectsThePinnedRecipes(t *testing.T) {
	registry, err := EmbeddedRegistry()
	if err != nil {
		t.Fatal(err)
	}
	for name, pair := range map[string]Pair{"service": registry.Service(), "writer": registry.Writer()} {
		if pair.Document != DocumentRecipe1() || pair.Query != QueryRecipe1() {
			t.Errorf("%s pair = %+v, want the pinned recipes", name, pair)
		}
	}
}

func TestEmbeddedRegistry_LoadsOnce(t *testing.T) {
	first, err := EmbeddedRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if second, secondErr := EmbeddedRegistry(); secondErr != nil || first != second {
		t.Fatalf("second load = %p, %v, want %p", second, secondErr, first)
	}
}

func TestEmbeddedRegistry_SeesHiddenRecipeFiles(t *testing.T) {
	recipes, err := filepath.Abs("recipes")
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	draft := filepath.Join(directory, "draft.json")
	replaced := map[string]string{}
	for _, name := range []string{"_draft.json", ".draft.json"} {
		replaced[filepath.Join(recipes, name)] = draft
	}
	overlay, err := json.Marshal(map[string]any{"Replace": replaced})
	if err != nil {
		t.Fatal(err)
	}
	overlayFile := filepath.Join(directory, "overlay.json")
	for name, data := range map[string][]byte{draft: []byte("{}"), overlayFile: overlay} {
		if err = os.WriteFile(name, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	output, err := exec.Command("go", "list", "-overlay", overlayFile, "-f", `{{join .EmbedFiles "\n"}}`, ".").Output()
	if err != nil {
		t.Fatalf("list embedded files: %v", err)
	}
	files := strings.Fields(string(output))
	for _, name := range []string{"recipes/_draft.json", "recipes/.draft.json", "recipes/" + registryFile} {
		if !slices.Contains(files, name) {
			t.Errorf("embedded files %q lack %s", files, name)
		}
	}
}

func TestRegistry_InOneApprovedClassAddsToExactEquality(t *testing.T) {
	cases := readRegistryCases(t)
	registry, err := LoadRegistry(cases.directory(t, "unclassed"))
	if err != nil {
		t.Fatal(err)
	}
	service, writer := registry.Service().Hashes(), registry.Writer().Hashes()
	unlisted := PairHashes{Document: strings.Repeat("1", 64), Query: strings.Repeat("2", 64)}
	for _, tc := range []struct {
		name                    string
		first, second           PairHashes
		equal, inClass, combine bool
	}{
		{"equal unlisted pairs", unlisted, unlisted, true, false, true},
		{"equal listed pairs outside a class", service, service, true, false, true},
		{"equal class members", writer, writer, true, true, true},
		{"unlisted and listed", unlisted, writer, false, false, false},
		{"unrelated listed pairs", service, writer, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			equal, inClass := tc.first == tc.second, registry.InOneApprovedClass(tc.first, tc.second)
			if equal != tc.equal || inClass != tc.inClass || (equal || inClass) != tc.combine {
				t.Errorf("equal, in class = %v, %v, want %v, %v", equal, inClass, tc.equal, tc.inClass)
			}
		})
	}
}

func TestRegistry_ZeroValueAcceptsNothing(t *testing.T) {
	registry := &Registry{}
	listed := PairHashes{Document: DocumentRecipe1().Hash(), Query: QueryRecipe1().Hash()}
	for name, hashes := range map[string]PairHashes{"empty hashes": {}, "pinned hashes": listed} {
		t.Run(name, func(t *testing.T) {
			if pair, ok := registry.Lookup(hashes); ok || pair != (Pair{}) {
				t.Errorf("Lookup = %+v, %v", pair, ok)
			}
			if registry.ServiceAccepts(hashes) {
				t.Error("the service accepts the pair")
			}
			if registry.InOneApprovedClass(hashes, hashes) {
				t.Error("the pair is in an approved class")
			}
		})
	}
	if registry.Service() != (Pair{}) || registry.Writer() != (Pair{}) || registry.Revision() != 0 {
		t.Errorf("selections = %+v, %+v, revision %d", registry.Service(), registry.Writer(), registry.Revision())
	}
}

func TestValidatePair_NamesTheBrokenRule(t *testing.T) {
	registry, err := EmbeddedRegistry()
	if err != nil {
		t.Fatal(err)
	}
	both := func(change func(*Recipe)) func(*Recipe, *Recipe) {
		return func(document, query *Recipe) { change(document); change(query) }
	}
	for _, tc := range []struct {
		name   string
		change func(document, query *Recipe)
		want   registryRule
	}{
		{"unchanged", func(*Recipe, *Recipe) {}, ""},
		{"later patches", func(d, q *Recipe) { d.Language, q.Language = "python 3.14.99", "go 1.27.99" }, ""},
		{"document text", func(d, _ *Recipe) { d.Revision = "a b" }, ruleReportText},
		{"query text", func(_, q *Recipe) { q.TokenizerRevision = "" }, ruleReportText},
		{"document digest", func(d, _ *Recipe) { d.WeightsSHA256 = "ab" }, ruleDigest},
		{"query digest", func(_, q *Recipe) { q.WeightsSHA256 = strings.Repeat("A", 64) }, ruleDigest},
		{"document component", func(d, _ *Recipe) { d.Language += "\n" }, ruleReportComponent},
		{"query component", func(_, q *Recipe) { q.RuntimeLibrary = "onnxruntime" }, ruleReportComponent},
		{"number", func(_, q *Recipe) { q.TokenCap = 0 }, ruleReportNumber},
		{"fixed field", both(func(r *Recipe) { r.Pooling = "mean" }), ruleReportFixed},
		{"runtime", func(d, _ *Recipe) { d.Precision = "int8" }, ruleReportRuntime},
		{"swapped sides", func(d, q *Recipe) { *d, *q = *q, *d }, ruleReportSide},
		{"two documents", func(d, q *Recipe) { *q = *d }, ruleReportSide},
		{"two queries", func(d, q *Recipe) { *d = *q }, ruleReportSide},
		{"shared model", func(d, _ *Recipe) { d.Model = "example/other" }, ruleSharedFields},
		{"shared resolved revision", func(d, _ *Recipe) { d.ResolvedRevision = "other" }, ruleSharedFields},
		{"shared tokenizer", func(d, _ *Recipe) { d.TokenizerSHA256 = strings.Repeat("a", 64) }, ruleSharedFields},
		{"shared dimensions", func(d, _ *Recipe) { d.Dimensions = 512 }, ruleSharedFields},
	} {
		t.Run(tc.name, func(t *testing.T) {
			document, query := registry.Writer().Document, registry.Writer().Query
			tc.change(&document, &query)
			err := ValidatePair(document, query)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var rule *registryError
			if !errors.As(err, &rule) || rule.rule != tc.want {
				t.Fatalf("ValidatePair = %v, want rule %q", err, tc.want)
			}
		})
	}
}
