package releasechange

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type decisionOccurrence struct {
	key, fingerprint, firstRel string
	semantics                  int
}

func decisionIdentity(d ReviewDecision) decisionOccurrence {
	return decisionOccurrence{d.Key, d.Fingerprint, d.FirstRel, d.Semantics}
}

func findingDecisionIdentity(f Finding) decisionOccurrence {
	return decisionOccurrence{f.Key, f.Fingerprint, f.FirstRel, f.Semantics}
}

func validateFrozenDecision(d ReviewDecision) error {
	if !observationID.MatchString(d.ID) || !validFindingHash(d.Key) || !validFindingHash(d.Fingerprint) || d.Semantics < 1 {
		return fmt.Errorf("invalid frozen decision")
	}
	if _, _, err := releaseOrder(d.FirstRel); err != nil {
		return err
	}
	return nil
}

func VerifyFindingReview(file FindingsFile, previous VerifiedFindingPredecessor, decisions []ReviewDecision) error {
	if strconv.IntSize != 64 || file.Schema != 3 || file.GapPolicy == nil || file.GapPolicy.Validate() != nil || len(file.GapPolicy.Migrations) != 1 {
		return fmt.Errorf("invalid finding review profile")
	}
	if _, _, err := releaseOrder(file.Bindings.Rel); err != nil {
		return err
	}
	if !validFindingHash(file.Bindings.DetectorRegistrySHA256) || !validFindingHash(file.Bindings.EvidenceRecipeSHA256) {
		return fmt.Errorf("invalid review profile bindings")
	}
	specs, err := reviewedSpecs(file.GapPolicy.Migrations[0].Mode, strings.TrimPrefix(file.Bindings.DetectorRegistrySHA256, "sha256:"), strings.TrimPrefix(file.Bindings.EvidenceRecipeSHA256, "sha256:"))
	if err != nil {
		return err
	}
	priorSpecs, err := previousSpecs(previous)
	if err != nil {
		return err
	}
	predecessorHash := "none"
	if previous.Schema == 0 {
		if previous.FindingsSHA256 != "none" {
			return fmt.Errorf("invalid absent predecessor digest")
		}
	} else {
		predecessorHash = "sha256:" + previous.FindingsSHA256
		if !validFindingHash(predecessorHash) {
			return fmt.Errorf("invalid verified predecessor digest")
		}
	}
	if file.Bindings.PredecessorRel != previous.Release || file.Bindings.PredecessorFindingsSHA256 != predecessorHash {
		return fmt.Errorf("finding predecessor differs from verified proof")
	}
	if previous.Release == "none" {
		if previous.Schema != 0 {
			return fmt.Errorf("invalid absent predecessor")
		}
	} else {
		order, orderErr := compareFindingReleases(previous.Release, file.Bindings.Rel)
		if orderErr != nil || order >= 0 {
			return fmt.Errorf("predecessor must precede release")
		}
	}
	if len(file.Detectors) != len(specs) {
		return fmt.Errorf("invalid detector coverage set")
	}
	for id, spec := range specs {
		counts, ok := file.Detectors[id]
		if !ok || !counts.Complete || counts.Severity != spec.Severity || counts.Observed < 0 || counts.NotObservable < 0 || counts.Excluded < 0 {
			return fmt.Errorf("invalid detector coverage count")
		}
	}
	prior := make(map[string]Finding, len(previous.Findings))
	for _, f := range previous.Findings {
		spec, ok := priorSpecs[f.Detector]
		if !ok {
			return fmt.Errorf("unknown predecessor detector")
		}
		if err = validateReviewFinding(f, spec, previous.Release, previous.Schema); err != nil {
			return err
		}
		if f.Carried {
			order, compareErr := compareFindingReleases(f.FirstRel, previous.Release)
			if compareErr != nil || order >= 0 {
				return fmt.Errorf("invalid prior carried occurrence")
			}
		}
		if _, exists := prior[f.Key]; exists {
			return fmt.Errorf("duplicate predecessor key")
		}
		prior[f.Key] = f
	}
	if decisions == nil || len(decisions) > 20000 {
		return fmt.Errorf("invalid frozen decisions")
	}
	byOccurrence := make(map[decisionOccurrence]ReviewDecision, len(decisions))
	lastID := ""
	for _, decision := range decisions {
		if err = validateFrozenDecision(decision); err != nil {
			return err
		}
		identity := decisionIdentity(decision)
		if decision.ID <= lastID {
			return fmt.Errorf("unsorted frozen decisions")
		}
		if _, exists := byOccurrence[identity]; exists {
			return fmt.Errorf("duplicate frozen decision")
		}
		lastID, byOccurrence[identity] = decision.ID, decision
	}
	if file.Findings == nil || file.Unmatched == nil {
		return fmt.Errorf("missing finding lists")
	}
	newKeys, err := coverageFindingKeys(file.New)
	if err != nil {
		return err
	}
	goneKeys, err := coverageFindingKeys(file.Gone)
	if err != nil {
		return err
	}
	carriedKeys, err := coverageFindingKeys(file.Carried)
	if err != nil {
		return err
	}
	seen := make(map[string]bool, len(file.Findings))
	expectedNew, expectedCarried, used := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, finding := range file.Findings {
		spec, ok := specs[finding.Detector]
		if !ok {
			return fmt.Errorf("unknown current detector")
		}
		if err = validateReviewFinding(finding, spec, file.Bindings.Rel, 3); err != nil {
			return err
		}
		if seen[finding.Key] {
			return fmt.Errorf("duplicate current finding")
		}
		seen[finding.Key] = true
		old, hasOld := prior[finding.Key]
		if finding.Carried {
			if !hasOld || finding.Detector == "knowledge_stale" || finding.Fingerprint != old.Fingerprint || finding.Semantics != old.Semantics || finding.FirstRel != old.FirstRel {
				return fmt.Errorf("carried finding differs from predecessor")
			}
			expectedCarried[finding.Key] = true
		} else {
			expectedRel := file.Bindings.Rel
			if hasOld && finding.Fingerprint == old.Fingerprint && finding.Semantics == old.Semantics {
				expectedRel = old.FirstRel
			}
			if finding.FirstRel != expectedRel {
				return fmt.Errorf("finding occurrence differs from predecessor")
			}
			if expectedRel == file.Bindings.Rel {
				expectedNew[finding.Key] = true
			}
		}
		decision, matched := byOccurrence[findingDecisionIdentity(finding)]
		wantStatus := "open"
		if matched {
			wantStatus = "accepted"
			used[decision.ID] = true
		}
		if finding.Status != wantStatus {
			return fmt.Errorf("finding status differs from frozen decision")
		}
	}
	expectedGone := map[string]bool{}
	for key := range prior {
		if !seen[key] {
			expectedGone[key] = true
		}
	}
	if !equalCoverageKeys(newKeys, expectedNew) || !equalCoverageKeys(goneKeys, expectedGone) || !equalCoverageKeys(carriedKeys, expectedCarried) {
		return fmt.Errorf("finding predecessor accounting differs")
	}
	unmatched := make([]ReviewDecision, 0, len(decisions))
	for _, decision := range decisions {
		if !used[decision.ID] {
			unmatched = append(unmatched, decision)
		}
	}
	for _, decision := range file.Unmatched {
		if err = validateFrozenDecision(decision); err != nil {
			return err
		}
	}
	if !slices.Equal(file.Unmatched, unmatched) {
		return fmt.Errorf("unmatched decisions differ")
	}
	return nil
}

func equalCoverageKeys(left, right map[string]bool) bool {
	if len(left) != len(right) {
		return false
	}
	for key := range left {
		if !right[key] {
			return false
		}
	}
	return true
}
