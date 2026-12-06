package extract

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/apps/corpus/internal/vbpl"
)

var errComponentPlanChanged = errors.New("component plan inputs changed; retry planning")

func (s *Stage) componentPlanKeys(run stage.Run, authority componentAuthority) ([]string, error) {
	registrations, err := s.componentRegistrations(run.Snapshot)
	if err != nil {
		return nil, err
	}
	registered := make(map[string]bool)
	for _, registration := range registrations {
		registered[registration.Key] = true
	}
	keys := make(map[string]bool)
	for key := range authority.Inputs {
		if !authority.Active[key] && !registered[key] {
			continue
		}
		keys[key] = true
	}
	for key := range registered {
		keys[key] = true
	}
	ordered := make([]string, 0, len(keys))
	for key := range keys {
		ordered = append(ordered, key)
	}
	sort.Strings(ordered)
	return ordered, nil
}

func (s *Stage) planChoice(ctx context.Context, dir, key string) (selection, error) {
	choice, _, err := chooseForCheck(ctx, dir, key, s.ocr, s.engines, s.checker, false, s.waivers.find(key))
	if errors.Is(err, vbpl.ErrTreeTooLarge) {
		return selection{source: "source_tree"}, nil
	}
	return choice, err
}

func (s *Stage) planComponents(ctx context.Context, env stage.Env, run stage.Run, q *store.Queries, prepared *componentPrepared) ([]stage.Item, error) {
	authority, err := componentRunAuthority(ctx, q, run)
	if err != nil {
		return nil, err
	}
	if prepared != nil && (authority.FinalHash != prepared.finalHash || authority.CloseHash != prepared.closeHash) {
		return nil, errComponentPlanChanged
	}
	ordered, err := s.componentPlanKeys(run, authority)
	if err != nil {
		return nil, err
	}
	registryHash := run.Snapshot.DOCXAppendices.RegistrySHA256
	items := make([]stage.Item, 0, len(ordered))
	seenWaivers := make(map[string]bool)
	for _, key := range ordered {
		component, itemErr := authority.Item(key)
		if itemErr != nil {
			return nil, itemErr
		}
		planned := stage.Item{Key: key, ComponentAction: component.Action, ComponentScope: component.Scope}
		switch component.Action {
		case "absent":
			planned.InputHash = stage.ComponentAbsentInputHash(key, registryHash)
		case "inactive":
			planned.InputHash = stage.ComponentInactiveInputHash(key, component.Identity, component.Input.Sha256, registryHash)
			planned.ComponentFetch = component.Input.Sha256
		default:
			bodyHash, planErr := s.planPresentComponent(ctx, env, q, run, key, component, prepared, seenWaivers)
			if planErr != nil {
				return nil, planErr
			}
			planned.InputHash = stage.ComponentPresentInputHash(bodyHash, registryHash)
			planned.ComponentFetch = component.Input.Sha256
		}
		items = append(items, planned)
	}
	if err = s.waivers.validateSelections(seenWaivers); err != nil {
		return nil, err
	}
	return items, nil
}

func (s *Stage) planPresentComponent(ctx context.Context, env stage.Env, q *store.Queries, run stage.Run, key string, component componentItem, prepared *componentPrepared, seenWaivers map[string]bool) (string, error) {
	fetchHash := component.Input.Sha256
	dir := env.Artifacts.Abs(component.Input.Path)
	var entry *preparedComponent
	if prepared == nil {
		if _, err := verifiedComponentFetchMembers(ctx, dir, fetchHash, run.Snapshot.ExtractRecordContract); err != nil {
			return "", err
		}
	} else if entry = prepared.keys[key]; entry == nil || entry.fetchSHA != fetchHash {
		return "", errComponentPlanChanged
	}
	choose := func() (selection, error) {
		if entry != nil {
			return entry.selection()
		}
		return s.planChoice(ctx, dir, key)
	}
	selected, bodyHash, err := planFrozenSelectionV1(ctx, q, run.ID, key, fetchHash, choose)
	if err != nil {
		return "", fmt.Errorf("select text source: %w", err)
	}
	if selected.consulted && s.waivers.find(key) != nil {
		seenWaivers[key] = true
	}
	if selected.consulted && selected.gap != "text_number_mismatch" {
		mismatch, mismatchErr := entryMismatch(entry, dir, key)
		if mismatchErr != nil {
			return "", fmt.Errorf("check frozen selection: %w", mismatchErr)
		}
		if mismatch.gap != "" {
			return "", fmt.Errorf("frozen OCR selection conflicts with number mismatch")
		}
	}
	return bodyHash, nil
}
