package releasechange

import "danny.vn/trachuan/apps/corpus/internal/stage"

func RefuseUnsupportedGapPolicy(policy *stage.GapPolicy, schema int) error {
	if policy != nil || schema == 3 {
		return refuse("gap policy verification not supported yet")
	}
	return nil
}

func validGapStage(name string) bool {
	switch name {
	case "discover", "expand", "fetch", "extract", "relate", "chunk", "embed", "build", "eval":
		return true
	default:
		return false
	}
}
