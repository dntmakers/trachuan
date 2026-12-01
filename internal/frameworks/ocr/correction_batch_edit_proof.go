package ocr

import "errors"

func validateCorrectionBatchEdits(pages []bundlePage, findings []checkFinding, edits []correctionEdit) error {
	byPage := make(map[int][]checkFinding)
	for _, finding := range findings {
		if finding.Page < 1 || finding.Page > len(pages) {
			return errors.New("invalid correction finding page")
		}
		byPage[finding.Page] = append(byPage[finding.Page], finding)
	}
	groups := make(map[int][]correctionEdit)
	for _, edit := range edits {
		if edit.Page < 1 || edit.Page > len(pages) {
			return errors.New("invalid correction edit page")
		}
		groups[edit.Page] = append(groups[edit.Page], edit)
	}
	for page, group := range groups {
		mapped := make(map[string]string, len(byPage[page]))
		localFindings := make([]checkFinding, 0, len(byPage[page]))
		for _, finding := range byPage[page] {
			original, err := findingDigest(finding)
			if err != nil {
				return err
			}
			finding.Page = 1
			local, err := findingDigest(finding)
			if err != nil {
				return err
			}
			mapped[original] = local
			localFindings = append(localFindings, finding)
		}
		for i := range group {
			local, ok := mapped[group[i].FindingSHA256]
			if !ok {
				return errors.New("invalid correction finding")
			}
			group[i].Page = 1
			group[i].FindingSHA256 = local
		}
		localPage := pages[page-1]
		localPage.Page = 1
		if _, _, _, err := proveCorrectionEditsMode([]bundlePage{localPage}, localFindings, group, false); err != nil {
			return err
		}
	}
	return nil
}
