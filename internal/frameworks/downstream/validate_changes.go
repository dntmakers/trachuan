package downstream

import (
	"fmt"
	"slices"
)

func ValidateChangesHeader(h ChangesHeader) error {
	if h.Version != FormatVersion {
		return fmt.Errorf("unsupported changes version %d", h.Version)
	}
	if !validFrameworksRel(h.Rel) {
		return fmt.Errorf("invalid changes rel %q", h.Rel)
	}
	if h.Baseline {
		if h.Previous != nil {
			return fmt.Errorf("baseline changes must have null previous")
		}
		return nil
	}
	if h.Previous == nil {
		return fmt.Errorf("non-baseline changes requires previous")
	}
	if !validFrameworksRel(h.Previous.Rel) || h.Previous.Rel == h.Rel {
		return fmt.Errorf("invalid previous rel %q", h.Previous.Rel)
	}
	if !sha256Pattern.MatchString(h.Previous.IdentitySHA256) {
		return fmt.Errorf("invalid previous identity_sha256")
	}
	return nil
}

func validateFieldSet(fields []string, allowed []string) error {
	if len(fields) == 0 {
		return fmt.Errorf("empty fields set")
	}
	for i, field := range fields {
		if !slices.Contains(allowed, field) {
			return fmt.Errorf("unknown changed field %q", field)
		}
		if i > 0 && fields[i-1] >= field {
			return fmt.Errorf("fields must be strictly sorted and unique")
		}
	}
	return nil
}

func ValidateChangeRecord(r ChangeRecord) error {
	versionFields := []string{"access", "language", "licence_kind", "licence_url", "name", "ordinal", "publisher", "released"} //nolint:misspell // Field names match design.
	controlFields := []string{"control_kind", "ordinal", "parent", "status", "text", "title"}
	edgeFields := []string{"evidence", "resolved"}

	noLineage := r.VersionSuccessor == nil && r.VersionPredecessor == nil && r.ControlSuccessor == nil && r.ControlPredecessor == nil && r.Change == ""
	noEdge := r.EdgeKind == "" && r.From == nil && r.To == nil && r.Relation == "" && r.Source == ""

	switch r.Kind {
	case ChangeVersionAdded, ChangeVersionRemoved:
		if r.VersionID == nil || !validVersionKey(*r.VersionID) {
			return fmt.Errorf("invalid %s id", r.Kind)
		}
		if r.ControlID != nil || len(r.Fields) > 0 || r.Access != nil || !noLineage || !noEdge {
			return fmt.Errorf("unexpected fields on %s", r.Kind)
		}
	case ChangeVersionChanged:
		if r.VersionID == nil || !validVersionKey(*r.VersionID) {
			return fmt.Errorf("invalid version_changed id")
		}
		if r.ControlID != nil || !noLineage || !noEdge {
			return fmt.Errorf("unexpected fields on version_changed")
		}
		if err := validateFieldSet(r.Fields, versionFields); err != nil {
			return err
		}
		hasAccess := slices.Contains(r.Fields, "access")
		if hasAccess {
			if r.Access == nil || !validAccess(r.Access.Before) || !validAccess(r.Access.After) || r.Access.Before == r.Access.After {
				return fmt.Errorf("invalid version_changed access")
			}
		} else if r.Access != nil {
			return fmt.Errorf("unexpected access field on version_changed")
		}
	case ChangeControlAdded, ChangeControlRemoved:
		if r.ControlID == nil || !validControlKey(*r.ControlID) {
			return fmt.Errorf("invalid %s id", r.Kind)
		}
		if r.VersionID != nil || len(r.Fields) > 0 || r.Access != nil || !noLineage || !noEdge {
			return fmt.Errorf("unexpected fields on %s", r.Kind)
		}
	case ChangeControlChanged:
		if r.ControlID == nil || !validControlKey(*r.ControlID) {
			return fmt.Errorf("invalid control_changed id")
		}
		if r.VersionID != nil || r.Access != nil || !noLineage || !noEdge {
			return fmt.Errorf("unexpected fields on control_changed")
		}
		if err := validateFieldSet(r.Fields, controlFields); err != nil {
			return err
		}
	case ChangeVersionSuperseded, ChangeVersionAmended:
		if r.VersionSuccessor == nil || r.VersionPredecessor == nil || !validVersionKey(*r.VersionSuccessor) || !validVersionKey(*r.VersionPredecessor) || *r.VersionSuccessor == *r.VersionPredecessor {
			return fmt.Errorf("invalid %s keys", r.Kind)
		}
		if r.Change != LineageAdded && r.Change != LineageRemoved {
			return fmt.Errorf("invalid %s change %q", r.Kind, r.Change)
		}
		if r.VersionID != nil || r.ControlID != nil || len(r.Fields) > 0 || r.Access != nil || r.ControlSuccessor != nil || r.ControlPredecessor != nil || !noEdge {
			return fmt.Errorf("unexpected fields on %s", r.Kind)
		}
	case ChangeControlSuperseded, ChangeControlAmended:
		if r.ControlSuccessor == nil || r.ControlPredecessor == nil || !validControlKey(*r.ControlSuccessor) || !validControlKey(*r.ControlPredecessor) || *r.ControlSuccessor == *r.ControlPredecessor {
			return fmt.Errorf("invalid %s keys", r.Kind)
		}
		if r.Change != LineageAdded && r.Change != LineageRemoved {
			return fmt.Errorf("invalid %s change %q", r.Kind, r.Change)
		}
		if r.VersionID != nil || r.ControlID != nil || len(r.Fields) > 0 || r.Access != nil || r.VersionSuccessor != nil || r.VersionPredecessor != nil || !noEdge {
			return fmt.Errorf("unexpected fields on %s", r.Kind)
		}
	case ChangeEdgeAdded, ChangeEdgeRemoved:
		if r.From == nil || r.To == nil {
			return fmt.Errorf("missing endpoints on %s", r.Kind)
		}
		if err := validateEdgeKey(r.EdgeKind, *r.From, *r.To, r.Relation, r.Source); err != nil {
			return err
		}
		if r.VersionID != nil || r.ControlID != nil || len(r.Fields) > 0 || r.Access != nil || !noLineage {
			return fmt.Errorf("unexpected fields on %s", r.Kind)
		}
	case ChangeEdgeChanged:
		if r.From == nil || r.To == nil {
			return fmt.Errorf("missing endpoints on edge_changed")
		}
		if err := validateEdgeKey(r.EdgeKind, *r.From, *r.To, r.Relation, r.Source); err != nil {
			return err
		}
		if r.VersionID != nil || r.ControlID != nil || r.Access != nil || !noLineage {
			return fmt.Errorf("unexpected fields on edge_changed")
		}
		if err := validateFieldSet(r.Fields, edgeFields); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown change kind %q", r.Kind)
	}
	return nil
}

type versionLineageIdentity struct {
	kind        string
	successor   VersionKey
	predecessor VersionKey
}

type controlLineageIdentity struct {
	kind        string
	successor   ControlKey
	predecessor ControlKey
}

func ValidateChanges(ch Changes) error {
	if err := ValidateChangesHeader(ch.Header); err != nil {
		return err
	}
	if ch.Header.Baseline && len(ch.Records) > 0 {
		return fmt.Errorf("baseline changes must have zero records")
	}
	versionOps := map[VersionKey]bool{}
	controlOps := map[ControlKey]bool{}
	edgeOps := map[edgeOrderKey]bool{}
	versionLineageOps := map[versionLineageIdentity]bool{}
	controlLineageOps := map[controlLineageIdentity]bool{}
	for _, r := range ch.Records {
		if err := ValidateChangeRecord(r); err != nil {
			return err
		}
		switch r.Kind {
		case ChangeVersionAdded, ChangeVersionRemoved, ChangeVersionChanged:
			if versionOps[*r.VersionID] {
				return fmt.Errorf("conflicting or duplicate version change for %s:%s", r.VersionID.Code, r.VersionID.Version)
			}
			versionOps[*r.VersionID] = true
		case ChangeControlAdded, ChangeControlRemoved, ChangeControlChanged:
			if controlOps[*r.ControlID] {
				return fmt.Errorf("conflicting or duplicate control change for %s:%s#%s", r.ControlID.Code, r.ControlID.Version, r.ControlID.Citation)
			}
			controlOps[*r.ControlID] = true
		case ChangeEdgeAdded, ChangeEdgeRemoved, ChangeEdgeChanged:
			ek := makeEdgeOrderKey(*r.From, *r.To, r.Relation, r.Source)
			if edgeOps[ek] {
				return fmt.Errorf("conflicting or duplicate edge change")
			}
			edgeOps[ek] = true
		case ChangeVersionSuperseded, ChangeVersionAmended:
			lk := versionLineageIdentity{kind: r.Kind, successor: *r.VersionSuccessor, predecessor: *r.VersionPredecessor}
			if versionLineageOps[lk] {
				return fmt.Errorf("conflicting or duplicate %s lineage change", r.Kind)
			}
			versionLineageOps[lk] = true
		case ChangeControlSuperseded, ChangeControlAmended:
			lk := controlLineageIdentity{kind: r.Kind, successor: *r.ControlSuccessor, predecessor: *r.ControlPredecessor}
			if controlLineageOps[lk] {
				return fmt.Errorf("conflicting or duplicate %s lineage change", r.Kind)
			}
			controlLineageOps[lk] = true
		}
	}
	return nil
}
