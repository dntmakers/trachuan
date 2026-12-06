package fetch

import (
	"encoding/json"
	"fmt"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/apps/corpus/internal/stage"
)

func verifyPresentAppendices(request componentAdmissionRequest, entries []source.DOCXAppendix, parserRecipe, bodyDigest, aggregateSource string, aggregate bool, members componentMembers, components map[string]json.RawMessage, body componentBody, gapKinds []string) error {
	var registrations []source.DOCXAppendix
	for _, entry := range entries {
		if entry.Key == request.key {
			registrations = append(registrations, entry)
		}
	}
	var metas, report, provisions []json.RawMessage
	if json.Unmarshal(components["appendices"], &metas) != nil || metas == nil || len(metas) != len(registrations) || json.Unmarshal([]byte(members.report), &report) != nil || report == nil || len(report) < len(body.Gaps) || json.Unmarshal([]byte(members.provisions), &provisions) != nil || provisions == nil || len(provisions) < len(body.Provisions) {
		return fmt.Errorf("appendix coverage mismatch")
	}
	nodes, err := detectorObjectMode(components["provisions"], true)
	if err != nil {
		return err
	}
	bodyNodes := make(map[string]json.RawMessage)
	for _, p := range body.Provisions {
		bodyNodes[p.NodeID] = nodes[p.NodeID]
		delete(nodes, p.NodeID)
	}
	bodyMap, err := json.Marshal(bodyNodes)
	if err != nil {
		return err
	}
	bodyReport, err := json.Marshal(report[:len(body.Gaps)])
	if err != nil {
		return err
	}
	bodyProvisions, err := json.Marshal(provisions[:len(body.Provisions)])
	if err != nil {
		return err
	}
	bodyMembers := members
	bodyMembers.report, bodyMembers.provisions = string(bodyReport), string(bodyProvisions)
	if err = checkBodyMemberConsistency(bodyMembers, bodyMap, body, gapKinds); err != nil {
		return err
	}
	evidence := make(map[string]verifiedAppendixEvidence)
	for _, proof := range request.appendixEvidence {
		if _, exists := evidence[proof.ID]; exists {
			return fmt.Errorf("duplicate appendix evidence")
		}
		evidence[proof.ID] = proof
	}
	reportIndex, provisionIndex := len(body.Gaps), len(body.Provisions)
	complete, served := body.TextComplete, false
	for i, registration := range registrations {
		meta, metaErr := bodyObject(metas[i], "id", "file_sha256", "parser_recipe_sha256", "state", "text_complete", "unit_count")
		if metaErr != nil {
			return metaErr
		}
		var id, digest, parser, state string
		var appendixComplete bool
		var count int
		if bodyRequired(meta, "id", &id) != nil || id != registration.ID || bodyRequired(meta, "file_sha256", &digest) != nil || digest != registration.FileSHA256 || bodyRequired(meta, "parser_recipe_sha256", &parser) != nil || parser != parserRecipe || bodyRequired(meta, "state", &state) != nil || bodyRequired(meta, "text_complete", &appendixComplete) != nil || bodyRequired(meta, "unit_count", &count) != nil || count < 0 {
			return fmt.Errorf("invalid appendix metadata")
		}
		proof, hasProof := evidence[id]
		if hasProof && (proof.Key != request.key || proof.ID != id || proof.FileSHA256 != digest || proof.ParserRecipe != parserRecipe) {
			return fmt.Errorf("unbound appendix evidence")
		}
		delete(evidence, id)
		fileFound := false
		for _, file := range request.document.Files {
			if file.SHA256 == digest {
				fileFound = true
			}
		}
		stale := len(body.Provisions) == 0 || request.document.Number != registration.Number || body.RecipeSHA256 != registration.BodyRecipeSHA256 || bodyDigest != registration.BodyExtractSHA256
		expected := "stale"
		if !stale {
			switch {
			case hasProof && proof.State == "unavailable" && !fileFound:
				expected = "unavailable"
			case hasProof && proof.State == "unreadable" && fileFound:
				expected = "unreadable"
			case hasProof && proof.State == "served" && fileFound:
				expected = "served"
			case !fileFound && !hasProof:
				expected = "stale"
			default:
				return fmt.Errorf("missing or invalid appendix evidence")
			}
		}
		if state != expected {
			return fmt.Errorf("appendix state mismatch")
		}
		if state == "served" {
			if count == 0 || count != len(proof.Units) || appendixComplete != proof.Complete || provisionIndex+count > len(provisions) {
				return fmt.Errorf("served appendix count mismatch")
			}
			if err = verifyServedAppendix(registration, proof, provisions[provisionIndex:provisionIndex+count], nodes); err != nil {
				return err
			}
			provisionIndex += count
			served = true
		} else if count != 0 || appendixComplete {
			return fmt.Errorf("failed appendix has units")
		}
		complete = complete && appendixComplete
		gapCount, tableGaps := 0, 0
		for reportIndex < len(report) {
			gapFields, gapErr := detectorObjectMode(report[reportIndex], true)
			if gapErr != nil {
				return gapErr
			}
			var detail string
			if bodyRequired(gapFields, "Detail", &detail) != nil {
				return fmt.Errorf("invalid appendix gap")
			}
			parts := strings.SplitN(detail, ":", 3)
			if len(parts) != 3 || parts[0] != "appendix" {
				return fmt.Errorf("invalid appendix attribution")
			}
			if parts[1] != id {
				break
			}
			var kind string
			if bodyRequired(gapFields, "Kind", &kind) != nil {
				return fmt.Errorf("invalid appendix kind")
			}
			if state == "served" {
				if kind == "table_text" {
					tableGaps++
				}
				if kind == "appendix_registration_stale" || kind == "appendix_unavailable" || kind == "appendix_unreadable" {
					return fmt.Errorf("failure gap on served appendix")
				}
			} else if kind != map[string]string{"stale": "appendix_registration_stale", "unavailable": "appendix_unavailable", "unreadable": "appendix_unreadable"}[state] {
				return fmt.Errorf("wrong appendix failure gap")
			}
			if err = verifyAppendixGap(report[reportIndex], id, kind); err != nil {
				return err
			}
			gapCount++
			reportIndex++
		}
		if state != "served" && gapCount != 1 {
			return fmt.Errorf("failed appendix report mismatch")
		}
		if state == "served" && ((appendixComplete && tableGaps != 0) || (!appendixComplete && tableGaps != 1)) {
			return fmt.Errorf("appendix table gap mismatch")
		}
	}
	wantSource := body.TextSource
	if served {
		wantSource = "mixed"
	}
	if len(evidence) != 0 || len(nodes) != 0 || reportIndex != len(report) || provisionIndex != len(provisions) || aggregate != complete || aggregateSource != wantSource {
		return fmt.Errorf("invalid aggregate or component coverage")
	}
	return nil
}

func verifyAppendixGap(data []byte, id, kind string) error {
	fields, err := bodyObject(data, "Kind", "Detail", "Source", "Origin", "Cause", "Endpoint", "HTTPStatus", "EvidenceRef")
	if err != nil {
		return err
	}
	var gap stage.Gap
	for name, dst := range map[string]any{"Kind": &gap.Kind, "Detail": &gap.Detail, "Source": &gap.Source, "Origin": &gap.Origin, "Cause": &gap.Cause, "Endpoint": &gap.Endpoint, "EvidenceRef": &gap.EvidenceRef} {
		if err = bodyRequired(fields, name, dst); err != nil {
			return err
		}
	}
	if string(fields["HTTPStatus"]) != "null" {
		if err = bodyRequired(fields, "HTTPStatus", &gap.HTTPStatus); err != nil {
			return err
		}
	}
	parts := strings.SplitN(gap.Detail, ":", 3)
	if kind == "" || gap.Kind != kind || len(parts) != 3 || parts[0] != "appendix" || parts[1] != id {
		return fmt.Errorf("invalid appendix report")
	}
	return gap.Validate()
}
