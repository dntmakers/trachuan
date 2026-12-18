//go:build frameworksproof

package proof

import (
	"context"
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
			return fmt.Errorf("page %d search error: r2=%v r4=%v", page, err2, err4)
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
