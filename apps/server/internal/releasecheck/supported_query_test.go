package releasecheck

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/embedding"
)

func TestDescribeSupportedQuery_UsesTheStdinRecipeAndAuthVersion(t *testing.T) {
	recipe := embedding.TestRecipe()
	input := encodeJSON(t, map[string]any{"recipe": recipe, "sha256": recipe.Hash()})
	report, err := DescribeSupportedQuery(t.Context(), bytes.NewReader(input), 7)
	if err != nil {
		t.Fatal(err)
	}
	if report.RunningQuery != (embedding.Report{ProtocolVersion: 1, RecipeHash: recipe.Hash(), Recipe: recipe}) || report.DenseQueryHash != embedding.QueryRecipe1().Hash() || report.AuthSchemaVersion == nil || *report.AuthSchemaVersion != 7 || report.ChangesProjection != nil {
		t.Fatalf("unexpected stdin description: %+v", report)
	}
}

func TestDescribeSupportedQuery_RefusesInvalidInput(t *testing.T) {
	valid := string(sharedFixture(t, "query-description.json"))
	recipe := embedding.QueryRecipe1()
	hash := recipe.Hash()
	replace := func(old, new string) string {
		t.Helper()
		if !strings.Contains(valid, old) {
			t.Fatalf("fixture lacks %q", old)
		}
		return strings.Replace(valid, old, new, 1)
	}
	cases := map[string]string{
		"empty":                      "",
		"null":                       "null",
		"array":                      "[]",
		"empty object":               "{}",
		"missing hash":               `{"recipe":` + string(encodeJSON(t, recipe)) + `}`,
		"missing recipe":             `{"sha256":"` + hash + `"}`,
		"extra field":                replace(`{"recipe"`, `{"extra":1,"recipe"`),
		"duplicate hash":             replace(`"sha256"`, `"sha256":"`+hash+`","sha256"`),
		"duplicate recipe field":     replace(`"model"`, `"model":"x","model"`),
		"unknown recipe field":       replace(`"model"`, `"extra":"x","model"`),
		"extra numeric recipe field": replace(`"model"`, `"extra":0,"model"`),
		"missing recipe field":       replace(`"pooling":"cls",`, ``),
		"missing zero recipe field":  replace(`,"truncation":false`, ``),
		"null recipe field":          replace(`"pooling":"cls"`, `"pooling":null`),
		"float dimensions":           replace(`"dimensions":1024`, `"dimensions":1024.0`),
		"string dimensions":          replace(`"dimensions":1024`, `"dimensions":"1024"`),
		"numeric special tokens":     replace(`"special_tokens":true`, `"special_tokens":1`),
		"hash of another recipe":     replace(hash, embedding.TestRecipe().Hash()),
		"uppercase hash":             replace(hash, strings.ToUpper(hash)),
		"hash as a number":           replace(`"`+hash+`"`, `1`),
		"changed recipe":             replace(`"pooling":"cls"`, `"pooling":"mean"`),
		"trailing value":             valid + "{}",
		"two documents":              valid + valid,
		"invalid UTF-8":              replace(`"pooling":"cls"`, "\"pooling\":\"cls\xff\""),
		"oversized":                  valid + strings.Repeat(" ", queryDescriptionLimit),
		"recipe as a string":         `{"recipe":"x","sha256":"` + hash + `"}`,
		"recipe as null":             `{"recipe":null,"sha256":"` + hash + `"}`,
		"truncated":                  valid[:len(valid)/2],
		"nonfinite":                  replace(`"dimensions":1024`, `"dimensions":NaN`),
		"array instead of a value":   replace(`"dimensions":1024`, `"dimensions":[1024]`),
	}
	for name, input := range cases {
		if _, err := DescribeSupportedQuery(t.Context(), strings.NewReader(input), fixtureAuthSchemaVersion); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := DescribeSupportedQuery(t.Context(), strings.NewReader(valid), 0); err == nil {
		t.Error("accepted a zero auth schema version")
	}
	if _, err := DescribeSupportedQuery(t.Context(), strings.NewReader(valid+"\n \n"), fixtureAuthSchemaVersion); err != nil {
		t.Errorf("refused trailing whitespace: %v", err)
	}
}

func TestDescribeSupportedQuery_RejectsUnpairedSurrogate(t *testing.T) {
	valid := string(sharedFixture(t, "query-description.json"))
	recipe := embedding.QueryRecipe1()
	oldHash := recipe.Hash()
	recipe.Pooling = "�"
	bad := strings.Replace(valid, `"pooling":"cls"`, `"pooling":"\ud800"`, 1)
	bad = strings.Replace(bad, oldHash, recipe.Hash(), 1)
	if _, err := DescribeSupportedQuery(t.Context(), strings.NewReader(bad), fixtureAuthSchemaVersion); err == nil {
		t.Fatal("accepted unpaired surrogate")
	}
}

func TestDescribeSupportedQuery_StopsWhenTheCommandContextEnds(t *testing.T) {
	reader, writer := io.Pipe()
	t.Cleanup(func() { _ = writer.Close() })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := DescribeSupportedQuery(ctx, reader, fixtureAuthSchemaVersion); !errors.Is(err, context.Canceled) {
		t.Fatalf("open stdin outlived the command context: %v", err)
	}
}
