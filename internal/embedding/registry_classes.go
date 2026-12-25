package embedding

import (
	"errors"
	"fmt"
	"regexp"
)

type proofTarget struct{ side, platform string }

var languagePattern = regexp.MustCompile(`^([a-z]+ (?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*))\.(?:0|[1-9][0-9]*)$`)

func resolveClasses(listed []registryClass, byID map[string]Pair) (map[string]string, error) {
	classes := map[string]string{}
	claim := func(id, reference string) error {
		if _, ok := classes[id]; ok {
			return fmt.Errorf("overlapping classes: pair %s appears twice", id)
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
		if !digestPattern.MatchString(class.FixtureSHA256) {
			return nil, fmt.Errorf("class %s: fixture hash is not a digest", reference.ID)
		}
		if len(class.Members) == 0 {
			return nil, fmt.Errorf("class %s has no members", reference.ID)
		}
		for _, listedMember := range class.Members {
			member, memberErr := selectPair(byID, listedMember.Pair)
			if memberErr != nil {
				return nil, fmt.Errorf("class %s member: %w", reference.ID, memberErr)
			}
			if err = claim(member.ID, reference.ID); err != nil {
				return nil, err
			}
			if !languagePatchOnly(reference.Document, member.Document) || !languagePatchOnly(reference.Query, member.Query) {
				return nil, fmt.Errorf("class %s: member %s differs by more than a language patch", reference.ID, member.ID)
			}
			if err = checkProofs(reference, member, listedMember.Proofs); err != nil {
				return nil, fmt.Errorf("class %s: member %s: %w", reference.ID, member.ID, err)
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
			return fmt.Errorf("proof set has a surplus %q proof for %q", proof.Side, proof.Platform)
		}
		if !digestPattern.MatchString(proof.SHA256) {
			return errors.New("proof hash is not a digest")
		}
		delete(required, target)
	}
	if len(required) != 0 {
		return fmt.Errorf("proof set lacks %d required proofs", len(required))
	}
	return nil
}
