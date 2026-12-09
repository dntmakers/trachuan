package migrations

import (
	"testing"
	"testing/fstest"
)

func TestLatestVersion_IsTheHighestEmbeddedMigration(t *testing.T) {
	file := &fstest.MapFile{Data: []byte("-- +goose Up\n")}
	version, err := latestVersion(fstest.MapFS{"00002_b.sql": file, "00012_c.sql": file, "00003_a.sql": file, "embed.go": file})
	if err != nil || version != 12 {
		t.Fatalf("version %d err %v, want 12", version, err)
	}
	for name, fsys := range map[string]fstest.MapFS{"none": {"embed.go": file}, "unnumbered": {"00001_a.sql": file, "b.sql": file}} {
		if _, err = latestVersion(fsys); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if version, err = LatestVersion(); err != nil || version < 12 {
		t.Fatalf("embedded auth schema version %d err %v", version, err)
	}
}
