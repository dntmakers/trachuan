package cli

import (
	"slices"
	"strings"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func IsFrameworksProof(args []string) bool {
	for _, arg := range args {
		if !strings.HasPrefix(arg, "-") {
			return arg == "proof"
		}
	}
	return false
}

func isFrameworkCommand(word string) bool {
	return slices.Contains([]string{"build", "check-links", "draft-links", "export", "release-row", "import-titles", "check-titles", "edges", "ocr", "ocr-activate"}, word)
}

func isFrameworkEdition(args []string) bool {
	return len(args) == 2 && args[0] != "embed" && !isFrameworkCommand(args[0]) && registry.ValidCode(args[0]) && registry.ValidVersion(args[1])
}
