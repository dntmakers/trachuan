package retrieval

import "testing"

func TestNormalize_CyrillicLookalikes(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"280/2026/NĐ-CР", "280/2026/ND-CP"},
		{"АВЕКМНОРСТХ", "ABEKMHOPCTX"},
	} {
		if got := NormalizeNumber(tc.input); got != tc.want {
			t.Errorf("NormalizeNumber(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestNormalizeNumberV3_Whitespace(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{" 12  AB / 2024 ", "12 AB/2024"},
		{"12\t AB\t-  2024", "12 AB-2024"},
		{"  001\t NĐ - CР ", "001 ND-CP"},
		{"12AB/2024", "12AB/2024"},
		{"12/2024/А́", "12/2024/Á"},
	} {
		got := NormalizeNumberV3(tc.input)
		if got != tc.want {
			t.Errorf("NormalizeNumberV3(%q) = %q, want %q", tc.input, got, tc.want)
		}
		if again := NormalizeNumberV3(got); again != got {
			t.Errorf("normalization is not idempotent: %q -> %q", got, again)
		}
	}
}

func TestNormalizeNumberV2_ConfusableCombiningBytes(t *testing.T) {
	if got := NormalizeNumberV2("12/2024/А́"); got != "12/2024/Á" {
		t.Fatalf("legacy bytes changed: %q", got)
	}
}

func TestNumberNormalizer_Versions(t *testing.T) {
	for _, tc := range []struct{ version, want string }{
		{NumberNormalizationVersion2, "12  AB/2024"},
		{NumberNormalizationVersion3, "12 AB/2024"},
	} {
		normalize, ok := NumberNormalizer(tc.version)
		if !ok || normalize("12  AB / 2024") != tc.want {
			t.Errorf("normalizer %q did not preserve its rules", tc.version)
		}
	}
	if normalize, ok := NumberNormalizer("document-number/99"); ok || normalize != nil {
		t.Error("unknown version was accepted")
	}
}

func TestNormalize_ExistingCasesUnchanged(t *testing.T) {
	if got := NormalizeNumber("  71 / 2025 / qh15  "); got != "71/2025/QH15" {
		t.Errorf("got %q", got)
	}
}
