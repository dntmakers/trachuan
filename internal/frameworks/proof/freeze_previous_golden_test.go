//go:build frameworksproof

package proof

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProofFreeze_RequiresTheSignedGoldenOnceItChanged(t *testing.T) {
	for name, frozen := range map[string]bool{"frozen into the snapshots": true, "absent from the snapshots": false} {
		t.Run(name, func(t *testing.T) {
			f := newFreezeFixture(t)
			changed := []byte(goldenCSVHeader +
				"c1,invented changed question,fw-a,v1,A-2,false,false,,accepted,\n" +
				"c2,invented negative,absent,,,true,false,,accepted,\n")
			writePrivate(t, filepath.Join(f.source, "trachuan", "golden.csv"), changed)
			writePrivate(t, filepath.Join(f.source, "trachuan", "golden-review.yaml"), []byte(goldenReviewYAML(sum(changed))))
			signed := filepath.Join(f.work, activeRel, "snapshot", "trachuan", "golden.csv")
			if !frozen {
				require.NoError(t, os.Remove(signed))
			}
			pools := []Pool{{Name: "base", Baseline: "20990121", Trial: "20990122"}, {Name: "two", Baseline: "20990123", Trial: "20990124"}, {Name: "eight", Baseline: "20990125", Trial: "20990126"}}
			for _, pool := range pools {
				f.snapshot(t, pool.Baseline, poolCodes(pool.Name), false)
				f.snapshot(t, pool.Trial, poolCodes(pool.Name), true)
			}
			writePrivate(t, signed, f.golden)

			_, err := Freeze(t.Context(), f.env, pools)
			if frozen {
				require.NoError(t, err)
				return
			}
			require.Equal(t, CodeFreeze, Code(err))
			require.ErrorIs(t, err, errMissingPreviousGolden)
		})
	}
}
