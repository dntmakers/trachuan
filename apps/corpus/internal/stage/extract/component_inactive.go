package extract

import (
	"context"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/fetch"
)

func (s *Stage) processInactiveComponent(ctx context.Context, env stage.Env, run stage.Run, item stage.Item, authority componentItem) (stage.Output, error) {
	input := authority.Input
	if item.InputHash != stage.ComponentInactiveInputHash(item.Key, authority.Identity, input.Sha256, run.Snapshot.DOCXAppendices.RegistrySHA256) {
		return stage.Output{}, stage.Retryable(fmt.Errorf("inactive component input changed"))
	}
	dir := env.Artifacts.Abs(input.Path)
	if _, verifyErr := verifiedComponentFetchMembers(ctx, dir, input.Sha256, run.Snapshot.ExtractRecordContract); verifyErr != nil {
		return stage.Output{}, verifyErr
	}
	if _, readErr := fetch.ReadVerifiedDocument(ctx, dir, item.Key, input.Sha256, run.Snapshot.ExtractRecordContract); readErr != nil {
		return stage.Output{}, fmt.Errorf("read inactive fetch document: %w", readErr)
	}
	registrations, err := s.componentRegistrations(run.Snapshot)
	if err != nil {
		return stage.Output{}, err
	}
	var gaps []stage.Gap
	for _, registration := range registrations {
		if registration.Key == item.Key {
			gaps = append(gaps, stage.Gap{Kind: "appendix_registration_stale", Detail: "appendix:" + registration.ID + ":inactive membership"})
		}
	}
	if len(gaps) == 0 {
		return stage.Output{}, fmt.Errorf("inactive key has no registered diagnostic")
	}
	if err = checkComponentCurrent(ctx, env, run, item, authority); err != nil {
		return stage.Output{}, err
	}
	return stage.Output{State: "gap", Gaps: gaps}, nil
}
