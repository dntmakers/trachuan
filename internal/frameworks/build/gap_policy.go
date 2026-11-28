package build

import (
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"fmt"
)

type gapRule = steprecipe.GapRule

func gapKinds() map[string]gapRule { return steprecipe.GapKinds() }

func classifyGap(kind, access string) (string, bool, error) {
	rule, ok := gapKinds()[kind]
	if !ok {
		return "", false, fmt.Errorf("unknown gap kind")
	}
	if access != "free" && access != "licensed" {
		return "", false, fmt.Errorf("unknown gap access")
	}
	return rule.Class, rule.Blocking == "always" || rule.Blocking == "licensed" && access == "licensed", nil
}
