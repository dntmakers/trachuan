package pgrestore

import "testing"

func TestFilterLaw_RejectsFunctionsAndAllowsKnownExtensions(t *testing.T) {
	if _, err := FilterList("1; 0 0 FUNCTION public evil() builder\n", nil); err == nil {
		t.Fatal("accepted function")
	}
	got, err := FilterList("1; 0 0 EXTENSION - vector builder\n2; 0 0 TABLE public document builder\n", nil)
	if err != nil || got != "2; 0 0 TABLE public document builder\n" {
		t.Fatalf("filtered %q: %v", got, err)
	}
}
