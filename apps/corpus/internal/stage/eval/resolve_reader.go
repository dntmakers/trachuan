package eval

import (
	"context"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/evaluation"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/build"
)

func (s *Stage) Resolve(ctx context.Context, env stage.Env, run stage.Run, item stage.Item, art artifact.Result) (stage.Resolution, error) {
	result, _, _, err := s.ResolveWithInputs(ctx, env, run, item, art)
	return result, err
}

func (s *Stage) ResolveWithInputs(ctx context.Context, env stage.Env, run stage.Run, item stage.Item, art artifact.Result, verifiedBuild ...build.VerifiedBuild) (stage.Resolution, []byte, []byte, error) {
	if item.Key != run.Country+"/"+run.Rel || item.InputHash != art.InputHash {
		return stage.Resolution{}, nil, nil, fmt.Errorf("evaluation item identity mismatch")
	}
	var data, inventory []byte
	var err error
	dir := env.Artifacts.Abs(art.Path)
	if run.Snapshot.GapPolicy == nil {
		var sum string
		sum, err = artifact.Verify(dir)
		if err != nil || sum != art.SHA256 {
			return stage.Resolution{}, nil, nil, fmt.Errorf("invalid evaluation artifact")
		}
		data, err = artifact.ReadVerifiedFile(dir, "report.json", art.SHA256, 256<<20)
	} else {
		data, err = ReadVerifiedMemberContext(ctx, dir, art.SHA256, "report.json")
	}
	if err != nil {
		return stage.Resolution{}, nil, nil, fmt.Errorf("read report: %w", err)
	}
	report, err := evaluation.DecodeCurrentReport(data)
	if err != nil {
		return stage.Resolution{}, nil, nil, err
	}
	if report.Status != "complete" || report.Country != run.Country || report.Rel != run.Rel || report.ReleaseEligible {
		return stage.Resolution{}, nil, nil, fmt.Errorf("invalid evaluation report")
	}
	if err = checkDecision(run.Snapshot.PreviousReport, report); err != nil {
		return stage.Resolution{}, nil, nil, err
	}
	if run.Snapshot.GapPolicy == nil {
		return stage.Resolution{Gaps: reportGaps(report)}, data, nil, nil
	}
	result, inventory, err := s.resolveGapInventory(ctx, env, run, item, art, report, verifiedBuild...)
	if err != nil {
		return stage.Resolution{}, nil, nil, err
	}
	return result, data, inventory, nil
}
