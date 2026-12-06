package taxonomy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

func ReadInheritanceReference(data []byte) (FrozenLabels, error) {
	var labels FrozenLabels
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&labels); err != nil {
		return FrozenLabels{}, fmt.Errorf("decode inheritance reference: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return FrozenLabels{}, fmt.Errorf("inheritance reference has trailing data")
	}
	if labels.Country == "" || labels.Release == "" || labels.Labeler == "" || labels.DrawRule != AdjudicatedDrawRule || len(labels.Articles) == 0 {
		return FrozenLabels{}, fmt.Errorf("invalid inheritance reference identity")
	}
	seen := map[ArticleID]bool{}
	for _, article := range labels.Articles {
		id := ArticleID{Key: article.Key, Anchor: article.Anchor}
		if id.Key == "" || id.Anchor == "" || seen[id] || !lowerHexSHA256(article.OwnTextSHA256) || !validReferenceCodes(article) {
			return FrozenLabels{}, fmt.Errorf("invalid or duplicate inheritance reference article")
		}
		seen[id] = true
	}
	return labels, nil
}

func validReferenceCodes(article LabelArticle) bool {
	if len(article.Codes) == 0 || article.Level2OnlyCodes != nil || article.ConfirmedEmpty || (article.NoNode && len(article.Codes) != 1) {
		return false
	}
	codes := map[string]bool{}
	for _, code := range article.Codes {
		if code == "" || codes[code] {
			return false
		}
		codes[code] = true
	}
	return true
}

func lowerHexSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, r := range value {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}
