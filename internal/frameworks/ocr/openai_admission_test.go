package ocr

import (
	"encoding/json"
	"math"
	"testing"
)

func TestOpenAIAdmission_PinnedLengths(t *testing.T) {
	a := activationFixture(t)
	bound, _, err := openAIPinnedAdmission(a, 10, 20000)
	if err != nil || bound != int64(30320+len(Instruction)+len(Schema)+10000+16384) {
		t.Fatalf("got %d %v", bound, err)
	}
	_, recipe, err := encodeOpenAICheckerRecipe()
	if err != nil {
		t.Fatal(err)
	}
	wrapperBound, wrapperReserve, err := openAIPinnedAdmission(a, 10, 20000)
	if err != nil {
		t.Fatal(err)
	}
	helperBound, helperReserve, err := openAIAdmission(a, recipe, 10, 20000, int64(len(Instruction)), int64(len(Schema)))
	if err != nil || wrapperBound != helperBound || wrapperReserve != helperReserve {
		t.Fatalf("wrapper %d %d, helper %d %d: %v", wrapperBound, wrapperReserve, helperBound, helperReserve, err)
	}
}

func TestOpenAIAdmission_UsesRecipeFactors(t *testing.T) {
	r := currentOpenAIRecipe()
	r.ImageTokensMax = 4000
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	a := activationFixture(t)
	a.RecipeSHA256 = hashLine(data)
	bound, reserve, err := openAIAdmissionWithRecipe(a, r, a.RecipeSHA256, 10, 20000, 1000, 1000)
	if err != nil || bound != 68784 || reserve != 2287840 {
		t.Fatalf("got %d %d %v", bound, reserve, err)
	}
}

func TestOpenAIAdmission_BoundsAndReservation(t *testing.T) {
	_, recipe, err := encodeOpenAICheckerRecipe()
	if err != nil {
		t.Fatal(err)
	}
	a := openAIActivation{SchemaVersion: 1, RecipeSHA256: recipe, AccountProfile: "openai-frameworks-standard", IdentitySHA256: hashLine([]byte("identity")), PageCount: 10, FramingRequestSHA256: hashLine([]byte("request")), FramingInputTokens: 1, TextAddedBytes: 2, TextBaselineInputTokens: 1, TextSampleInputTokens: 2}
	cases := []struct {
		name                               string
		pages, vision, instruction, schema int64
		change                             func(*openAIActivation)
		bound, reserve                     int64
		fail                               bool
	}{
		{"invented", 10, 20000, 1000, 1000, nil, 58704, 2187040, false},
		{"ceiling", 10, 392192, 1000, 1000, nil, 244800, 4048000, false},
		{"framing above floor", 10, 20000, 1000, 1000, func(a *openAIActivation) { a.FramingInputTokens = 5000 }, 62320, 2223200, false},
		{"framing overflow", 10, 20000, 1000, 1000, func(a *openAIActivation) { a.FramingInputTokens = math.MaxInt64 }, 0, 0, true},
		{"over ceiling", 10, 392193, 1000, 1000, nil, 0, 0, true},
		{"zero pages", 0, 0, 1, 1, nil, 0, 0, true},
		{"negative text", 10, -1, 1, 1, nil, 0, 0, true},
		{"overflow", 10, math.MaxInt64, 1, 1, nil, 0, 0, true},
		{"wrong recipe", 10, 1, 1, 1, func(a *openAIActivation) { a.RecipeSHA256 = hashLine([]byte("other")) }, 0, 0, true},
		{"wrong profile", 10, 1, 1, 1, func(a *openAIActivation) { a.AccountProfile = "other" }, 0, 0, true},
		{"wrong count", 10, 1, 1, 1, func(a *openAIActivation) { a.PageCount++ }, 0, 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			record := a
			if tc.change != nil {
				tc.change(&record)
			}
			bound, reserve, err := openAIAdmission(record, recipe, tc.pages, tc.vision, tc.instruction, tc.schema)
			if (err != nil) != tc.fail || (!tc.fail && (bound != tc.bound || reserve != tc.reserve)) {
				t.Fatalf("got %d %d %v", bound, reserve, err)
			}
		})
	}
}
