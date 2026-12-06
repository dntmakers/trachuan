package extract

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage"
)

func TestRecipe_ComponentV2Distinct(t *testing.T) {
	s := New()
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte("[]")))
	snapshot := stage.Snapshot{ExtractRecordContract: stage.ExtractRecordComponentsV2, DOCXAppendices: &stage.DOCXAppendixDeclaration{RegistryYAML: "[]", RegistrySHA256: registryHash, BodyRecipeSHA256: s.BodyRecipeHashV2(), ParserRecipeSHA256: strings.Repeat("b", 64)}}
	if got := s.BodyRecipeHashV2(); got != "6734d742c82587dc7a470926a563e3ee013dde0da6aa7c2ebe64a521821b0ccf" {
		t.Fatalf("v2 body recipe=%s", got)
	}
	got := s.Recipe(snapshot)
	if got == "" || s.BodyRecipeHashV2() == s.BodyRecipeHash() {
		t.Fatal("v2 recipe is missing or aliases v1")
	}
	snapshot.DOCXAppendices.BodyRecipeSHA256 = s.BodyRecipeHash()
	if s.Recipe(snapshot) != "" {
		t.Fatal("v2 accepted v1 body recipe")
	}
}

func TestRecipe_LegacyPins(t *testing.T) {
	for _, tc := range []struct{ contract, digest string }{
		{stage.ExtractRecordLegacy, "88fbe0aa91d42f5161ea30f946522a9a9defcda24b6b444f89a0dec01b596abf"},
		{stage.ExtractRecordV1, "272223b5d069db0f5e13701930481b986985863d6b868fc6ab2dd49ebdf4c24e"},
	} {
		if got := New().Recipe(stage.Snapshot{ExtractRecordContract: tc.contract}); got != tc.digest {
			t.Fatalf("contract %s recipe %s", tc.contract, got)
		}
	}
}

func TestRecipe_ComponentDeclarationBinding(t *testing.T) {
	s := New()
	registry := "[]\n"
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte(registry)))
	snapshot := stage.Snapshot{ExtractRecordContract: stage.ExtractRecordComponents, DOCXAppendices: &stage.DOCXAppendixDeclaration{RegistryYAML: registry, RegistrySHA256: registryHash, BodyRecipeSHA256: s.BodyRecipeHash(), ParserRecipeSHA256: strings.Repeat("b", 64)}}
	got := s.Recipe(snapshot)
	want := stage.RecipeHash("extract", "tree/1", "html-transcription/1", "textparse/8", "heading-only/1", "ocr-store/2", ReleaseChecker, "vision-ocr/builtin-latest", "vision-ocr/builtin-latest/poppler-200", "vision-ocr/builtin-latest/poppler-200-jpeg", "vn:vbpl:1200", "holds Sắc lệnh 14/SL of 1951-05-01; VBPL record error; checked 2026-11-12", stage.ExtractRecordComponents, registryHash, s.BodyRecipeHash(), strings.Repeat("b", 64))
	if got != want {
		t.Fatalf("recipe=%q want=%q", got, want)
	}
	snapshot.DOCXAppendices.ParserRecipeSHA256 = strings.Repeat("c", 64)
	if next := s.Recipe(snapshot); next == got || next == "" {
		t.Fatalf("parser hash did not change recipe: %q", next)
	}
	snapshot.DOCXAppendices.BodyRecipeSHA256 = strings.Repeat("a", 64)
	if s.Recipe(snapshot) != "" {
		t.Fatal("accepted wrong body recipe")
	}
}
