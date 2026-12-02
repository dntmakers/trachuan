package serve

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHitLabel_OnlyWithReturnedText(t *testing.T) {
	for _, tc := range []struct {
		title, snippet, want string
	}{{"", "", ""}, {"Invented title", "", "ocr"}, {"", "Invented text", "ocr"}} {
		hit := Hit{TitleOriginal: tc.title, Snippet: tc.snippet}
		labelHit(&hit, "ocr")
		require.Equal(t, tc.want, hit.TextSource, "%q %q", tc.title, tc.snippet)
	}
}
