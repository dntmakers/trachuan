package cli

import (
	"bytes"
	"context"
	"testing"
)

func TestFrameworkOCR_OfflineCommands(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want int
	}{
		{[]string{"frameworks", "ocr", "init"}, 2},
		{[]string{"frameworks", "ocr", "init", "--work-root", "relative"}, 1},
		{[]string{"frameworks", "ocr", "--abandon", "invalid"}, 1},
		{[]string{"frameworks", "ocr", "example", "2025"}, 2},
	} {
		var out, errout bytes.Buffer
		if got := Run(context.Background(), tc.args, &out, &errout); got != tc.want {
			t.Errorf("args=%v status=%d want=%d", tc.args, got, tc.want)
		}
	}
}
