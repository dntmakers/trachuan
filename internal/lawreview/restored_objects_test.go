package lawreview

import (
	"strings"
	"testing"
)

func TestTOCObjects_RejectsAmbiguousIdentifier(t *testing.T) {
	_, err := tocObjects("1; 1259 1 TABLE public name with spaces owner\n")
	if err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("ambiguous identifier: %v", err)
	}
}

func TestTOCObjects_IdentifiesTablesAndSequences(t *testing.T) {
	input := "1; 1259 1 TABLE public document owner\n2; 1259 2 INDEX public document_idx owner\n3; 2606 3 CONSTRAINT public document document_pkey owner\n4; 1259 4 SEQUENCE public seq owner\n5; 0 4 SEQUENCE SET public seq owner\n"
	got, err := tocObjects(input)
	if err != nil || len(got) != 2 {
		t.Fatalf("objects=%+v error=%v", got, err)
	}
	if got[0].Kind != "TABLE" || got[0].Name != "document" || got[1].Kind != "SEQUENCE" || got[1].Name != "seq" {
		t.Fatalf("relations %+v", got)
	}
}
