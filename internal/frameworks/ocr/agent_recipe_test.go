package ocr

import (
	"strings"
	"testing"
)

func TestAgentRecipe_Canonical(t *testing.T) {
	want := `{"schema_version":3,"id":"agent-sol/framework-ocr-check-agent-1","request_mode":"coding-agent-batches","agent":"sol","batch_pages":8,"max_reply_bytes":262144,"brief_sha256":"1e143b2ac46abf0c151b94cb117bb1ae3ac4cfab854788b5aff2c8ccf73c63e3","instruction_version":"framework-ocr-instruction-1","instruction_sha256":"e27cb59da6f9111fac050f57777f74164a9519d73962b46b2b24c78766692884","schema_version_id":"framework-ocr-schema-2","schema_sha256":"35c3107647d258dc31062a4fd570902a51c4c78d8b91c04757dd8d29701934e3","result_version":1,"validator_version":1}`
	data, digest, err := encodeAgentCheckerRecipe()
	if err != nil || string(data) != want || digest != "dc021f8bf315044e8bf62623f00b98869fae6daef86dacdeb31e888402cdeca2" {
		t.Fatalf("recipe = %q, %q, %v", data, digest, err)
	}
	if _, err := decodeCheckerRecipe(data); err != nil {
		t.Fatalf("agent recipe is not registered: %v", err)
	}
}

func TestAgentCheckerKey_ModelID(t *testing.T) {
	key := agentCheckerKey{VisionManifest: strings.Repeat("a", 64), Recipe: strings.Repeat("b", 64), Terms: strings.Repeat("c", 64), ModelID: "model-one"}
	first, err := key.digest()
	if err != nil {
		t.Fatal(err)
	}
	key.ModelID = "model-two"
	second, err := key.digest()
	if err != nil || first == second {
		t.Fatalf("keys = %q, %q, %v", first, second, err)
	}
}
