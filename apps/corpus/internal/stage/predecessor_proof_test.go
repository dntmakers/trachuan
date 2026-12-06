package stage

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSnapshot_RejectsDuplicatePredecessorProof(t *testing.T) {
	var snapshot Snapshot
	proof := `{"version":1,"state":"no_previous","country":"vn","rel":"none","report_sha256":"none","manifest_sha256":"none","bundle_sha256":"none","findings_sha256":"none","identity_sha256":"none","artifact_sha256":"none"}`
	if err := json.Unmarshal([]byte(`{"predecessor_proof":`+proof+`,"predecessor_proof":`+proof+`}`), &snapshot); err == nil {
		t.Fatal("duplicate predecessor proof accepted")
	}
}

func TestPredecessorProof_States(t *testing.T) {
	none := PredecessorProof{Version: 1, State: "no_previous", Country: "vn", Rel: "none", ReportSHA256: "none", ManifestSHA256: "none", BundleSHA256: "none", FindingsSHA256: "none", IdentitySHA256: "none", ArtifactSHA256: "none"}
	if err := none.Validate(); err != nil {
		t.Fatal(err)
	}
	none.IdentitySHA256 = strings.Repeat("a", 64)
	if err := none.Validate(); err == nil {
		t.Fatal("accepted hash for no_previous")
	}
}

func TestPredecessorProof_StrictJSON(t *testing.T) {
	h := strings.Repeat("a", 64)
	valid := `{"version":1,"state":"signed","country":"vn","rel":"20990101_1","report_sha256":"` + h + `","manifest_sha256":"` + h + `","bundle_sha256":"` + h + `","findings_sha256":"none","identity_sha256":"none","artifact_sha256":"` + h + `"}`
	for name, raw := range map[string]string{
		"valid":     valid,
		"duplicate": strings.Replace(valid, `"version":1`, `"version":1,"version":1`, 1),
		"case":      strings.Replace(valid, `"state"`, `"State"`, 1),
		"unknown":   strings.Replace(valid, `"version":1`, `"version":1,"extra":1`, 1),
		"missing":   strings.Replace(valid, `"version":1,`, ``, 1),
		"null":      strings.Replace(valid, `"state":"signed"`, `"state":null`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			var p PredecessorProof
			err := json.Unmarshal([]byte(raw), &p)
			if (err == nil) != (name == "valid") {
				t.Fatalf("decode: %v", err)
			}
		})
	}
}
