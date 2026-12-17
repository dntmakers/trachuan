//go:build frameworksproof

package proof

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"reflect"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/jackc/pgx/v5"
)

type growthPDFRuntime struct{}

func (growthPDFRuntime) RuntimeIdentity() string {
	sum := sha256.Sum256([]byte("trachuan-growth-fixture-pdf-runtime/1"))
	return fmt.Sprintf("%x", sum)
}

func (growthPDFRuntime) VerifyRuntime(context.Context) error { return nil }

func (growthPDFRuntime) Extract(_ context.Context, data []byte, layout, _ bool) (parse.PDFInputs, error) {
	if !layout {
		return parse.PDFInputs{}, fmt.Errorf("synthetic CIS parser requires layout")
	}
	return parse.PDFInputs{Layout: []string{string(data)}}, nil
}

type growthDatabase struct {
	conn *pgx.Conn
}

func (d growthDatabase) Build(ctx context.Context, r build.DatabaseRequest, load func(context.Context, *pgx.Conn) error) error {
	if err := load(ctx, d.conn); err != nil {
		return err
	}
	if err := os.WriteFile(r.DumpPath, []byte("invented growth dump"), 0600); err != nil {
		return fmt.Errorf("write invented growth dump: %w", err)
	}
	return nil
}

func (d growthDatabase) Evaluate(ctx context.Context, req build.EvaluationRequest) (build.EvaluationResult, error) {
	if req.InspectRestored != nil {
		if err := req.InspectRestored(ctx, d.conn); err != nil {
			return build.EvaluationResult{}, err
		}
	}
	result := build.EvaluationResult{
		RetrievalRecipeStatus: req.RetrievalRecipe["status"].(string),
		Restored:              true,
		CaseSets:              map[string]build.CaseSetMetrics{},
	}
	gaps, err := build.ReadEvaluationGaps(ctx, d.conn)
	if err != nil {
		return result, err
	}
	result.Gaps = gaps
	for _, c := range req.Cases {
		row := build.CaseResult{
			ID: c.ID, Adjudication: c.Adjudication, Target: c.Target, Code: c.Code, Version: c.Version, Access: c.Access, Negative: c.Negative,
			CaseSets: map[string]map[string]build.CaseOutcome{},
			Results:  map[string]map[string]build.CaseOutcome{},
			Filter:   map[string]string{},
		}
		for set, caller := range map[string]string{"public": "free-only", "licensed": "full"} {
			if c.Adjudication == "accepted" && (set == "licensed" || c.Negative || c.Access == "free") {
				modes := map[string]build.CaseOutcome{"open": {Rank: 1, Abstention: "answered"}, "filtered": {Rank: 1, Abstention: "answered"}}
				if c.Negative {
					modes = map[string]build.CaseOutcome{"open": {Abstention: "abstained"}}
				}
				row.Results[caller] = modes
				row.CaseSets[set] = modes
			}
			row.Filter[set] = build.CaseFilter(row, set)
		}
		result.Cases = append(result.Cases, row)
	}
	rows, err := d.conn.Query(ctx, `SELECT framework_code,access FROM framework_version`)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	versions := map[string]int{}
	var licensed []string
	for rows.Next() {
		var code, access string
		if err = rows.Scan(&code, &access); err != nil {
			return result, err
		}
		versions[code]++
		if access == "licensed" {
			licensed = append(licensed, code)
		}
	}
	if err = rows.Err(); err != nil {
		return result, err
	}
	for _, set := range []string{"public", "licensed"} {
		result.CaseSets[set] = build.ComputeMetrics(result.Cases, set, versions)
	}
	callers, coverage := build.InvariantCallers(licensed)
	result.Invariant.MixedCoverage = coverage
	result.Invariant.Pass = len(licensed) == 0
	for _, name := range callers {
		caller := build.InvariantCaller{Caller: name, Calibration: "not_applicable", Classes: map[string]build.InvariantClass{}, Pass: result.Invariant.Pass}
		status := "not_applicable"
		if len(licensed) > 0 {
			caller.Calibration = "unavailable"
			status = "unavailable"
		}
		for _, class := range build.InvariantClasses() {
			caller.Classes[class] = build.InvariantClass{Status: status, Pass: caller.Pass}
		}
		result.Invariant.Callers = append(result.Invariant.Callers, caller)
	}
	return result, nil
}

func CompareFreeOnlyParity(ctx context.Context, two, four *serve.Engine, req serve.Request) error {
	caller := serve.Caller{Readable: func(_ string, access string) bool { return access == "free" }}
	req2, req4 := req, req
	for page := 0; ; page++ {
		if page > 200 {
			return fmt.Errorf("free-only parity exceeded page limit")
		}
		res2, err2 := two.Search(ctx, req2, caller)
		res4, err4 := four.Search(ctx, req4, caller)
		if (err2 != nil) != (err4 != nil) {
			return fmt.Errorf("page %d error mismatch: r2=%v r4=%v", page, err2, err4)
		}
		if err2 != nil {
			if err2.Error() != err4.Error() {
				return fmt.Errorf("page %d error value mismatch: r2=%v r4=%v", page, err2, err4)
			}
			return nil
		}
		if res2.Abstain != res4.Abstain || res2.Reason != res4.Reason || res2.Message != res4.Message || res2.AccessUnavailable != res4.AccessUnavailable {
			return fmt.Errorf("page %d decision mismatch: r2=(%t,%q) r4=(%t,%q)", page, res2.Abstain, res2.Reason, res4.Abstain, res4.Reason)
		}
		if !reflect.DeepEqual(res2.Hits, res4.Hits) {
			return fmt.Errorf("page %d hits mismatch", page)
		}
		if !reflect.DeepEqual(res2.Frameworks, res4.Frameworks) {
			return fmt.Errorf("page %d frameworks mismatch", page)
		}
		if !reflect.DeepEqual(res2.Gaps, res4.Gaps) {
			return fmt.Errorf("page %d gaps mismatch", page)
		}
		if (res2.NextCursor == "") != (res4.NextCursor == "") {
			return fmt.Errorf("page %d cursor termination mismatch", page)
		}
		if res2.NextCursor == "" {
			return nil
		}
		req2.Cursor = res2.NextCursor
		req4.Cursor = res4.NextCursor
	}
}
