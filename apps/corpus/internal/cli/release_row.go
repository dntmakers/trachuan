package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/config"
	"danny.vn/trachuan/apps/corpus/internal/evaluation"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func runReleaseRow(ctx context.Context, args []string, _ io.Writer, stderr io.Writer) int {
	return runReleaseRowWith(ctx, args, stderr, func(ctx context.Context, cc, rel string) ([]byte, error) {
		cfg, err := config.Load(os.Getenv)
		if err != nil {
			return nil, fmt.Errorf("load configuration: %w", err)
		}
		return readReleaseRow(ctx, cc, rel, os.Getenv("CORPUS_BUILDER_DATABASE_URL"), cfg.DatabaseURL, artifact.Store{Root: cfg.Artifacts})
	})
}

func runReleaseRowWith(ctx context.Context, args []string, stderr io.Writer, load func(context.Context, string, string) ([]byte, error)) int {
	fail := func(code int, err error) int { _, _ = fmt.Fprintln(stderr, err); return code }
	if len(args) < 2 {
		return fail(2, fmt.Errorf("usage: corpus release-row <cc> <rel> --out FILE"))
	}
	if _, err := build.DatabaseName(args[0], args[1]); err != nil {
		return fail(2, err)
	}
	opts, err := options(args[2:], map[string]bool{"--out": true})
	if err != nil {
		return fail(2, err)
	}
	if opts["--out"] == "" {
		return fail(2, fmt.Errorf("--out FILE is required"))
	}
	data, err := load(ctx, args[0], args[1])
	if err != nil {
		return fail(1, err)
	}
	file, err := os.OpenFile(opts["--out"], os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fail(1, fmt.Errorf("create release row output: %w", err))
	}
	_, writeErr := file.Write(append(data, '\n'))
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(opts["--out"])
		if writeErr != nil {
			return fail(1, fmt.Errorf("write release row: %w", writeErr))
		}
		return fail(1, fmt.Errorf("close release row: %w", closeErr))
	}
	return 0
}

func releaseRowPoolConfig(url, database string) (*pgxpool.Config, error) {
	if url == "" {
		return nil, fmt.Errorf("release-row requires CORPUS_BUILDER_DATABASE_URL and CORPUS_DATABASE_URL")
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("invalid release-row database configuration")
	}
	if database != "" {
		cfg.ConnConfig.Database = database
	}
	cfg.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	return cfg, nil
}

func readReleaseRow(ctx context.Context, cc, rel, builderURL, workshopURL string, artifacts artifact.Store) ([]byte, error) {
	name, err := build.DatabaseName(cc, rel)
	if err != nil {
		return nil, err
	}
	cfg, err := releaseRowPoolConfig(builderURL, name)
	if err != nil {
		return nil, err
	}
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open release metadata failed")
	}
	defer db.Close()
	var raw []byte
	if err = db.QueryRow(ctx, `SELECT to_jsonb(r) - 'singleton' FROM release r WHERE singleton`).Scan(&raw); err != nil {
		return nil, fmt.Errorf("read release metadata failed")
	}
	row := map[string]json.RawMessage{}
	if err = json.Unmarshal(raw, &row); err != nil {
		return nil, fmt.Errorf("decode release metadata: %w", err)
	}
	var rowCC, rowRel string
	if json.Unmarshal(row["country"], &rowCC) != nil || json.Unmarshal(row["rel"], &rowRel) != nil || rowCC != cc || rowRel != rel {
		return nil, fmt.Errorf("release metadata identity mismatch")
	}
	extensions := map[string]string{}
	rows, err := db.Query(ctx, `SELECT extname, extversion FROM pg_extension WHERE extname <> 'plpgsql' ORDER BY extname`)
	if err != nil {
		return nil, fmt.Errorf("read release extensions failed")
	}
	defer rows.Close()
	for rows.Next() {
		var extension, version string
		if err = rows.Scan(&extension, &version); err != nil {
			return nil, fmt.Errorf("decode release extension: %w", err)
		}
		extensions[extension] = version
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("read release extensions failed")
	}
	inputs, err := releaseRecipeHashInputs(row)
	if err != nil {
		return nil, err
	}
	summary, err := readReleaseRun(ctx, cc, rel, workshopURL, row, artifacts)
	if err != nil {
		return nil, err
	}
	for key, value := range map[string]any{"extensions": extensions, "run": summary, "recipe_hash_inputs": inputs} {
		row[key], err = json.Marshal(value)
		if err != nil {
			return nil, fmt.Errorf("encode release %s: %w", key, err)
		}
	}
	data, err := json.Marshal(row)
	if err != nil {
		return nil, fmt.Errorf("encode release row: %w", err)
	}
	return data, nil
}

func releaseRecipeHashInputs(row map[string]json.RawMessage) (map[string]string, error) {
	var dense retrieval.DenseRecipe
	var lex lexical.Recipe
	var recipe retrieval.Recipe
	for _, field := range []struct {
		key string
		out any
	}{{"dense_recipe", &dense}, {"lexical_recipe", &lex}, {"retrieval_recipe", &recipe}} {
		if err := json.Unmarshal(row[field.key], field.out); err != nil {
			return nil, fmt.Errorf("decode %s: %w", field.key, err)
		}
	}
	inputs := map[string]string{"chunk": string(row["chunk_recipe"])}
	for key, encode := range map[string]func() ([]byte, error){"query": dense.Query.CompactJSON, "document": dense.Document.CompactJSON, "lexical": lex.JSON, "retrieval": recipe.JSON} {
		data, err := encode()
		if err != nil {
			return nil, fmt.Errorf("encode %s hash input: %w", key, err)
		}
		inputs[key] = string(data)
	}
	return inputs, nil
}

type releaseRun struct {
	ID                  int64  `json:"id"`
	Complete            bool   `json:"complete"`
	ExpectedItems       int64  `json:"expected_items"`
	IncompleteItems     int64  `json:"incomplete_items"`
	UnacceptedGaps      int64  `json:"unaccepted_gaps"`
	BuildArtifactSHA256 string `json:"build_artifact_sha256"`

	EvalReportSHA256        string           `json:"eval_report_sha256,omitempty"`
	PreviousReportSHA256    string           `json:"previous_report_sha256,omitempty"`
	FindingsSHA256          string           `json:"findings_sha256,omitempty"`
	IdentitySHA256          string           `json:"identity_sha256,omitempty"`
	ChangesSHA256           string           `json:"changes_sha256,omitempty"`
	GapPolicy               *stage.GapPolicy `json:"gap_policy,omitempty"`
	EffectiveUnacceptedGaps *int64           `json:"effective_unaccepted_gaps,omitempty"`
	StageGapsSHA256         string           `json:"stage_gaps_sha256,omitempty"`
}

type releaseItem struct {
	Stage, State string
	Key          string `json:"item_key"`
	InputHash    string `json:"input_hash"`
	RecipeHash   string `json:"recipe_hash"`
	ArtifactHash string `json:"artifact_sha256"`
	Path         string `json:"path"`
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func applyReleaseDecision(summary *releaseRun, cc, rel string, rawSnapshot json.RawMessage, items []releaseItem, artifacts artifact.Store) (bool, error) {
	var snapshot stage.Snapshot
	if err := json.Unmarshal(rawSnapshot, &snapshot); err != nil {
		return false, fmt.Errorf("decode release run snapshot: %w", err)
	}
	if err := releasechange.RefuseUnsupportedGapPolicy(snapshot.GapPolicy, 0); err != nil {
		return false, err
	}
	if err := stage.RequireDecision(cc, rel, snapshot); err != nil {
		return false, err
	}
	evidenceByItem := make(map[int][]string)
	for i, item := range items {
		if item.Stage != stage.EvidenceStage || item.State != "done" {
			continue
		}
		digests, err := evidenceDigests(artifacts.Abs(item.Path), item.ArtifactHash)
		if err != nil {
			return false, err
		}
		evidenceByItem[i] = digests
	}
	decision := snapshot.PreviousReport
	if decision == nil {
		return true, nil
	}
	if !decision.None() && !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(decision.SHA256) {
		return false, fmt.Errorf("invalid previous report decision")
	}
	key := cc + "/" + rel
	evidenceDone, reportFound := false, false
	for i, item := range items {
		if item.Key != key || item.State != "done" {
			continue
		}
		switch item.Stage {
		case stage.EvidenceStage:
			digests := evidenceByItem[i]
			summary.FindingsSHA256, summary.IdentitySHA256, summary.ChangesSHA256 = digests[0], digests[1], digests[2]
			evidenceDone = true
		case "eval":
			dir := artifacts.Abs(item.Path)
			manifest, err := artifact.VerifyFiles(dir, "report.json")
			if err != nil {
				return false, fmt.Errorf("evaluation artifact failed verification: %w", err)
			}
			if manifest != item.ArtifactHash {
				return false, fmt.Errorf("evaluation artifact failed verification: manifest %s, recorded %s", manifest, item.ArtifactHash)
			}
			data, err := os.ReadFile(filepath.Join(dir, "report.json"))
			if err != nil {
				return false, fmt.Errorf("read evaluation report: %w", err)
			}
			if _, err = evaluation.DecodeReport(data); err != nil {
				return false, fmt.Errorf("evaluation report: %w", err)
			}
			summary.EvalReportSHA256 = sha256Hex(data)
			reportFound = true
		}
	}
	if !reportFound {
		return false, fmt.Errorf("release run has no done evaluation")
	}
	if !evidenceDone {
		return false, fmt.Errorf("release run has no done evidence")
	}
	summary.PreviousReportSHA256 = decision.SHA256
	return true, nil
}

func readReleaseRun(ctx context.Context, cc, rel, url string, row map[string]json.RawMessage, artifacts artifact.Store) (releaseRun, error) {
	cfg, err := releaseRowPoolConfig(url, "")
	if err != nil {
		return releaseRun{}, err
	}
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return releaseRun{}, fmt.Errorf("open release workshop failed")
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return releaseRun{}, fmt.Errorf("open release run snapshot failed")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := store.New(tx)
	run, err := q.GetRun(ctx, store.GetRunParams{Country: cc, Rel: rel})
	if err != nil {
		return releaseRun{}, fmt.Errorf("read release run failed")
	}
	summary := releaseRun{ID: run.ID, Complete: run.State == "evaluated" || run.State == "released"}
	counts, err := q.ListRunItemCounts(ctx, run.ID)
	if err != nil {
		return releaseRun{}, fmt.Errorf("read release item counts failed")
	}
	for _, count := range counts {
		summary.ExpectedItems += count.Count
		if count.State != "done" && count.State != "gap" {
			summary.IncompleteItems += count.Count
		}
	}
	gaps, err := q.ListRunGaps(ctx, store.ListRunGapsParams{Country: cc, Rel: rel})
	if err != nil {
		return releaseRun{}, fmt.Errorf("read release gaps failed")
	}
	gapItems := map[string]bool{}
	for _, gap := range gaps {
		gapItems[gap.Stage+"\x00"+gap.ItemKey] = true
		if gap.AcceptedAt == nil {
			summary.UnacceptedGaps++
		}
	}
	raw, err := q.GetBuildInventory(ctx, run.ID)
	if err != nil {
		return releaseRun{}, fmt.Errorf("read release build inventory failed")
	}
	var inventory struct {
		Items []releaseItem `json:"items"`
	}
	if err = json.Unmarshal(raw, &inventory); err != nil {
		return releaseRun{}, fmt.Errorf("decode release inventory: %w", err)
	}
	var inputHash, recipeHash string
	if json.Unmarshal(row["build_input_hash"], &inputHash) != nil || json.Unmarshal(row["build_recipe_hash"], &recipeHash) != nil {
		return releaseRun{}, fmt.Errorf("invalid release build hashes")
	}
	for _, item := range inventory.Items {
		if item.State == "gap" && !gapItems[item.Stage+"\x00"+item.Key] {
			summary.Complete = false
		}
		if item.Stage == "build" && item.Key == cc+"/"+rel && item.State == "done" && item.InputHash == inputHash && item.RecipeHash == recipeHash {
			summary.BuildArtifactSHA256 = item.ArtifactHash
		}
	}
	if summary.BuildArtifactSHA256 == "" {
		return releaseRun{}, fmt.Errorf("release does not match the run's done build")
	}
	var snapshot stage.Snapshot
	if err = json.Unmarshal(run.Snapshot, &snapshot); err != nil {
		return releaseRun{}, fmt.Errorf("decode release run snapshot: %w", err)
	}
	if snapshot.GapPolicy != nil {
		digest, verifyErr := verifyReleaseGapInventory(artifacts, inventory.Items, gaps, cc+"/"+rel, summary.BuildArtifactSHA256, snapshot.GapPolicy, snapshot.Recipes)
		if verifyErr != nil {
			return releaseRun{}, verifyErr
		}
		effective, countErr := releaseEffectiveGaps(gaps, snapshot.GapPolicy)
		if countErr != nil {
			return releaseRun{}, countErr
		}
		summary.GapPolicy = snapshot.GapPolicy
		summary.StageGapsSHA256 = digest
		summary.EffectiveUnacceptedGaps = &effective
	}
	evidenceDone, err := applyReleaseDecision(&summary, cc, rel, run.Snapshot, inventory.Items, artifacts)
	if err != nil {
		return releaseRun{}, err
	}
	unaccepted := summary.UnacceptedGaps
	if summary.EffectiveUnacceptedGaps != nil {
		unaccepted = *summary.EffectiveUnacceptedGaps
	}
	summary.Complete = summary.Complete && evidenceDone && summary.ExpectedItems > 0 && summary.IncompleteItems == 0 && unaccepted == 0
	return summary, nil
}

var evidenceNames = []string{"findings.json", "identity.jsonl", "changes.jsonl"}

func evidenceDigests(dir, recorded string) ([]string, error) {
	manifest, err := artifact.VerifyFiles(dir, evidenceNames...)
	if err != nil {
		return nil, fmt.Errorf("evidence artifact failed verification: %w", err)
	}
	if manifest != recorded {
		return nil, fmt.Errorf("evidence artifact failed verification: manifest %s, recorded %s", manifest, recorded)
	}
	data, err := os.ReadFile(filepath.Join(dir, "MANIFEST.sha256"))
	if err != nil {
		return nil, fmt.Errorf("read evidence manifest: %w", err)
	}
	digests := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		if len(line) > 66 && line[64:66] == "  " {
			digests[line[66:]] = line[:64]
		}
	}
	if err = checkReleaseEvidenceFindings(dir, digests["findings.json"]); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(evidenceNames))
	for _, name := range evidenceNames {
		out = append(out, digests[name])
	}
	return out, nil
}
