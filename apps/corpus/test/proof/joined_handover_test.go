//go:build integration && faultinject

package proof

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/internal/corpusdb"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/releasechanges"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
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
	priorIdentity, err := os.ReadFile(joinedArtifact(t, h, "evidence", "identity.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(priorIdentity), `"type":"document","key":"vn:chinhphu:218030","number_norm":`) {
		t.Fatal("predecessor document is absent from identity")
	}
	h.gateway.server = base
	h.rel = rels[1]
	joinedScopeRun(t, h, tc.named)
	ctx := h.ctx
	previous := rels[0]
	buildPath := joinedArtifact(t, h, "build", "build.json")
	changesPath := joinedArtifact(t, h, "evidence", "changes.jsonl")
	data, err := os.ReadFile(buildPath)
	if err != nil {
		t.Fatal(err)
	}
	var record build.BuildRecord
	if err = json.Unmarshal(data, &record); err != nil {
		t.Fatal(err)
	}
	var builderURL string
	for _, v := range h.extra {
		if strings.HasPrefix(v, "CORPUS_BUILDER_DATABASE_URL=") {
			builderURL = strings.TrimPrefix(v, "CORPUS_BUILDER_DATABASE_URL=")
		}
	}
	admin, err := pgx.Connect(ctx, builderURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(context.Background()) }()
	if !testpg.DropCorpusDatabase(t, admin, "corpus_vn_"+h.rel, "vn/"+h.rel) {
		t.Fatal("drop built database")
	}
	h.command("eval", "vn", h.rel, "--out", filepath.Join(h.root, "restored-eval"))
	cfg, err := pgxpool.ParseConfig(builderURL)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = "corpus_vn_" + h.rel
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var markerJSON string
	if err = pool.QueryRow(ctx, `SELECT shobj_description(oid, 'pg_database') FROM pg_database WHERE datname=current_database()`).Scan(&markerJSON); err != nil {
		t.Fatal(err)
	}
	var marker struct {
		Instance string `json:"instance"`
	}
	if err = json.Unmarshal([]byte(markerJSON), &marker); err != nil || marker.Instance != "restored" {
		t.Fatalf("database marker %s: %v", markerJSON, err)
	}
	var storedRows []releasechanges.Row
	stored, err := corpusdb.ReadReleaseChanges(ctx, pool, corpusdb.ReleaseChangeLimits(), func(row releasechanges.Row) error { storedRows = append(storedRows, row); return nil })
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(changesPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	hasher, err := releasechanges.NewHasher(stored.Header)
	if err != nil {
		t.Fatal(err)
	}
	var sidecarRows []releasechanges.Row
	if err = releasechange.ProjectStream(file, func(row releasechanges.Row) error { sidecarRows = append(sidecarRows, row); return hasher.Add(row) }); err != nil {
		t.Fatal(err)
	}
	if stored.Digest != hasher.Sum() || stored.Digest != record.ChangesProjection.SHA256 || stored.Header.Version != record.ChangesProjection.Version || !maps.Equal(stored.Counts, hasher.Counts()) || !maps.Equal(stored.Counts, record.ChangesCounts) || !reflect.DeepEqual(storedRows, sidecarRows) {
		t.Fatalf("projection mismatch stored=%+v sidecar=%s build=%+v", stored, hasher.Sum(), record.ChangesProjection)
	}
	if stored.Header.Predecessor == nil || *stored.Header.Predecessor != previous {
		t.Fatalf("wrong predecessor: %+v", stored.Header)
	}
	root, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "deploy", "github"))
	if err != nil {
		t.Fatal(err)
	}
	script := `import json, sys
sys.path.insert(0, sys.argv[1])
from corpus_projection import project
with open(sys.argv[2], 'rb') as f:
 p = project(f, 'vn')
print(json.dumps({'digest': p.digest, 'counts': p.counts}))`
	out, err := exec.CommandContext(ctx, "python3", "-I", "-c", script, root, changesPath).CombinedOutput()
	if err != nil {
		t.Fatalf("python projection: %v: %s", err, out)
	}
	var python struct {
		Digest string         `json:"digest"`
		Counts map[string]int `json:"counts"`
	}
	if err = json.Unmarshal(out, &python); err != nil || python.Digest != stored.Digest || !maps.Equal(python.Counts, stored.Counts) {
		t.Fatalf("python projection: %s: %v", out, err)
	}
	if stored.Counts["document_key"] != tc.keyCount {
		t.Fatalf("document_key count=%d, want %d", stored.Counts["document_key"], tc.keyCount)
	}
	for _, row := range storedRows {
		if row.Kind == "document_key" && (row.Key == nil || *row.Key != "vn:vbpl:66518" || row.Key2 == nil || *row.Key2 != "vn:chinhphu:218030") {
			t.Fatalf("wrong hand-over row: %+v", row)
		}
	}
	data, err = os.ReadFile(joinedArtifact(t, h, "evidence", "changes.jsonl"))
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
	keyCount     int
}

func TestProof_JoinedProjectionHandOver(t *testing.T) {
	proofBudget(t, true)
	reserved := testpg.Release(t)
	t.Run("pair", func(t *testing.T) {
		joinedHandOver(t, reserved, joinedCase{`"142/2026/NĐ-CP", "143/2026/NĐ-CP"`, []string{`"type":"document_key","key":"vn:vbpl:66518","before":"vn:chinhphu:218030"`}, []string{`"type":"document","key":"vn:chinhphu:218030"`, `"type":"document","key":"vn:vbpl:66518"`}, 1})
	})
}

func TestProof_JoinedProjectionWithoutHandOver(t *testing.T) {
	proofBudget(t, true)
	reserved := testpg.Release(t)
	t.Run("pair", func(t *testing.T) {
		joinedHandOver(t, reserved, joinedCase{`"142/2026/NĐ-CP"`, []string{`"type":"document","key":"vn:chinhphu:218030","change":"removed","cause":"membership"`, `"type":"document","key":"vn:vbpl:66518","change":"added","cause":"membership"`}, []string{`"type":"document_key","key":"vn:vbpl:66518"`}, 0})
	})
}
