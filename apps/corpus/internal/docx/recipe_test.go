package docx

import "testing"

func TestParserRecipeSHA256_ContractPin(t *testing.T) {
	if ParserRecipeSHA256 != "8942f5cf7e0851060270a151f5c9f2544a2f181e640b3e4a1de65e506f6434c2" {
		t.Fatalf("parser recipe = %s", ParserRecipeSHA256)
	}
}
