//go:build integration

package evaluate

import (
	"strconv"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"github.com/stretchr/testify/require"
)

func TestRestored_ExactRecipeNumbers(t *testing.T) {
	for _, v := range []int{2, 4} {
		t.Run(strconv.Itoa(v), func(t *testing.T) {
			ctx := t.Context()
			conn, req := evaluationFixture(t)
			r := req.RetrievalRecipe
			r["version"] = v
			a := r["abstention"].(map[string]any)
			a["threshold"] = .25
			req.Calibration.Threshold = .25
			if v == 4 {
				a["entitled_threshold"] = .75
				req.EntitledCalibration = &build.CalibrationRecord{Threshold: .75}
				req.CalibrationSHA256 = a["calibration_sha256"].(string)
				r["families"] = [][2]string{{"fw-alpha", "fw-alpha"}, {"fw-beta", "fw-beta"}, {"fw-gamma", "fw-gamma"}}
			}
			_, err := conn.Exec(ctx, `UPDATE release SET retrieval_recipe=jsonb_set($1::jsonb,'{abstention,threshold}','0.25000')`, r)
			require.NoError(t, err)
			require.NoError(t, verifyRestored(ctx, conn, req))
			req.Calibration.Threshold = .4
			require.ErrorContains(t, verifyRestored(ctx, conn, req), "calibration mismatch")
			req.Calibration.Threshold = .25
			for path, val := range map[string]string{"abstention,threshold": "0.25000000000000001", "abstention,entitled_threshold": "0.75000000000000001", "rrf,dense_weight": "1.00000000000000001", "dense_depth": "50.00000000000000001", "rrf,k": "60.00000000000000001"} {
				if v == 2 && path == "abstention,entitled_threshold" {
					continue
				}
				_, err = conn.Exec(ctx, `UPDATE release SET retrieval_recipe=jsonb_set($1::jsonb,string_to_array($2,','),$3::jsonb)`, r, path, val)
				require.NoError(t, err)
				require.Error(t, verifyRestored(ctx, conn, req), path)
			}
		})
	}
}
