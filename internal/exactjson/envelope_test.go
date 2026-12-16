package exactjson

import (
	"fmt"
	"strings"
	"testing"
)

func TestRecordEnvelopeRecipeDepth(t *testing.T) {
	rows := []struct {
		name, format string
		bound        int
		path         []string
		nullable     bool
	}{
		{"build", `{"chunk_recipe":%s}`, 10000, []string{"chunk_recipe"}, true},
		{"release row", `{"chunk_recipe":%s}`, 10000, []string{"chunk_recipe"}, false},
		{"signed manifest", `{"recipes":{"chunk":%s}}`, 900, []string{"recipes", "chunk"}, false},
		{"capsule", `{"recipes":{"chunk":%s}}`, 64, []string{"recipes", "chunk"}, false},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			for _, tc := range []struct {
				arrays int
				valid  bool
			}{{63, true}, {64, false}} {
				recipe := `{"nested":` + strings.Repeat("[", tc.arrays) + `0` + strings.Repeat("]", tc.arrays) + `}`
				err := CheckRecipeEnvelope([]byte(fmt.Sprintf(row.format, recipe)), row.bound, row.nullable, row.path)
				if (err == nil) != tc.valid {
					t.Errorf("arrays=%d err=%v", tc.arrays, err)
				}
			}
		})
	}
	for _, row := range []struct {
		name   string
		bound  int
		accept bool
	}{{"build", 10000, true}, {"release row", 10000, true}, {"report", 1000, true}, {"calibration", 10000, true}, {"signed manifest", 900, true}, {"capsule", 64, false}} {
		t.Run(row.name+" outside recipe", func(t *testing.T) {
			raw := []byte(`{"outside":` + strings.Repeat("[", 70) + `0` + strings.Repeat("]", 70) + `}`)
			err := CheckRecipeEnvelope(raw, row.bound, false, []string{"recipe"})
			if (err == nil) != row.accept {
				t.Fatalf("error %v", err)
			}
		})
	}
}
