package evidence

import (
	"context"
	"errors"
	"fmt"
	"math"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/intake"
)

const reportsFile = "reports.yaml"

type reportDetector struct{}

func (reportDetector) Spec() detector.Detector { return specOf(detector.ExternalReport) }

func (reportDetector) Detect(ctx context.Context, in Inputs) (Observation, error) {
	dir, sum := in.BuildDir, in.BuildSHA256
	if dir == "" && in.Build != nil {
		var err error
		if dir, sum, err = in.Build(); err != nil {
			return Observation{}, err
		}
	}
	if dir == "" || sum == "" {
		return Observation{}, fmt.Errorf("build artifact is not available")
	}
	return detectReportsWithPolicy(ctx, in.Run.Country, dir, sum, in.Run.Snapshot.GapPolicy != nil)
}

func detectReports(country, buildDir, buildSHA256 string) (Observation, error) {
	return detectReportsWithPolicy(context.Background(), country, buildDir, buildSHA256, false)
}

func detectReportsWithPolicy(ctx context.Context, country, buildDir, buildSHA256 string, optedIn bool) (Observation, error) {
	complete := func(Subject) bool { return true }
	var listed bool
	var data []byte
	var err error
	if optedIn {
		listed, _, data, err = artifact.ReadVerifiedMemberBounded(ctx, buildDir, reportsFile, buildSHA256, 1<<20, intake.MaxFileBytes)
	} else {
		listed, _, data, err = artifact.ReadVerifiedMember(buildDir, reportsFile, buildSHA256, math.MaxInt64-1)
	}
	if errors.Is(err, artifact.ErrManifestHashMismatch) {
		return Observation{}, fmt.Errorf("build artifact failed verification")
	}
	if errors.Is(err, artifact.ErrUnlistedMember) {
		return Observation{}, fmt.Errorf("build artifact holds a reports file its manifest does not list")
	}
	if err != nil {
		return Observation{}, fmt.Errorf("reports file failed verification: %w", err)
	}
	if !listed {
		return Observation{ObservedCompletely: complete}, nil
	}
	file, err := intake.Parse(country, data)
	if err != nil {
		return Observation{}, err
	}
	findings := make([]Fired, 0, file.Len())
	for _, r := range file.Records {
		target := r.Target.Key + "\x1f" + r.Target.Anchor
		if r.Target.Number != "" {
			target = "number\x1f" + r.Target.Number
		}
		claim := r.Claim.Code + "\x1f" + r.Claim.Acting.Key + "\x1f" + r.Claim.Acting.Anchor
		findings = append(findings, Fired{
			Subject:           Subject{Type: detector.SubjectReport, Fields: []string{r.Origin, r.OriginID}},
			Discriminator:     detector.DiscriminatorNone,
			FingerprintInputs: []string{r.Kind, target, claim},
		})
	}
	return Observation{Findings: findings, Observed: len(findings), ObservedCompletely: complete}, nil
}
