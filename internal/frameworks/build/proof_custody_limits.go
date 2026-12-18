//go:build frameworksproof

package build

import "strings"

func ocrMemberLimit(capture OCRCapture) func(string) (int64, bool) {
	if limiter, ok := capture.(interface{ MemberLimit(string) (int64, bool) }); ok {
		return limiter.MemberLimit
	}
	return func(string) (int64, bool) { return 0, false }
}

func snapshotMemberLimit(name string, ocrLimit func(string) (int64, bool)) int64 {
	if limit := privateInputLimit(name); limit >= 0 {
		return limit
	}
	if name == runModeFile {
		return 64
	}
	if strings.HasPrefix(name, "files/") {
		return maxProofSourceBytes
	}
	if strings.HasPrefix(name, "ocr/") {
		if limit, ok := ocrLimit(name); ok {
			return limit
		}
		return -1
	}
	switch name {
	case "sources/frameworks.yaml", "sources/frameworks-floors.yaml", "trachuan/floors.yaml", "trachuan/golden-review.yaml", "gap-kinds.json":
		return maxProofRegistryBytes
	case "trachuan/golden.csv", "trachuan/titles.csv", "gaps.jsonl":
		return maxProofConsumedBytes
	default:
		return -1
	}
}
