//go:build integration

package build

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

type restoredEvalDatabase struct {
	t            *testing.T
	buildDB      *pgx.Conn
	tamper       func(context.Context, *pgx.Conn) error
	restoreCount *int
}

func (d restoredEvalDatabase) Build(ctx context.Context, req DatabaseRequest, load func(context.Context, *pgx.Conn) error) error {
	return dumpingDatabase{conn: d.buildDB}.Build(ctx, req, load)
}

func (d restoredEvalDatabase) Evaluate(ctx context.Context, req EvaluationRequest) (EvaluationResult, error) {
	if d.restoreCount != nil {
		*d.restoreCount++
	}
	restored := frameworkDB(d.t)
	restoreDump(d.t, req.DumpPath, restored)
	if d.tamper != nil {
		if err := d.tamper(ctx, restored); err != nil {
			return EvaluationResult{}, err
		}
	}
	if req.InspectRestored != nil {
		if err := req.InspectRestored(ctx, restored); err != nil {
			return EvaluationResult{}, err
		}
	}
	return EvaluationResult{
		Restored:              true,
		RetrievalRecipeStatus: "placeholder",
		CaseSets:              map[string]CaseSetMetrics{},
		Cases:                 []CaseResult{},
		Gaps:                  []GapTotal{},
	}, nil
}

func setupAllThreeKindsRun(t *testing.T, staleOnly bool) (typedRelateEnv, string) {
	t.Helper()
	parent := "CIS"
	cisSHA := syntheticControlHash(t, "ciscontrols", "v8.1", "CIS-1", "control", &parent, []string{"CIS"}, 2, "Our CIS 1 title")
	lawQuote := "synthetic verified Vietnamese law quote"
	target := defaultLawTarget("vn:vbpl:1", "dieu-5", "Prefix "+lawQuote+" suffix.")
	staleTarget := defaultLawTarget("vn:vbpl:2", "dieu-1", "Prefix stale target quote suffix.")
	staleTarget.Document.BaselineServed = true

	knowledgeYAML := syntheticKnowledgeEntryYAML("law-link-stale", "vn:vbpl:2", "dieu-1", "ciscontrols", "v8.1", "CIS-1", "stale target quote", cisSHA, staleTarget)
	lawTargets := []lawinput.ProjectedTarget{staleTarget}
	if !staleOnly {
		knowledgeYAML = syntheticKnowledgeEntryYAML("law-link-1", "vn:vbpl:1", "dieu-5", "ciscontrols", "v8.1", "CIS-1", lawQuote, cisSHA, target) + knowledgeYAML
		lawTargets = []lawinput.ProjectedTarget{target, staleTarget}
	}

	env := setupTypedRelateEnv(t, typedRelateConfig{
		reviewedEdges: `{"from":{"code":"ciscontrols","version":"v8.1","citation":"CIS-1"},"to":{"code":"iso27001","version":"2022","citation":"A.5.2"},"relation":"equivalent","source":"cis-v8.1-mappings"}` + "\n",
		knowledgeYAML: knowledgeYAML,
		lawTargets:    lawTargets,
	})
	env.opts.projectDownstream = nil
	env.opts.inspectRestored = nil

	ctx := context.Background()
	conn := frameworkDB(t)
	db := restoredEvalDatabase{t: t, buildDB: conn}
	request := DatabaseRequest{WorkDir: env.work, Rel: "20990101", RunID: "invented"}
	require.NoError(t, os.MkdirAll(env.base, 0700))
	for _, step := range []string{"snapshot", "parse", "relate", "chunk", "embed", "build"} {
		require.NoError(t, runStep(ctx, env.base, step, request, env.source, &bytes.Buffer{}, fakeEmbedder{}, db, env.opts), step)
	}
	return env, lawQuote
}

func runEvaluateWithTamper(t *testing.T, env typedRelateEnv, tamper func(context.Context, *pgx.Conn) error) error {
	t.Helper()
	return runEvaluateWithCount(t, env, tamper, nil)
}

func runEvaluateWithCount(t *testing.T, env typedRelateEnv, tamper func(context.Context, *pgx.Conn) error, count *int) error {
	t.Helper()
	db := restoredEvalDatabase{t: t, tamper: tamper, restoreCount: count}
	request := DatabaseRequest{WorkDir: env.work, Rel: "20990101", RunID: "invented-eval"}
	opts := env.opts
	opts.state = &runState{}
	return runStep(context.Background(), env.base, "evaluate", request, env.source, &bytes.Buffer{}, fakeEmbedder{}, db, opts)
}

func resealStepManifest(t *testing.T, stepDir string) {
	t.Helper()
	manifestPath := filepath.Join(stepDir, "manifest.json")
	m := readRows[manifest](t, manifestPath)[0]
	outputs, err := outputHashes(stepDir)
	require.NoError(t, err)
	m.Outputs = outputs
	raw, err := json.Marshal(m)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(manifestPath, append(raw, '\n'), 0600))
}

func TestEvaluate_RestoredEdgesPassAndDeterminism(t *testing.T) {
	env, _ := setupAllThreeKindsRun(t, false)
	require.NoError(t, runEvaluateWithTamper(t, env, nil))

	evalDir := filepath.Join(env.base, "evaluate")
	buildDir := filepath.Join(env.base, "build")

	buildID, err := os.ReadFile(filepath.Join(buildDir, "identity.jsonl"))
	require.NoError(t, err)
	evalID, err := os.ReadFile(filepath.Join(evalDir, "identity.jsonl"))
	require.NoError(t, err)
	require.Equal(t, buildID, evalID)

	buildCh, err := os.ReadFile(filepath.Join(buildDir, "changes.jsonl"))
	require.NoError(t, err)
	evalCh, err := os.ReadFile(filepath.Join(evalDir, "changes.jsonl"))
	require.NoError(t, err)
	require.Equal(t, buildCh, evalCh)

	evalManifest := readRows[manifest](t, filepath.Join(evalDir, "manifest.json"))[0]
	require.Equal(t, 2, evalManifest.Recipe.Version)
	require.Equal(t, digest(evalID), evalManifest.Outputs["identity.jsonl"])
	require.Equal(t, digest(evalCh), evalManifest.Outputs["changes.jsonl"])
	require.Contains(t, evalManifest.Outputs, "report.json")

	reports := readRows[EvaluationReport](t, filepath.Join(evalDir, "report.json"))
	require.Len(t, reports, 1)
	r := reports[0]
	require.Equal(t, RestoredEdgesResult{EdgeCount: 5, EvidenceCount: 2, LawBasisCount: 1, Pass: true}, r.RestoredEdges)
	require.Equal(t, DownstreamCheckResult{
		Version:        1,
		IdentitySHA256: digest(evalID),
		ChangesSHA256:  digest(evalCh),
		Previous:       nil,
		Pass:           true,
	}, r.Downstream)
}

func TestEvaluate_UnusedLawBasisPassesPostgreSQL(t *testing.T) {
	env, _ := setupAllThreeKindsRun(t, true)
	require.NoError(t, runEvaluateWithTamper(t, env, nil))

	evalDir := filepath.Join(env.base, "evaluate")
	evalID, err := os.ReadFile(filepath.Join(evalDir, "identity.jsonl"))
	require.NoError(t, err)
	require.Contains(t, string(evalID), `"law_basis":{}`)

	reports := readRows[EvaluationReport](t, filepath.Join(evalDir, "report.json"))
	require.Len(t, reports, 1)
	require.Equal(t, RestoredEdgesResult{EdgeCount: 4, EvidenceCount: 1, LawBasisCount: 1, Pass: true}, reports[0].RestoredEdges)
	require.True(t, reports[0].Downstream.Pass)
}

func TestEvaluate_RestoredEdgesRefusalsPostgreSQL(t *testing.T) {
	t.Run("extra edge row", func(t *testing.T) {
		env, quote := setupAllThreeKindsRun(t, false)
		err := runEvaluateWithTamper(t, env, func(ctx context.Context, conn *pgx.Conn) error {
			var nistID int64
			if err := conn.QueryRow(ctx, `SELECT id FROM framework_version WHERE framework_code='nist80053' AND version='r5'`).Scan(&nistID); err != nil {
				return err
			}
			_, err := conn.Exec(ctx, `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved) VALUES(99,'within_version','nist80053','r5','AC-2','nist80053','r5','AC-1','related','nist-oscal',$1,$1,true)`, nistID)
			return err
		})
		require.ErrorContains(t, err, "restored edges extra key")
		require.NotContains(t, err.Error(), quote)
		require.NotContains(t, err.Error(), "AC-2")
		require.NoDirExists(t, filepath.Join(env.base, "evaluate"))
	})

	t.Run("removed edge row", func(t *testing.T) {
		env, quote := setupAllThreeKindsRun(t, false)
		err := runEvaluateWithTamper(t, env, func(ctx context.Context, conn *pgx.Conn) error {
			_, err := conn.Exec(ctx, `DELETE FROM control_mapping WHERE id = 5`)
			return err
		})
		require.ErrorContains(t, err, "restored edges missing key")
		require.NotContains(t, err.Error(), quote)
		require.NoDirExists(t, filepath.Join(env.base, "evaluate"))
	})

	t.Run("changed admission marker", func(t *testing.T) {
		env, quote := setupAllThreeKindsRun(t, false)
		edgesPath := filepath.Join(env.base, "relate", "edges.jsonl")
		raw, err := os.ReadFile(edgesPath)
		require.NoError(t, err)
		mutated := strings.Replace(string(raw), `"source":"nist-oscal","resolved":true,"admission":"direct"`, `"source":"nist-oscal","resolved":true,"admission":"reviewed_key"`, 1)
		require.NotEqual(t, string(raw), mutated)
		require.NoError(t, os.WriteFile(edgesPath, []byte(mutated), 0600))
		resealStepManifest(t, filepath.Join(env.base, "relate"))
		err = runEvaluateWithTamper(t, env, nil)
		require.ErrorContains(t, err, "relate artifact admission mismatch")
		require.NotContains(t, err.Error(), quote)
		require.NoDirExists(t, filepath.Join(env.base, "evaluate"))
	})

	t.Run("changed resolved flag", func(t *testing.T) {
		env, quote := setupAllThreeKindsRun(t, false)
		err := runEvaluateWithTamper(t, env, func(ctx context.Context, conn *pgx.Conn) error {
			_, err := conn.Exec(ctx, `UPDATE control_mapping SET resolved = false, to_version_id = NULL WHERE id = 4`)
			return err
		})
		require.ErrorContains(t, err, "restored edge resolved mismatch")
		require.NotContains(t, err.Error(), quote)
		require.NoDirExists(t, filepath.Join(env.base, "evaluate"))
	})

	t.Run("wiped from_version_id on unresolved edge", func(t *testing.T) {
		env, quote := setupAllThreeKindsRun(t, false)
		err := runEvaluateWithTamper(t, env, func(ctx context.Context, conn *pgx.Conn) error {
			_, err := conn.Exec(ctx, `UPDATE control_mapping SET from_version_id = NULL WHERE id = 5`)
			return err
		})
		require.ErrorContains(t, err, "restored edge version reference mismatch")
		require.NotContains(t, err.Error(), quote)
		require.NoDirExists(t, filepath.Join(env.base, "evaluate"))
	})

	t.Run("changed evidence value", func(t *testing.T) {
		env, quote := setupAllThreeKindsRun(t, false)
		err := runEvaluateWithTamper(t, env, func(ctx context.Context, conn *pgx.Conn) error {
			_, err := conn.Exec(ctx, `UPDATE mapping_evidence SET evidence = 'tampered note value' WHERE mapping_id = 3`)
			return err
		})
		require.ErrorContains(t, err, "restored evidence value mismatch")
		require.NotContains(t, err.Error(), "tampered note value")
		require.NotContains(t, err.Error(), quote)
		require.NoDirExists(t, filepath.Join(env.base, "evaluate"))
	})

	t.Run("changed dependency set", func(t *testing.T) {
		env, quote := setupAllThreeKindsRun(t, false)
		err := runEvaluateWithTamper(t, env, func(ctx context.Context, conn *pgx.Conn) error {
			var cisID, isoID int64
			if err := conn.QueryRow(ctx, `SELECT id FROM framework_version WHERE framework_code='ciscontrols' AND version='v8.1'`).Scan(&cisID); err != nil {
				return err
			}
			if err := conn.QueryRow(ctx, `SELECT id FROM framework_version WHERE framework_code='iso27001' AND version='2022'`).Scan(&isoID); err != nil {
				return err
			}
			deps := []int64{cisID, isoID}
			if cisID > isoID {
				deps = []int64{isoID, cisID}
			}
			_, err := conn.Exec(ctx, `UPDATE mapping_evidence SET licensed_version_ids = $1 WHERE mapping_id = 3`, deps)
			return err
		})
		require.ErrorContains(t, err, "restored evidence dependency mismatch")
		require.NotContains(t, err.Error(), quote)
		require.NoDirExists(t, filepath.Join(env.base, "evaluate"))
	})

	t.Run("evidence inserted on edge without evidence", func(t *testing.T) {
		env, quote := setupAllThreeKindsRun(t, false)
		secret := "SECRET_UNEXPECTED_EVIDENCE_77"
		err := runEvaluateWithTamper(t, env, func(ctx context.Context, conn *pgx.Conn) error {
			_, err := conn.Exec(ctx, `INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids) VALUES(4,'within_version',$1,'{}')`, secret)
			return err
		})
		require.ErrorContains(t, err, "restored evidence unexpected row")
		require.NotContains(t, err.Error(), secret)
		require.NotContains(t, err.Error(), quote)
		require.NoDirExists(t, filepath.Join(env.base, "evaluate"))
	})

	t.Run("evidence deleted from non-law edge", func(t *testing.T) {
		env, quote := setupAllThreeKindsRun(t, false)
		err := runEvaluateWithTamper(t, env, func(ctx context.Context, conn *pgx.Conn) error {
			_, err := conn.Exec(ctx, `DELETE FROM mapping_evidence WHERE mapping_id = 3`)
			return err
		})
		require.ErrorContains(t, err, "restored evidence missing row")
		require.NotContains(t, err.Error(), quote)
		require.NoDirExists(t, filepath.Join(env.base, "evaluate"))
	})

	t.Run("missing evidence row on law edge", func(t *testing.T) {
		env, quote := setupAllThreeKindsRun(t, false)
		err := runEvaluateWithTamper(t, env, func(ctx context.Context, conn *pgx.Conn) error {
			_, err := conn.Exec(ctx, `DELETE FROM mapping_evidence WHERE mapping_id = 2`)
			return err
		})
		require.ErrorContains(t, err, "restored control_law edge missing evidence")
		require.NotContains(t, err.Error(), quote)
		require.NoDirExists(t, filepath.Join(env.base, "evaluate"))
	})

	t.Run("missing mapping_law_basis row", func(t *testing.T) {
		env, _ := setupAllThreeKindsRun(t, true)
		err := runEvaluateWithTamper(t, env, func(ctx context.Context, conn *pgx.Conn) error {
			_, err := conn.Exec(ctx, `DELETE FROM mapping_law_basis WHERE country = 'vn'`)
			return err
		})
		require.ErrorContains(t, err, "restored mapping_law_basis missing row")
		require.NotContains(t, err.Error(), "vn")
		require.NotContains(t, err.Error(), "20990101")
		require.NoDirExists(t, filepath.Join(env.base, "evaluate"))
	})

	t.Run("wrong mapping_law_basis release", func(t *testing.T) {
		env, _ := setupAllThreeKindsRun(t, false)
		err := runEvaluateWithTamper(t, env, func(ctx context.Context, conn *pgx.Conn) error {
			_, err := conn.Exec(ctx, `UPDATE mapping_law_basis SET rel = '20990102' WHERE country = 'vn'`)
			return err
		})
		require.ErrorContains(t, err, "restored mapping_law_basis release mismatch")
		require.NotContains(t, err.Error(), "vn")
		require.NotContains(t, err.Error(), "20990102")
		require.NotContains(t, err.Error(), "20990101")
		require.NoDirExists(t, filepath.Join(env.base, "evaluate"))
	})

	t.Run("extra mapping_law_basis row", func(t *testing.T) {
		env, _ := setupAllThreeKindsRun(t, false)
		err := runEvaluateWithTamper(t, env, func(ctx context.Context, conn *pgx.Conn) error {
			_, err := conn.Exec(ctx, `INSERT INTO mapping_law_basis(country, rel) VALUES('th', '20990102')`)
			return err
		})
		require.ErrorContains(t, err, "restored mapping_law_basis extra row")
		require.NotContains(t, err.Error(), "th")
		require.NotContains(t, err.Error(), "20990102")
		require.NoDirExists(t, filepath.Join(env.base, "evaluate"))
	})
}
