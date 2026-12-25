package retrieval

import (
	"bytes"
	"testing"
)

func TestDecodeDenseRecipe_RejectsExtraNumber(t *testing.T) {
	raw := []byte(`{"version":1,"model":"x","dimensions":1,"document":{},"document_hash":"","query":{},"query_hash":"","extra":0.50000000000000001}`)
	if _, err := DecodeDenseRecipe(raw); err == nil {
		t.Fatal("accepted extra number")
	}
}

func TestDecodeRecipe_RejectsInexactNumbers(t *testing.T) {
	raw, err := Recipe2().JSON()
	if err != nil {
		t.Fatal(err)
	}
	bad := bytes.Replace(raw, []byte(`"lexical_weight":0.5`), []byte(`"lexical_weight":0.50000000000000001`), 1)
	if bytes.Equal(raw, bad) {
		t.Fatal("missing lexical weight")
	}
	if _, err = DecodeRecipe(bad); err == nil {
		t.Fatal("accepted inexact weight")
	}
}
