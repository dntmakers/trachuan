//go:build frameworksproof

package proof

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"danny.vn/trachuan/internal/frameworks/serve"
)

func CompareFreeOnlyParity(ctx context.Context, two, four *serve.Engine, req serve.Request) error {
	caller := serve.Caller{Readable: func(_ string, access string) bool { return access == "free" }}
	req2, req4 := req, req
	for page := 0; ; page++ {
		if page > 200 {
			return fmt.Errorf("free-only parity exceeded page limit")
		}
		res2, err2 := two.Search(ctx, req2, caller)
		res4, err4 := four.Search(ctx, req4, caller)
		if err2 != nil || err4 != nil {
			return fmt.Errorf("growth parity search failed: %w", errors.Join(err2, err4))
		}
		if res2.Abstain != res4.Abstain || res2.Reason != res4.Reason || res2.Message != res4.Message || res2.AccessUnavailable != res4.AccessUnavailable {
			return errGrowthParityDecision
		}
		if !reflect.DeepEqual(res2.Hits, res4.Hits) {
			return errGrowthParityHits
		}
		if !reflect.DeepEqual(res2.Frameworks, res4.Frameworks) {
			return errGrowthParityFrameworks
		}
		if !reflect.DeepEqual(res2.Gaps, res4.Gaps) {
			return errGrowthParityGaps
		}
		if (res2.NextCursor == "") != (res4.NextCursor == "") {
			return errGrowthParityCursor
		}
		if res2.NextCursor == "" {
			return nil
		}
		req2.Cursor = res2.NextCursor
		req4.Cursor = res4.NextCursor
	}
}
