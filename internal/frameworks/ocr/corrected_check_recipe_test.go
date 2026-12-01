package ocr

import "testing"

func TestCorrectedCheckRecipe_Registered(t *testing.T) {
	data := []byte(`{"schema_version":4,"id":"agent-sol/framework-ocr-check-corrected-1","request_mode":"coding-agent-bound-batches","agent":"sol","batch_pages":8,"max_reply_bytes":262144,"brief_sha256":"74a88087fd4a91cbfa8234fd449b11805f54dfeae6b5e862399ed3aa673286ce","instruction_version":"framework-ocr-instruction-1","instruction_sha256":"e27cb59da6f9111fac050f57777f74164a9519d73962b46b2b24c78766692884","schema_version_id":"framework-ocr-schema-2","schema_sha256":"35c3107647d258dc31062a4fd570902a51c4c78d8b91c04757dd8d29701934e3","result_version":1,"validator_version":1,"reply_schema_sha256":"0d1fb2c08c21ea24746861fbd164c7492953681c254f0ba171f02a5baa36f585"}`)
	got, digest, err := encodeCorrectedCheckRecipe()
	if err != nil || string(got) != string(data) || digest != "f938219b106a629b8ec9a05a06c7cbf8ede0feca886e87a8d84fb75f5b4d1431" {
		t.Fatalf("recipe = %q, digest = %q, err = %v", got, digest, err)
	}
	if _, err := decodeCheckerRecipe(data); err != nil {
		t.Fatalf("corrected checker recipe is not registered: %v", err)
	}
}
