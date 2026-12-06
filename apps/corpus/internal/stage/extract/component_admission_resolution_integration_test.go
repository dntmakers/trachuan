//go:build integration

package extract

import (
	"context"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
)

func TestComponentAdmission_ResolvesSelectionOnce(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  fixtureKey
	}{
		{"no frozen row", fixtureKey{ID: "1", Active: true}},
		{"frozen row", fixtureKey{ID: "1", Active: true, PDF: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			db, counter := testdb.OpenCounted(t)
			f := newComponentFixture(t, db, tc.key)
			f.plan()
			item := f.item("vn:vbpl:1")
			recipe := f.s.Recipe(f.run.Snapshot)
			placeholder := artifact.Result{Path: filepath.Join("extract", item.InputHash+"-"+recipe), InputHash: item.InputHash}
			counter.Reset()
			if _, _, err := f.s.prepareComponentAdmissionResolved(ctx, f.env, f.run, item, placeholder, nil); err != nil {
				t.Fatal(err)
			}
			if reads := counter.Count("FROM run_ocr_selection"); reads != 1 {
				t.Fatalf("frozen selection reads=%d", reads)
			}
		})
	}
}
