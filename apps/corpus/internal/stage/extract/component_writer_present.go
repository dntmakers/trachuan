package extract

import (
	"context"
	"crypto/sha256"
	"fmt"
	"math"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/fetch"
)

func (s *Stage) serializePresentComponents(ctx context.Context, snapshot stage.Snapshot, body bodyExtract, bodyText []byte, fetchDir, fetchHash string) (componentArtifact, error) {
	return s.serializePresentComponentsLimited(ctx, snapshot, body, bodyText, fetchDir, fetchHash, fetch.ComponentMemberLimit)
}

func (s *Stage) serializePresentComponentsLimited(ctx context.Context, snapshot stage.Snapshot, body bodyExtract, bodyText []byte, fetchDir, fetchHash string, limit int64) (componentArtifact, error) {
	registrations, err := s.componentRegistrations(snapshot)
	if err != nil {
		return componentArtifact{}, err
	}
	if _, err = verifiedComponentFetchMembers(ctx, fetchDir, fetchHash, snapshot.ExtractRecordContract); err != nil {
		return componentArtifact{}, err
	}
	document, err := fetch.ReadVerifiedDocument(ctx, fetchDir, body.Key, fetchHash, snapshot.ExtractRecordContract)
	if err != nil {
		return componentArtifact{}, fmt.Errorf("read verified fetch: %w", err)
	}
	composition, err := prepareComponentBase(snapshot, body, bodyText, []componentAppendixMetadata{}, []stage.Gap{}, limit)
	if err != nil {
		return componentArtifact{}, err
	}
	bodyHash := fmt.Sprintf("%x", sha256.Sum256(composition.body))
	textBudget, provisionBudget, reportBudget := &composition.textBudget, &composition.provisionBudget, &composition.reportBudget
	components, text := &composition.components, composition.text
	rows := append([]provision{}, composition.rows...)
	gaps := append([]stage.Gap{}, composition.gaps...)
	rootOrdinal := 0
	for _, p := range body.Provisions {
		if p.ParentNodeID == nil && p.Ordinal > rootOrdinal {
			rootOrdinal = p.Ordinal
		}
	}
	complete, served := body.TextComplete, false
	for _, registration := range registrations {
		if err = ctx.Err(); err != nil {
			return componentArtifact{}, err
		}
		if registration.Key != body.Key {
			continue
		}
		meta := componentAppendixMetadata{ID: registration.ID, FileSHA256: registration.FileSHA256, ParserRecipeSHA256: snapshot.DOCXAppendices.ParserRecipeSHA256, State: "stale"}
		stale := len(body.Provisions) == 0 || document.Number != registration.Number || body.RecipeSHA256 != registration.BodyRecipeSHA256 || bodyHash != registration.BodyExtractSHA256
		listed := false
		for _, f := range document.Files {
			if f.SHA256 == registration.FileSHA256 {
				listed = true
			}
		}
		var parsed fetch.VerifiedAppendix
		if !stale && listed {
			manifestLimit := int64(-1)
			if snapshot.ExtractRecordContract == stage.ExtractRecordComponentsV2 {
				manifestLimit = fetch.ComponentFetchManifestLimit
			}
			parsed, err = fetch.ReadVerifiedAppendix(ctx, fetchDir, fetchHash, registration, snapshot.DOCXAppendices.ParserRecipeSHA256, manifestLimit)
			if err != nil {
				return componentArtifact{}, err
			}
			meta.State = parsed.State
			if parsed.State == "served" {
				if rootOrdinal >= math.MaxInt32 || len(parsed.Units) == 0 || int64(len(parsed.Units)-1) > math.MaxInt32 {
					return componentArtifact{}, fmt.Errorf("appendix ordinal overflow")
				}
				rootOrdinal++
				meta.TextComplete, meta.UnitCount = parsed.Complete, len(parsed.Units)
				if !served {
					if err = textBudget.replaceJSON(text["text_source"], "mixed"); err != nil {
						return componentArtifact{}, err
					}
					served = true
				}
			}
		}
		if complete && !meta.TextComplete {
			if err = textBudget.reserve(1); err != nil {
				return componentArtifact{}, err
			}
		}
		complete = complete && meta.TextComplete
		comma := int64(0)
		if len(components.Appendices) > 0 {
			comma = 1
		}
		if err = textBudget.addJSON(meta, comma); err != nil {
			return componentArtifact{}, err
		}
		components.Appendices = append(components.Appendices, meta)
		if meta.State == "served" {
			for i, unit := range parsed.Units {
				ordinal := i
				if i == 0 {
					ordinal = rootOrdinal
				}
				var parent *string
				if unit.ParentID != "" {
					value := unit.ParentID
					parent = &value
				}
				if _, exists := components.Provisions[unit.ID]; exists {
					return componentArtifact{}, fmt.Errorf("duplicate component node")
				}
				row := provision{NodeID: unit.ID, ParentNodeID: parent, Kind: "other", Label: unit.Label, Heading: unit.Heading, Ordinal: ordinal, Path: unit.Anchor, Text: unit.Text}
				locator := unit.Locator
				node := componentNodeMetadata{Component: registration.ID, TextSource: "docx", Locator: &locator, Cells: unit.Cells}
				if err = provisionBudget.addJSON(row, 1); err != nil {
					return componentArtifact{}, err
				}
				if err = textBudget.addMapEntry(unit.ID, node, len(components.Provisions) > 0); err != nil {
					return componentArtifact{}, err
				}
				rows = append(rows, row)
				components.Provisions[unit.ID] = node
			}
		}
		var gap *stage.Gap
		if meta.State == "served" && !parsed.Complete {
			gap = &stage.Gap{Kind: "table_text", Detail: "appendix:" + registration.ID + ":table text"}
		}
		if meta.State != "served" {
			kind := "appendix_registration_stale"
			if meta.State == "unreadable" {
				kind = "appendix_unreadable"
			}
			gap = &stage.Gap{Kind: kind, Detail: "appendix:" + registration.ID + ":"}
		}
		if gap != nil {
			comma = 0
			if len(gaps) > 0 {
				comma = 1
			}
			if err = reportBudget.addJSON(*gap, comma); err != nil {
				return componentArtifact{}, err
			}
			gaps = append(gaps, *gap)
		}
	}
	if served {
		text["text_source"] = "mixed"
	}
	text["text_complete"] = complete
	composition.rows, composition.gaps = rows, gaps
	return composition.finish(limit)
}
