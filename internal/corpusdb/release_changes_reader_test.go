package corpusdb

import (
	"slices"
	"testing"

	"danny.vn/trachuan/internal/releasechanges"
)

func TestProjectionCountColumns_UsesMappedSetVersion(t *testing.T) {
	for _, tc := range []struct {
		name              string
		schemaVersion     int
		projectionVersion int
		want              string
		wantErr           bool
	}{
		{name: "schema 9 projection 2", schemaVersion: 9, projectionVersion: 2, want: "document_added,document_removed,document_validity,provision_text,document_key"},
		{name: "schema 10 projection 2", schemaVersion: 10, projectionVersion: 2, want: "document_added,document_removed,document_validity,provision_text,document_key"},
		{name: "schema 10 projection 3", schemaVersion: 10, projectionVersion: 3, want: "document_added,document_removed,document_validity,provision_text,document_key,provision_validity"},
		{name: "schema 11 projection 2", schemaVersion: 11, projectionVersion: 2, want: "document_added,document_removed,document_validity,provision_text,document_key"},
		{name: "schema 11 projection 3", schemaVersion: 11, projectionVersion: 3, want: "document_added,document_removed,document_validity,provision_text,document_key,provision_validity"},
		{name: "schema 9 projection 3", schemaVersion: 9, projectionVersion: 3, wantErr: true},
		{name: "unknown schema", schemaVersion: 12, projectionVersion: 2, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := projectionCountColumns(tc.schemaVersion, tc.projectionVersion)
			if (err != nil) != tc.wantErr {
				t.Fatalf("projectionCountColumns(%d, %d) error = %v", tc.schemaVersion, tc.projectionVersion, err)
			}
			if err == nil && got != tc.want {
				t.Fatalf("projection count columns = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestValidateProjectionTableColumns_RequiresExactVersionShape(t *testing.T) {
	projectionTwo := []string{"singleton", "version", "country", "release", "predecessor", "predecessor_identity_hash", "baseline", "document_added", "document_removed", "document_validity", "provision_text", "document_key", "digest"}
	projectionThree := []string{"singleton", "version", "country", "release", "predecessor", "predecessor_identity_hash", "baseline", "document_added", "document_removed", "document_validity", "provision_text", "document_key", "provision_validity", "digest"}
	extraAfterDigest := append(slices.Clone(projectionTwo), "provision_validity")
	reordered := slices.Clone(projectionTwo)
	reordered[2], reordered[3] = reordered[3], reordered[2]
	extraCountColumn := append(slices.Clone(projectionTwo[:len(projectionTwo)-1]), "provision_validity", "digest")
	for _, tc := range []struct {
		name              string
		schemaVersion     int
		projectionVersion int
		columns           []string
		wantErr           bool
	}{
		{name: "schema 10 projection 2 exact", schemaVersion: 10, projectionVersion: 2, columns: projectionTwo},
		{name: "schema 11 projection 3 exact", schemaVersion: 11, projectionVersion: 3, columns: projectionThree},
		{name: "extra count column with zero count", schemaVersion: 10, projectionVersion: 2, columns: extraCountColumn, wantErr: true},
		{name: "extra count column with nonzero count", schemaVersion: 10, projectionVersion: 2, columns: extraCountColumn, wantErr: true},
		{name: "missing projection three count", schemaVersion: 10, projectionVersion: 3, columns: projectionTwo, wantErr: true},
		{name: "column appended after digest", schemaVersion: 10, projectionVersion: 2, columns: extraAfterDigest, wantErr: true},
		{name: "reordered columns", schemaVersion: 10, projectionVersion: 2, columns: reordered, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateProjectionTableColumns(tc.schemaVersion, tc.projectionVersion, tc.columns)
			if (err != nil) != tc.wantErr {
				t.Fatalf("validateProjectionTableColumns error = %v", err)
			}
		})
	}
}

func TestSupportedSchemaVersions_UsesLawCompatibilityMap(t *testing.T) {
	if got, want := SupportedSchemaVersions(), []int{4, 5, 6, 7, 8, 9, 10, 11}; !slices.Equal(got, want) {
		t.Fatalf("supported schemas = %v, want %v", got, want)
	}
	if releasechanges.Version != 2 {
		t.Fatalf("writer projection version = %d, want 2", releasechanges.Version)
	}
}
