package build

import (
	"io"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func classifyOutput(out io.Writer, reg *registry.Registry) {
	gate, ok := out.(interface{ ClassifyFrameworksOutput(bool) })
	if !ok {
		return
	}
	private := len(reg.Frameworks) == 0
	for _, version := range reg.Frameworks {
		if version.Access != "free" {
			private = true
		}
	}
	gate.ClassifyFrameworksOutput(private)
}
