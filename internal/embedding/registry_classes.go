package embedding

import (
	"fmt"
	"regexp"
)

type proofTarget struct{ side, platform string }

var languagePattern = regexp.MustCompile(`^([a-z]+ (?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*))\.(?:0|[1-9][0-9]*)$`)

func resolveClasses(listed []registryClass, byID map[string]Pair) (map[string]string, error) {
	classes := map[string]string{}
	claim := func(id, reference string) error {
		if _, ok := classes[id]; ok {
			return broken(ruleClassOverlap, "pair %s appears twice", quoted(id))
		}
		classes[id] = reference
		return nil
	}
	for _, class := range listed {
		reference, err := selectPair(byID, class.Reference)
		if err != nil {
			return nil, fmt.Errorf("class reference: %w", err)
		}
		if err = claim(reference.ID, reference.ID); err != nil {
			return nil, err
		}
		if err = checkDigest("fixture_sha256", class.FixtureSHA256); err != nil {
			return nil, fmt.Errorf("class %s: %w", quoted(reference.ID), err)
		}
		if len(class.Members) == 0 {
			return nil, broken(ruleNoMembers, "class %s", quoted(reference.ID))
		}
		for _, listedMember := range class.Members {
			member, memberErr := selectPair(byID, listedMember.Pair)
			if memberErr != nil {
				return nil, fmt.Errorf("class %s member: %w", quoted(reference.ID), memberErr)
			}
			if err = claim(member.ID, reference.ID); err != nil {
				return nil, err
			}
			if !languagePatchOnly(reference.Document, member.Document) || !languagePatchOnly(reference.Query, member.Query) {
				return nil, broken(ruleLanguagePatch, "class %s: member %s differs by more", quoted(reference.ID), quoted(member.ID))
			}
			if err = checkProofs(reference, member, listedMember.Proofs); err != nil {
				return nil, fmt.Errorf("class %s: member %s: %w", quoted(reference.ID), quoted(member.ID), err)
			}
		}
	}
	return classes, nil
}

func languagePatchOnly(reference, member Recipe) bool {
	if reference == member {
		return true
	}
	referenceLine := languagePattern.FindStringSubmatch(reference.Language)
	memberLine := languagePattern.FindStringSubmatch(member.Language)
	if referenceLine == nil || memberLine == nil || referenceLine[1] != memberLine[1] {
		return false
	}
	member.Language = reference.Language
	return reference == member
}

func checkProofs(reference, member Pair, proofs []registryProof) error {
	required := map[proofTarget]bool{}
	if reference.hashes.Document != member.hashes.Document {
		required[proofTarget{"document", "darwin-arm64"}] = true
	}
	if reference.hashes.Query != member.hashes.Query {
		required[proofTarget{"query", "darwin-arm64"}] = true
		required[proofTarget{"query", "linux-arm64"}] = true
	}
	for _, proof := range proofs {
		target := proofTarget{proof.Side, proof.Platform}
		if !required[target] {
			return broken(ruleProofSurplus, "side %s, platform %s", quoted(proof.Side), quoted(proof.Platform))
		}
		if err := checkDigest("proof sha256", proof.SHA256); err != nil {
			return err
		}
		delete(required, target)
	}
	if len(required) != 0 {
		return broken(ruleProofMissing, "%d required proofs are absent", len(required))
	}
	return nil
}
