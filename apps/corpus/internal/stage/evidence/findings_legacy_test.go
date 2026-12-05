package evidence

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage"
)

func TestLoadFindings_ArchivedSchemaOne(t *testing.T) {
	f := newFixture(t, noneDecision())
	f.predecessorRun(true, "evaluated", nil)
	data := `{"schema":1,"bindings":{"rel":"20990101_1"},"detectors":{"cross":{"complete":true,"observed":1}},"findings":[{"key":"key","detector":"cross","subject":{"type":"document","fields":["vn:1"]},"status":"open"}],"new":["key"],"gone":[],"carried":[],"unmatched":[]}`
	art := f.publish(stage.EvidenceStage, bareSHA256([]byte(data)), map[string]string{findingsFile: data})
	f.queries.inventories[1] = inventoryJSON(t, nil, inventoryItemFor(stage.EvidenceStage, "vn/"+f.previous, art))
	file, err := LoadFindings(context.Background(), f.queries, f.env.Artifacts, "vn", f.previous)
	if err != nil || file.Schema != 1 || len(file.Findings) != 1 || file.Findings[0].Key != "key" || file.Detectors["cross"].Observed != 1 {
		t.Fatalf("file=%+v err=%v", file, err)
	}
	if _, _, err = readArtifactFindings(f.env.Artifacts.Abs(art.Path), art.SHA256); err == nil {
		t.Fatal("schema one accepted for artifact resolution")
	}
	if err = os.WriteFile(filepath.Join(f.env.Artifacts.Abs(art.Path), findingsFile), []byte(data+" "), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = LoadFindings(context.Background(), f.queries, f.env.Artifacts, "vn", f.previous); err == nil {
		t.Fatal("tampered archival findings accepted")
	}
}

func TestLoadFindings_RefusesUnknownSchema(t *testing.T) {
	f := newFixture(t, noneDecision())
	f.predecessorRun(true, "evaluated", nil)
	data := `{"schema":3}`
	art := f.publish(stage.EvidenceStage, bareSHA256([]byte(data)), map[string]string{findingsFile: data})
	f.queries.inventories[1] = inventoryJSON(t, nil, inventoryItemFor(stage.EvidenceStage, "vn/"+f.previous, art))
	if _, err := LoadFindings(context.Background(), f.queries, f.env.Artifacts, "vn", f.previous); err == nil {
		t.Fatal("unknown schema accepted")
	}
}
