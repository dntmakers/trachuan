package linkcheck

import (
	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/knowledge"
	"danny.vn/trachuan/internal/lawreview"
)

const placeholderSHA256 = "sha256:0000000000000000000000000000000000000000000000000000000000000000"

func placeholderTargetDepends() knowledge.ProvisionDepends {
	return knowledge.ProvisionDepends{
		NumberNorm:    "",
		TextSource:    validTextSources[0],
		TextSHA256:    placeholderSHA256,
		HeadingSHA256: placeholderSHA256,
		Ancestors:     []knowledge.Ancestor{},
	}
}

func CompleteDraft(draft knowledge.ControlLawLink, controls Controls, pt lawinput.ProjectedTarget) knowledge.ControlLawLink {
	completed := draft
	completed.Contract = knowledge.ContractVersion
	_, controlSHA, ok := controls.Lookup(draft.Control)
	if !ok {
		completed.ControlSHA256 = placeholderSHA256
		completed.TargetDepends = placeholderTargetDepends()
		completed.TargetOwnSHA256 = placeholderSHA256
		return completed
	}
	completed.ControlSHA256 = controlSHA
	dep, ownSHA, staleReason := lawreview.BuildTargetDepends(draft.TargetKey, draft.TargetAnchor, toTargetFacts(pt))
	if staleReason != "" {
		dep = placeholderTargetDepends()
		ownSHA = placeholderSHA256
	}
	completed.TargetDepends = dep
	completed.TargetOwnSHA256 = ownSHA
	return completed
}
