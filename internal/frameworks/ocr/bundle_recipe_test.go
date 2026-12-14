package ocr

import (
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func encodeVisionRecipe() ([]byte, string, error) {
	return encodeVisionRecipeID(registry.VisionRecipeV1)
}

func TestVisionRecipe_Canonical(t *testing.T) {
	want := `{"schema_version":1,"id":"vision-ocr/builtin-latest/framework-ocr-vision-1","renderer":"pdftoppm","renderer_version":"26.11.0","metadata_tool":"pdfinfo","metadata_args":["-f","1","-l","500","-box","input.pdf"],"renderer_args":["-jpeg","-jpegopt","quality=90","-gray","-f","{first}","-l","{last}","-r","{dpi}","-cropbox","-scale-to","{cap}","input.pdf","page"],"endpoint":"https://vision.googleapis.com/v1/images:annotate","request_mode":"direct-inline-jpeg","feature":"DOCUMENT_TEXT_DETECTION","model":"builtin/latest","language_hints":["vi"],"request_version":1,"result_version":1,"validator_version":1}`
	data, digest, err := encodeVisionRecipe()
	if err != nil || string(data) != want || digest != "7ccd34a287b5bd9ec5d7185b8408d91c52cd6f77d89ee53c7acf43f537b4c550" {
		t.Fatalf("recipe = %q, %q, %v", data, digest, err)
	}
	v2 := strings.NewReplacer("framework-ocr-vision-1", "framework-ocr-vision-2", "26.11.0", "26.12.0").Replace(want)
	if _, decodeErr := decodeVisionRecipe([]byte(v2)); decodeErr != nil {
		t.Fatalf("Vision recipe 2: %v", decodeErr)
	}
	encodedV2, digestV2, err := encodeVisionRecipeID("vision-ocr/builtin-latest/framework-ocr-vision-2")
	if err != nil || string(encodedV2) != v2 || digestV2 != "946fe34c6baadbf323cb9242e6f17391d3f5364ac6ac7d45630a509d1ae429af" {
		t.Fatalf("recipe 2 = %q, %q, %v", encodedV2, digestV2, err)
	}
	if _, _, encodeErr := encodeVisionRecipeID("unknown"); encodeErr == nil {
		t.Fatal("accepted unknown Vision recipe")
	}
	refV1 := fileReference{SHA256: digest, Size: int64(len(data))}
	refV2 := fileReference{SHA256: digestV2, Size: int64(len(encodedV2))}
	if !visionRecipeMatches("vision-ocr/builtin-latest/framework-ocr-vision-1", refV1) || !visionRecipeMatches("vision-ocr/builtin-latest/framework-ocr-vision-2", refV2) || visionRecipeMatches("vision-ocr/builtin-latest/framework-ocr-vision-2", refV1) || visionRecipeMatches("unknown", refV1) || knownVisionRecipe(fileReference{SHA256: digestV2, Size: refV2.Size + 1}) {
		t.Fatal("invalid Vision recipe reference matching")
	}
	decoded, err := decodeVisionRecipe(data)
	if err != nil {
		t.Fatal(err)
	}
	again, err := json.Marshal(decoded)
	if err != nil || string(again) != want {
		t.Fatal("round trip failed")
	}
	for name, bad := range map[string]string{
		"unknown":         strings.Replace(want, `"schema_version":1`, `"unknown":1,"schema_version":1`, 1),
		"duplicate":       strings.Replace(want, `"schema_version":1`, `"schema_version":1,"schema_version":1`, 1),
		"null":            strings.Replace(want, `"schema_version":1`, `"schema_version":null`, 1),
		"wrong type":      strings.Replace(want, `"schema_version":1`, `"schema_version":"1"`, 1),
		"missing":         strings.Replace(want, `"schema_version":1,`, ``, 1),
		"version":         strings.Replace(want, `"schema_version":1`, `"schema_version":2`, 1),
		"unknown recipe":  strings.Replace(want, `framework-ocr-vision-1`, `framework-ocr-vision-3`, 1),
		"mismatched pair": strings.Replace(want, `framework-ocr-vision-1`, `framework-ocr-vision-2`, 1),
		"whitespace":      want + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeVisionRecipe([]byte(bad)); err == nil {
				t.Fatal("accepted invalid recipe")
			}
		})
	}
}

func TestCheckerRecipe_Canonical(t *testing.T) {
	want := `{"schema_version":1,"id":"claude-opus-5-5/high/framework-ocr-check-1","endpoint":"https://api.anthropic.com/v1/messages","count_endpoint":"https://api.anthropic.com/v1/messages/count_tokens","api_version":"2023-06-01","request_mode":"direct-inline-page-pairs","model":"claude-opus-5-5","effort":"high","thinking":"adaptive","context_tokens":1000000,"max_output_tokens":32000,"request_version":1,"instruction_version":"framework-ocr-instruction-1","instruction_sha256":"e27cb59da6f9111fac050f57777f74164a9519d73962b46b2b24c78766692884","schema_version_id":"framework-ocr-schema-2","schema_sha256":"35c3107647d258dc31062a4fd570902a51c4c78d8b91c04757dd8d29701934e3","result_version":1,"validator_version":1}`
	data, digest, err := encodeCheckerRecipe()
	if err != nil || string(data) != want || digest != "e0955493233a98d44a6001a5cacd559eb94399374e2311154e8aafc0a442f132" {
		t.Fatalf("recipe = %q, %q, %v", data, digest, err)
	}
	decoded, err := decodeCheckerRecipe(data)
	if err != nil {
		t.Fatal(err)
	}
	again, err := json.Marshal(decoded)
	if err != nil || string(again) != want {
		t.Fatal("round trip failed")
	}
	for name, bad := range map[string]string{
		"unknown":    strings.Replace(want, `"schema_version":1`, `"unknown":1,"schema_version":1`, 1),
		"duplicate":  strings.Replace(want, `"schema_version":1`, `"schema_version":1,"schema_version":1`, 1),
		"null":       strings.Replace(want, `"schema_version":1`, `"schema_version":null`, 1),
		"wrong type": strings.Replace(want, `"schema_version":1`, `"schema_version":"1"`, 1),
		"missing":    strings.Replace(want, `"schema_version":1,`, ``, 1),
		"version":    strings.Replace(want, `"schema_version":1`, `"schema_version":2`, 1),
		"whitespace": want + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeCheckerRecipe([]byte(bad)); err == nil {
				t.Fatal("accepted invalid recipe")
			}
		})
	}
}
