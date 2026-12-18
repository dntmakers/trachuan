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

	"danny.vn/trachuan/internal/frameworks/downstream"
	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/knowledge"
	"danny.vn/trachuan/internal/lawreview"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

type restoredEvidenceSnapshot struct {
	MappingID  int
	Kind       string
	Evidence   string
	Deps       []int64
	TextSource *string
}

func queryRestoredEvidence(ctx context.Context, conn *pgx.Conn) ([]restoredEvidenceSnapshot, error) {
	rows, err := conn.Query(ctx, `SELECT mapping_id,kind,evidence,licensed_version_ids,text_source FROM mapping_evidence ORDER BY mapping_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []restoredEvidenceSnapshot
	for rows.Next() {
		var r restoredEvidenceSnapshot
		if err = rows.Scan(&r.MappingID, &r.Kind, &r.Evidence, &r.Deps, &r.TextSource); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func requireNoCheckLinksTempDirs(t *testing.T, work string) {
	t.Helper()
	for _, dir := range []string{work, filepath.Join(work, "tmp")} {
		entries, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
		require.NoError(t, err, dir)
		for _, entry := range entries {
			require.False(t, strings.HasPrefix(entry.Name(), "check-links-"), "leftover check-links temp dir %s in %s", entry.Name(), dir)
		}
	}
}

func TestLawReviewProof_StaleAndAmbiguousEndToEnd(t *testing.T) {
	parent := "CIS"
	cisSHA := syntheticControlHash(t, "ciscontrols", "v8.1", "CIS-1", "control", &parent, []string{"CIS"}, 2, "Our CIS 1 title")
	ctx := context.Background()

	t.Run("stale and ambiguous review outcomes", func(t *testing.T) {
		appliedQuote := "synthetic verified applied law quote"

		appliedTarget := defaultLawTarget("vn:vbpl:1", "dieu-5", "Prefix "+appliedQuote+" suffix.")
		appliedTarget.Ancestors = []lawinput.ProjectedAncestor{
			{Anchor: "chuong-1", Heading: "Chapter One", Ambiguous: false},
		}

		baselineTarget := defaultLawTarget("vn:vbpl:2", "dieu-1", "Prefix baseline served quote suffix.")
		baselineTarget.Document.BaselineServed = true

		incompleteTarget := defaultLawTarget("vn:vbpl:3", "dieu-1", "Prefix incomplete doc quote suffix.")
		incompleteTarget.Document.BaselineServed = false
		incompleteTarget.Document.TextComplete = false

		reviewedAncestorTarget := defaultLawTarget("vn:vbpl:4", "dieu-5", "Prefix ancestor heading quote suffix.")
		reviewedAncestorTarget.Ancestors = []lawinput.ProjectedAncestor{
			{Anchor: "chuong-1", Heading: "Original Chapter Heading", Ambiguous: false},
		}
		servedAncestorTarget := reviewedAncestorTarget
		servedAncestorTarget.Ancestors = []lawinput.ProjectedAncestor{
			{Anchor: "chuong-1", Heading: "Changed Chapter Heading", Ambiguous: false},
		}

		ambigTargetLevel := defaultLawTarget("vn:vbpl:5", "dieu-5", "Prefix ambiguous target quote suffix.")
		ambigTargetLevel.TargetAmbiguous = true
		ambigTargetLevel.AnchorAmbiguous = true

		ambigAncestorLevel := defaultLawTarget("vn:vbpl:5", "dieu-5/khoan-2", "Prefix ambiguous ancestor quote suffix.")
		ambigAncestorLevel.Heading = ""
		ambigAncestorLevel.Ancestors = []lawinput.ProjectedAncestor{
			{Anchor: "dieu-5", Heading: "Article 5", Ambiguous: true},
		}
		ambigAncestorLevel.TargetAmbiguous = false
		ambigAncestorLevel.AnchorAmbiguous = true

		ambigOwnTextTarget := defaultLawTarget("vn:vbpl:6", "dieu-7", "Repeated duty.")
		ambigOwnTextTarget.Text = "Repeated duty. Repeated duty."
		ambigOwnTextTarget.OwnTextAmbiguous = true

		knowledgeYAML := strings.Join([]string{
			syntheticKnowledgeEntryYAML("law-01-applied", "vn:vbpl:1", "dieu-5", "ciscontrols", "v8.1", "CIS-1", appliedQuote, cisSHA, appliedTarget),
			syntheticKnowledgeEntryYAML("law-02-baseline", "vn:vbpl:2", "dieu-1", "ciscontrols", "v8.1", "CIS-1", "baseline served quote", cisSHA, baselineTarget),
			syntheticKnowledgeEntryYAML("law-03-incomplete", "vn:vbpl:3", "dieu-1", "ciscontrols", "v8.1", "CIS-1", "incomplete doc quote", cisSHA, incompleteTarget),
			syntheticKnowledgeEntryYAML("law-04-ancestor-heading", "vn:vbpl:4", "dieu-5", "ciscontrols", "v8.1", "CIS-1", "ancestor heading quote", cisSHA, reviewedAncestorTarget),
			syntheticKnowledgeEntryYAML("law-05-ambig-target", "vn:vbpl:5", "dieu-5", "ciscontrols", "v8.1", "CIS-1", "ambiguous target quote", cisSHA, ambigTargetLevel),
			syntheticKnowledgeEntryYAML("law-06-ambig-ancestor", "vn:vbpl:5", "dieu-5/khoan-2", "ciscontrols", "v8.1", "CIS-1", "ambiguous ancestor quote", cisSHA, ambigAncestorLevel),
			syntheticKnowledgeEntryYAML("law-07-ambig-own-text", "vn:vbpl:6", "dieu-7", "ciscontrols", "v8.1", "CIS-1", "Repeated duty.", cisSHA, ambigOwnTextTarget),
		}, "")

		env := setupTypedRelateEnv(t, typedRelateConfig{
			reviewedEdges: `{"from":{"code":"ciscontrols","version":"v8.1","citation":"CIS-1"},"to":{"code":"iso27001","version":"2022","citation":"A.5.2"},"relation":"equivalent","source":"cis-v8.1-mappings"}` + "\n",
			knowledgeYAML: knowledgeYAML,
			lawTargets: []lawinput.ProjectedTarget{
				appliedTarget,
				baselineTarget,
				incompleteTarget,
				servedAncestorTarget,
				ambigTargetLevel,
				ambigAncestorLevel,
				ambigOwnTextTarget,
			},
		})
		env.opts.projectDownstream = nil
		env.opts.inspectRestored = nil

		buildConn := frameworkDB(t)
		var restoredMappings []restoredMappingSnapshot
		var restoredEvidence []restoredEvidenceSnapshot
		var restoredGaps []restoredGapSnapshot
		db := restoredEvalDatabase{
			t:       t,
			buildDB: buildConn,
			tamper: func(ctx context.Context, restored *pgx.Conn) error {
				var err error
				if restoredMappings, err = queryRestoredMappings(ctx, restored); err != nil {
					return err
				}
				if restoredEvidence, err = queryRestoredEvidence(ctx, restored); err != nil {
					return err
				}
				restoredGaps, err = queryRestoredPublicGaps(ctx, restored)
				return err
			},
		}

		request := DatabaseRequest{WorkDir: env.work, Rel: "20990101", RunID: "law-review-proof"}
		require.NoError(t, os.MkdirAll(env.base, 0700))
		opts := env.opts
		opts.state = &runState{}
		for _, step := range []string{"snapshot", "parse", "relate", "chunk", "embed", "build", "evaluate"} {
			require.NoError(t, testRunStep(ctx, env.base, step, request, env.source, &bytes.Buffer{}, fakeEmbedder{}, db, opts), step)
		}

		var lawMappings []restoredMappingSnapshot
		for _, m := range restoredMappings {
			if m.Kind == "control_law" {
				lawMappings = append(lawMappings, m)
			}
		}
		require.Len(t, lawMappings, 1)
		require.Equal(t, "ciscontrols", lawMappings[0].FromCode)
		require.Equal(t, "v8.1", lawMappings[0].FromVer)
		require.Equal(t, "CIS-1", lawMappings[0].FromCit)
		require.NotNil(t, lawMappings[0].LawCountry)
		require.Equal(t, "vn", *lawMappings[0].LawCountry)
		require.NotNil(t, lawMappings[0].LawKey)
		require.Equal(t, "vn:vbpl:1", *lawMappings[0].LawKey)
		require.NotNil(t, lawMappings[0].LawAnchor)
		require.Equal(t, "dieu-5", *lawMappings[0].LawAnchor)
		require.Equal(t, "related", lawMappings[0].Relation)
		require.Equal(t, "reviewed-knowledge", lawMappings[0].Source)
		require.True(t, lawMappings[0].Resolved)

		var lawEvidence []restoredEvidenceSnapshot
		for _, e := range restoredEvidence {
			if e.Kind == "control_law" {
				lawEvidence = append(lawEvidence, e)
			}
		}
		require.Equal(t, []restoredEvidenceSnapshot{
			{MappingID: lawMappings[0].ID, Kind: "control_law", Evidence: appliedQuote, Deps: []int64{}, TextSource: nil},
		}, lawEvidence)

		require.Equal(t, []restoredGapSnapshot{
			{Kind: "knowledge_stale", Class: "public", Code: "ciscontrols", Version: "v8.1", Subject: "law-02-baseline", Detail: "1:2", Blocks: false},
			{Kind: "knowledge_stale", Class: "public", Code: "ciscontrols", Version: "v8.1", Subject: "law-03-incomplete", Detail: "1:2", Blocks: false},
			{Kind: "knowledge_stale", Class: "public", Code: "ciscontrols", Version: "v8.1", Subject: "law-04-ancestor-heading", Detail: "1:4", Blocks: false},
			{Kind: "knowledge_stale", Class: "public", Code: "ciscontrols", Version: "v8.1", Subject: "law-05-ambig-target", Detail: "1:3", Blocks: false},
			{Kind: "knowledge_stale", Class: "public", Code: "ciscontrols", Version: "v8.1", Subject: "law-06-ambig-ancestor", Detail: "1:3", Blocks: false},
			{Kind: "knowledge_stale", Class: "public", Code: "ciscontrols", Version: "v8.1", Subject: "law-07-ambig-own-text", Detail: "1:3", Blocks: false},
			{Kind: "mapping_dropped", Class: "public", Code: "nist80053", Version: "r5", Subject: "fw:nist80053:r5", Detail: "1", Blocks: false},
			{Kind: "mapping_unresolved", Class: "public", Code: "nist80053", Version: "r5", Subject: "AC-1", Detail: "1", Blocks: false},
		}, restoredGaps)

		wantRecords := []knowledge.Record{
			{ID: "law-01-applied", Kind: "control_law_link", TargetKey: "vn:vbpl:1", Outcome: knowledge.OutcomeApplied},
			{ID: "law-02-baseline", Kind: "control_law_link", TargetKey: "vn:vbpl:2", Outcome: knowledge.OutcomeStale, Reason: "2"},
			{ID: "law-03-incomplete", Kind: "control_law_link", TargetKey: "vn:vbpl:3", Outcome: knowledge.OutcomeStale, Reason: "2"},
			{ID: "law-04-ancestor-heading", Kind: "control_law_link", TargetKey: "vn:vbpl:4", Outcome: knowledge.OutcomeStale, Reason: "4"},
			{ID: "law-05-ambig-target", Kind: "control_law_link", TargetKey: "vn:vbpl:5", Outcome: knowledge.OutcomeStale, Reason: "3"},
			{ID: "law-06-ambig-ancestor", Kind: "control_law_link", TargetKey: "vn:vbpl:5", Outcome: knowledge.OutcomeStale, Reason: "3"},
			{ID: "law-07-ambig-own-text", Kind: "control_law_link", TargetKey: "vn:vbpl:6", Outcome: knowledge.OutcomeStale, Reason: "3"},
		}
		reportRaw, err := os.ReadFile(filepath.Join(env.base, "relate", "knowledge-report.json"))
		require.NoError(t, err)
		var gotReportRecords []knowledge.Record
		require.NoError(t, json.Unmarshal(reportRaw, &gotReportRecords))
		require.Equal(t, wantRecords, gotReportRecords)

		evalIdentityBytes, err := os.ReadFile(filepath.Join(env.base, "evaluate", "identity.jsonl"))
		require.NoError(t, err)
		identity, err := downstream.ReadIdentity(bytes.NewReader(evalIdentityBytes))
		require.NoError(t, err)
		require.Equal(t, map[string]string{"vn": "20990101"}, identity.Header.LawBasis)
		var identityLawEdges []downstream.EdgeRecord
		for _, edge := range identity.Edges {
			if edge.EdgeKind == downstream.EdgeControlLaw {
				identityLawEdges = append(identityLawEdges, edge)
			}
		}
		require.Equal(t, []downstream.EdgeRecord{
			{
				EdgeKind: downstream.EdgeControlLaw,
				From:     downstream.ControlKey{Code: "ciscontrols", Version: "v8.1", Citation: "CIS-1"},
				To:       downstream.EdgeTarget{Law: &downstream.LawKey{Country: "vn", Key: "vn:vbpl:1", Anchor: "dieu-5"}},
				Relation: "related",
				Source:   downstream.SourceReviewedKnowledge,
				Resolved: true,
				Evidence: &appliedQuote,
			},
		}, identityLawEdges)

		reports := readRows[EvaluationReport](t, filepath.Join(env.base, "evaluate", "report.json"))
		require.Len(t, reports, 1)
		require.Equal(t, RestoredEdgesResult{EdgeCount: 5, EvidenceCount: 2, LawBasisCount: 1, Pass: true}, reports[0].RestoredEdges)
		require.True(t, reports[0].Downstream.Pass)

		var checkOut bytes.Buffer
		checkErr := testCheckLinks(ctx, &checkOut, env.opts)
		require.ErrorIs(t, checkErr, ErrLinksStale)
		requireNoCheckLinksTempDirs(t, env.work)
		var checkReport CheckLinksReport
		require.NoError(t, json.Unmarshal(checkOut.Bytes(), &checkReport))
		require.Len(t, checkReport.LawReleases, 1)
		require.Equal(t, "vn", checkReport.LawReleases[0].Country)
		require.Equal(t, "20990101", checkReport.LawReleases[0].Rel)
		require.Equal(t, wantRecords, checkReport.Records)
		require.NotContains(t, checkOut.String(), appliedQuote)
		require.NotContains(t, checkOut.String(), "Changed Chapter Heading")
	})

	t.Run("ancestor-only ambiguity summary guard and lawreview ancestor path", func(t *testing.T) {
		ambigAncestorOnly := defaultLawTarget("vn:vbpl:5", "dieu-5/khoan-2", "Prefix ambiguous ancestor quote suffix.")
		ambigAncestorOnly.Heading = ""
		ambigAncestorOnly.Ancestors = []lawinput.ProjectedAncestor{
			{Anchor: "dieu-5", Heading: "Article 5", Ambiguous: true},
		}
		ambigAncestorOnly.TargetAmbiguous = false
		ambigAncestorOnly.AnchorAmbiguous = false

		contradictoryEnv := setupTypedRelateEnv(t, typedRelateConfig{
			knowledgeYAML: syntheticKnowledgeEntryYAML("law-06-ambig-ancestor", "vn:vbpl:5", "dieu-5/khoan-2", "ciscontrols", "v8.1", "CIS-1", "ambiguous ancestor quote", cisSHA, ambigAncestorOnly),
			lawTargets:    []lawinput.ProjectedTarget{ambigAncestorOnly},
		})
		var out bytes.Buffer
		err := testCheckLinks(ctx, &out, contradictoryEnv.opts)
		require.ErrorContains(t, err, "marshal law projection vn")
		var hidden *hiddenError
		require.ErrorAs(t, err, &hidden)
		require.EqualError(t, hidden.Unwrap(), "contradictory anchor ambiguity flags in law projection")
		require.Empty(t, out.String())
		requireNoCheckLinksTempDirs(t, contradictoryEnv.work)

		facts := lawreview.TargetFacts{
			DocumentPresent: true,
			TextComplete:    true,
			BaselineServed:  false,
			NumberNorm:      ambigAncestorOnly.Document.NumberNorm,
			TextSource:      ambigAncestorOnly.Document.TextSource,
			TargetPresent:   true,
			Text:            ambigAncestorOnly.Text,
			Heading:         ambigAncestorOnly.Heading,
			Ancestors: []lawreview.ResolvedAnchor{
				{Anchor: "dieu-5", Heading: "Article 5", Ambiguous: true},
			},
			AnchorAmbiguous:  false,
			OwnText:          ambigAncestorOnly.OwnText,
			OwnTextAmbiguous: false,
		}
		link := knowledge.ControlLawLink{
			ID:           "law-06-ambig-ancestor",
			Control:      knowledge.ControlKey{Code: "ciscontrols", Version: "v8.1", Citation: "CIS-1"},
			TargetKey:    "vn:vbpl:5",
			TargetAnchor: "dieu-5/khoan-2",
			RelationKind: "related",
			Quote:        "ambiguous ancestor quote",
			Contract:     knowledge.ContractVersion,
			TargetDepends: knowledge.ProvisionDepends{
				NumberNorm:    ambigAncestorOnly.Document.NumberNorm,
				TextSource:    ambigAncestorOnly.Document.TextSource,
				TextSHA256:    knowledge.Hash(ambigAncestorOnly.Text),
				HeadingSHA256: knowledge.Hash(ambigAncestorOnly.Heading),
				Ancestors: []knowledge.Ancestor{
					{Anchor: "dieu-5", HeadingSHA256: knowledge.Hash("Article 5")},
				},
			},
			TargetOwnSHA256: knowledge.Hash(ambigAncestorOnly.OwnText),
			ControlSHA256:   cisSHA,
		}
		require.Equal(t, "3", lawreview.CheckTargetDepends(link, facts))
	})

	t.Run("clause-2-only quote fails on article and passes on exact clause", func(t *testing.T) {
		clauseQuote := "Clause 2 exclusive duty text."

		t.Run("article anchor rejects clause-2-only quote", func(t *testing.T) {
			articleTarget := defaultLawTarget("vn:vbpl:1", "dieu-5", "Article lead text.")
			articleTarget.Text = "Article lead text.\n" + clauseQuote

			badEnv := setupTypedRelateEnv(t, typedRelateConfig{
				knowledgeYAML: syntheticKnowledgeEntryYAML("law-clause-on-article", "vn:vbpl:1", "dieu-5", "ciscontrols", "v8.1", "CIS-1", clauseQuote, cisSHA, articleTarget),
				lawTargets:    []lawinput.ProjectedTarget{articleTarget},
			})
			var badCheckOut bytes.Buffer
			badCheckErr := testCheckLinks(ctx, &badCheckOut, badEnv.opts)
			require.ErrorContains(t, badCheckErr, "validate control-law links")
			require.NotErrorIs(t, badCheckErr, ErrLinksStale)
			var checkHidden *hiddenError
			require.ErrorAs(t, badCheckErr, &checkHidden)
			require.EqualError(t, checkHidden.Unwrap(), "law-clause-on-article: quote is not in target own text")
			require.Empty(t, badCheckOut.String())
			require.NotContains(t, badCheckErr.Error(), clauseQuote)
			requireNoCheckLinksTempDirs(t, badEnv.work)

			runStepsUpTo(t, badEnv, []string{"snapshot", "parse"})
			badOpts := badEnv.opts
			badOpts.state = &runState{}
			badReq := DatabaseRequest{WorkDir: badEnv.work, Rel: "20990101", RunID: "clause-on-article"}
			relateErr := testRunStep(ctx, badEnv.base, "relate", badReq, badEnv.source, &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{}, badOpts)
			require.ErrorContains(t, relateErr, "validate control-law links")
			var relateHidden *hiddenError
			require.ErrorAs(t, relateErr, &relateHidden)
			require.EqualError(t, relateHidden.Unwrap(), "law-clause-on-article: quote is not in target own text")
			require.NotContains(t, relateErr.Error(), clauseQuote)
			require.NoDirExists(t, filepath.Join(badEnv.base, "relate"))
		})

		t.Run("clause anchor accepts clause-2-only quote", func(t *testing.T) {
			clauseTarget := defaultLawTarget("vn:vbpl:1", "dieu-5/khoan-2", clauseQuote)
			clauseTarget.Text = clauseQuote
			clauseTarget.Heading = ""
			clauseTarget.Ancestors = []lawinput.ProjectedAncestor{
				{Anchor: "dieu-5", Heading: "Article 5", Ambiguous: false},
			}

			goodEnv := setupTypedRelateEnv(t, typedRelateConfig{
				knowledgeYAML: syntheticKnowledgeEntryYAML("law-clause-exact", "vn:vbpl:1", "dieu-5/khoan-2", "ciscontrols", "v8.1", "CIS-1", clauseQuote, cisSHA, clauseTarget),
				lawTargets:    []lawinput.ProjectedTarget{clauseTarget},
			})
			goodEnv.opts.projectDownstream = nil
			goodEnv.opts.inspectRestored = nil

			var goodCheckOut bytes.Buffer
			require.NoError(t, testCheckLinks(ctx, &goodCheckOut, goodEnv.opts))
			requireNoCheckLinksTempDirs(t, goodEnv.work)
			var goodCheckReport CheckLinksReport
			require.NoError(t, json.Unmarshal(goodCheckOut.Bytes(), &goodCheckReport))
			require.Equal(t, []knowledge.Record{
				{ID: "law-clause-exact", Kind: "control_law_link", TargetKey: "vn:vbpl:1", Outcome: knowledge.OutcomeApplied},
			}, goodCheckReport.Records)

			goodBuildConn := frameworkDB(t)
			var goodMappings []restoredMappingSnapshot
			var goodEvidence []restoredEvidenceSnapshot
			goodDB := restoredEvalDatabase{
				t:       t,
				buildDB: goodBuildConn,
				tamper: func(ctx context.Context, restored *pgx.Conn) error {
					var err error
					if goodMappings, err = queryRestoredMappings(ctx, restored); err != nil {
						return err
					}
					goodEvidence, err = queryRestoredEvidence(ctx, restored)
					return err
				},
			}
			goodReq := DatabaseRequest{WorkDir: goodEnv.work, Rel: "20990101", RunID: "clause-exact"}
			require.NoError(t, os.MkdirAll(goodEnv.base, 0700))
			goodOpts := goodEnv.opts
			goodOpts.state = &runState{}
			for _, step := range []string{"snapshot", "parse", "relate", "chunk", "embed", "build", "evaluate"} {
				require.NoError(t, testRunStep(ctx, goodEnv.base, step, goodReq, goodEnv.source, &bytes.Buffer{}, fakeEmbedder{}, goodDB, goodOpts), step)
			}

			var foundMapping bool
			var lawMappingID int
			for _, m := range goodMappings {
				if m.Kind == "control_law" {
					foundMapping = true
					lawMappingID = m.ID
					require.Equal(t, "vn:vbpl:1", *m.LawKey)
					require.Equal(t, "dieu-5/khoan-2", *m.LawAnchor)
				}
			}
			require.True(t, foundMapping)

			var foundEvidence bool
			for _, e := range goodEvidence {
				if e.MappingID == lawMappingID {
					foundEvidence = true
					require.Equal(t, "control_law", e.Kind)
					require.Equal(t, clauseQuote, e.Evidence)
					require.Empty(t, e.Deps)
					require.Nil(t, e.TextSource)
				}
			}
			require.True(t, foundEvidence)

			goodIdentityBytes, err := os.ReadFile(filepath.Join(goodEnv.base, "evaluate", "identity.jsonl"))
			require.NoError(t, err)
			goodIdentity, err := downstream.ReadIdentity(bytes.NewReader(goodIdentityBytes))
			require.NoError(t, err)
			var foundIdentityLaw bool
			for _, edge := range goodIdentity.Edges {
				if edge.EdgeKind == downstream.EdgeControlLaw {
					foundIdentityLaw = true
					require.Equal(t, downstream.LawKey{Country: "vn", Key: "vn:vbpl:1", Anchor: "dieu-5/khoan-2"}, *edge.To.Law)
					require.NotNil(t, edge.Evidence)
					require.Equal(t, clauseQuote, *edge.Evidence)
				}
			}
			require.True(t, foundIdentityLaw)
		})
	})
}
