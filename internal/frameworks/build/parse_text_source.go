package build

import "danny.vn/trachuan/internal/frameworks/registry"

func catalogTextSource(file registry.File, ocrPages bool, decision OCRGateDecision) string {
	switch {
	case ocrPages && decision.Admitted && decision.Corrected:
		return "ocr_agent_corrected"
	case ocrPages:
		return "ocr"
	case file.Role == "text" && file.Format == "pdf":
		return "pdf_text"
	default:
		return "structured"
	}
}
