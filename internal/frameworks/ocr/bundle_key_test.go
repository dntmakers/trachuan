package ocr

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestVisionBundleKey(t *testing.T) {
	key := visionBundleKey{Code: "example", Version: "1", PDF: strings.Repeat("a", 64), Recipe: strings.Repeat("b", 64), Terms: strings.Repeat("c", 64)}
	data, err := json.Marshal(key)
	want := `{"code":"example","version":"1","pdf_sha256":"` + strings.Repeat("a", 64) + `","recipe_sha256":"` + strings.Repeat("b", 64) + `","terms_sha256":"` + strings.Repeat("c", 64) + `"}`
	if err != nil || string(data) != want {
		t.Fatalf("bytes = %q, %v", data, err)
	}
	got, err := key.digest()
	if err != nil || got != "f091ab897e5c2bf5ae78285b3a8edc554e909ecfb6b61d102c4c29dff90d2433" {
		t.Fatalf("digest = %q, %v", got, err)
	}
	key.PDF = "invalid"
	if _, err := key.digest(); err == nil {
		t.Fatal("accepted invalid digest")
	}
}
