package pgrestore

import "testing"

func TestFilterLaw_RejectsMetadataEntries(t *testing.T) {
	for _, kind := range []string{"COMMENT", "ACL", "DEFAULT ACL", "SECURITY LABEL"} {
		t.Run(kind, func(t *testing.T) {
			_, err := FilterLaw("1; 0 0 "+kind+" public value owner\n", nil)
			if err == nil {
				t.Fatal("metadata entry accepted")
			}
		})
	}
}
