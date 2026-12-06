package stage

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestComponentDeclaration_VersionsRemainDistinct(t *testing.T) {
	hash := strings.Repeat("a", 64)
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte("[]")))
	for _, contract := range []string{ExtractRecordComponents, ExtractRecordComponentsV2} {
		raw := `{"Recipes":{"extract":"` + hash + `"},"extract_record_contract":"` + contract + `","docx_appendices":{"registry_yaml":"[]","registry_sha256":"` + registryHash + `","body_recipe_sha256":"` + hash + `","parser_recipe_sha256":"` + hash + `"}}`
		var snapshot Snapshot
		if err := json.Unmarshal([]byte(raw), &snapshot); err != nil {
			t.Fatal(err)
		}
		got, err := ExtractContract(snapshot, hash)
		if err != nil || got != contract {
			t.Fatalf("contract=%s got=%s err=%v", contract, got, err)
		}
	}
}

func TestComponentDeclaration_SnapshotRoundTrip(t *testing.T) {
	hash := strings.Repeat("a", 64)
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte("[]\n")))
	raw := `{"Recipes":{"extract":"` + hash + `"},"extract_record_contract":"docx-appendices/1","docx_appendices":{"registry_yaml":"[]\n","registry_sha256":"` + registryHash + `","body_recipe_sha256":"` + hash + `","parser_recipe_sha256":"` + hash + `"}}`
	var snapshot Snapshot
	if err := json.Unmarshal([]byte(raw), &snapshot); err != nil {
		t.Fatal(err)
	}
	if got, err := ExtractContract(snapshot, hash); err != nil || got != ExtractRecordComponents {
		t.Fatalf("contract=%q err=%v", got, err)
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var replay Snapshot
	if err = json.Unmarshal(encoded, &replay); err != nil || replay.DOCXAppendices == nil || replay.DOCXAppendices.RegistryYAML != "[]\n" {
		t.Fatalf("replay=%+v err=%v", replay.DOCXAppendices, err)
	}
	for _, tc := range []struct {
		name   string
		arrays int
		valid  bool
	}{{"at limit", 63, true}, {"one over", 64, false}} {
		t.Run(tc.name, func(t *testing.T) {
			extra := `,"extra":` + strings.Repeat("[", tc.arrays) + `0` + strings.Repeat("]", tc.arrays) + `}`
			data := strings.TrimSuffix(raw, "}") + extra
			var parsed Snapshot
			err := json.Unmarshal([]byte(data), &parsed)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v err=%v", tc.valid, err)
			}
		})
	}
	for _, tc := range []struct{ name, data string }{
		{"unknown", strings.Replace(raw, `"registry_yaml":`, `"unknown":1,"registry_yaml":`, 1)},
		{"duplicate", strings.Replace(raw, `"registry_yaml":`, `"registry_yaml":"[]","registry_yaml":`, 1)},
		{"duplicate declaration", strings.Replace(raw, `"docx_appendices":`, `"docx_appendices":null,"docx_appendices":`, 1)},
		{"duplicate recipe", strings.Replace(raw, `"extract":"`+hash+`"`, `"extract":"`+hash+`","extract":"`+hash+`"`, 1)},
		{"null", strings.Replace(raw, `"registry_yaml":"[]\n"`, `"registry_yaml":null`, 1)},
		{"missing", strings.Replace(raw, `"registry_yaml":"[]\n",`, ``, 1)},
		{"hash mismatch", strings.Replace(raw, registryHash, hash, 1)},
		{"legacy with declaration", strings.Replace(raw, "docx-appendices/1", "legacy", 1)},
		{"missing declaration", strings.Replace(raw, `,"docx_appendices":{"registry_yaml":"[]\n","registry_sha256":"`+registryHash+`","body_recipe_sha256":"`+hash+`","parser_recipe_sha256":"`+hash+`"}`, ``, 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var parsed Snapshot
			if json.Unmarshal([]byte(tc.data), &parsed) == nil {
				t.Fatal("accepted invalid declaration")
			}
		})
	}
}

func TestComponentDeclaration_LegacyBytesUnchanged(t *testing.T) {
	for _, tc := range []struct{ contract, want string }{
		{ExtractRecordLegacy, `{"SourceList":null,"SourceListHash":"","Stages":null,"Recipes":{"extract":"a"},"extract_record_contract":"legacy","TaxonomyVersion":"","WorkerVersion":"","PreviousManifest":""}`},
		{ExtractRecordV1, `{"SourceList":null,"SourceListHash":"","Stages":null,"Recipes":{"extract":"a"},"extract_record_contract":"detector-inputs/1","TaxonomyVersion":"","WorkerVersion":"","PreviousManifest":""}`},
	} {
		snapshot := Snapshot{ExtractRecordContract: tc.contract, Recipes: map[string]string{"extract": "a"}}
		data, err := json.Marshal(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != tc.want {
			t.Fatalf("contract %s snapshot bytes = %s", tc.contract, data)
		}
	}
}
