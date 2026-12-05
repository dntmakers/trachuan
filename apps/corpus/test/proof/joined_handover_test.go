//go:build integration && faultinject

package proof

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/testpg"
)

func joinedScopeRun(t *testing.T, h *harness, named string) {
	t.Helper()
	source := `country: vn
vbpl:
  selection_version: 1
  sweep_agencies: ["62"]
  named_numbers: ["71/2025/QH15"]
chinhphu:
  issuer_policy_version: 1
  central_issuer_forms: ["Chính phủ"]
  named_numbers: [` + named + `]
central_issuers:
  NHNN: NGÂN HÀNG NHÀ NƯỚC VIỆT NAM
relation_codes:
  "10": {kind: amends_supplements, label: amends, amending: true}
status_codes:
  "CCHL": {class: not_yet, current: false}
  "CHL": {class: in_force, current: true}
  "HHL1P": {class: partial, current: true}
`
	if err := os.WriteFile(filepath.Join(h.root, "sources", "vn.yaml"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	h.startWorker("")
	h.command("start", "vn", h.rel, "--until", "relate")
	h.waitState("paused")
	h.stopWorker()
	dir := scopeEvalFixtures(h)
	newDir := dir + "-" + h.rel
	if err := os.Rename(dir, newDir); err != nil {
		t.Fatal(err)
	}
	builder := testpg.NewBuilder(t)
	doc := fakeEmbedder(t, embedding.DocumentRecipe1())
	query := fakeEmbedder(t, embedding.QueryRecipe1())
	h.extra = append(h.extra, "CORPUS_BUILDER_DATABASE_URL="+builder.URL, "CORPUS_BUILDER_TEMPLATE="+builder.Template, "CORPUS_DATABASE_DISK_PATH="+h.root, "CORPUS_EMBEDDER_URL="+doc.URL, "CORPUS_QUERY_EMBEDDER_URL="+query.URL, "CORPUS_EVAL_FIXTURES="+newDir)
	h.registerIndexCleanup(builder.URL)
	h.startWorker("")
	h.command("start", "vn", h.rel)
	h.waitIndexState()
	h.stopWorker()
}

func joinedHandOver(t *testing.T, reserved string, tc joinedCase) {
	t.Helper()
	h := newHarness(t)
	rels := []string{h.rel, reserved}
	slices.Sort(rels)
	vb, cp := scopeServers(t)
	base := scopeBuildServer(t, vb)
	h.gateway.server.Close()
	prior := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/doc/all" {
			base.Config.Handler.ServeHTTP(w, r)
			return
		}
		rec := httptest.NewRecorder()
		base.Config.Handler.ServeHTTP(rec, r)
		var response struct {
			Success bool `json:"success"`
			Data    struct {
				Total int              `json:"total"`
				Items []map[string]any `json:"items"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			http.Error(w, "fixture", http.StatusInternalServerError)
			return
		}
		response.Data.Items = slices.DeleteFunc(response.Data.Items, func(item map[string]any) bool { return item["id"] == "66518" })
		response.Data.Total = len(response.Data.Items)
		_ = json.NewEncoder(w).Encode(response)
	}))
	t.Cleanup(prior.Close)
	h.extra = append(h.extra, "CORPUS_CHINHPHU_URL="+cp.URL, "CORPUS_CHINHPHU_FILE_URL="+cp.URL, "CORPUS_CHINHPHU_LOOPBACK_HTTP=true", "CORPUS_CHINHPHU_RPS=1000", "CORPUS_CHINHPHU_IN_FLIGHT=4")
	h.gateway.server = prior
	h.rel = rels[0]
	joinedScopeRun(t, h, `"142/2026/NĐ-CP", "143/2026/NĐ-CP"`)
	h.previousReport = joinedArtifact(t, h, "eval", "report.json")
	joinedArtifact(t, h, "evidence", "identity.jsonl")
	h.gateway.server = base
	h.rel = rels[1]
	joinedScopeRun(t, h, tc.named)
	data, err := os.ReadFile(joinedArtifact(t, h, "evidence", "changes.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range tc.want {
		if !strings.Contains(string(data), want) {
			t.Errorf("missing %s in changes:\n%s", want, data)
		}
	}
	for _, absent := range tc.absent {
		if strings.Contains(string(data), absent) {
			t.Errorf("unexpected %s in changes:\n%s", absent, data)
		}
	}
}

type joinedCase struct {
	named        string
	want, absent []string
}

func TestProof_JoinedProjectionHandOver(t *testing.T) {
	proofBudget(t, true)
	reserved := testpg.Release(t)
	t.Run("pair", func(t *testing.T) {
		joinedHandOver(t, reserved, joinedCase{`"142/2026/NĐ-CP", "143/2026/NĐ-CP"`, []string{`"type":"document_key","key":"vn:vbpl:66518","before":"vn:chinhphu:218030"`}, []string{`"type":"document","key":"vn:chinhphu:218030"`, `"type":"document","key":"vn:vbpl:66518"`}})
	})
}

func TestProof_JoinedProjectionWithoutHandOver(t *testing.T) {
	proofBudget(t, true)
	reserved := testpg.Release(t)
	t.Run("pair", func(t *testing.T) {
		joinedHandOver(t, reserved, joinedCase{`"142/2026/NĐ-CP"`, []string{`"type":"document","key":"vn:chinhphu:218030","change":"removed","cause":"membership"`, `"type":"document","key":"vn:vbpl:66518","change":"added","cause":"membership"`}, []string{`"type":"document_key","key":"vn:vbpl:66518"`}})
	})
}
