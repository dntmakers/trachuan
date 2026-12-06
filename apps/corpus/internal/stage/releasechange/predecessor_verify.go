package releasechange

import (
	"bytes"
	"io"
	"slices"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/evaluation"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/internal/releaseverify"
)

type VerifiedManifest struct {
	Country             string
	Rel                 string
	Previous            string
	DumpSHA256          string
	BuildArtifactSHA256 string
	ReportSHA256        string
	RetrievalRecipe     []byte
	HasEvidence         bool
	FindingsSHA256      string
	IdentitySHA256      string
	ChangesSHA256       string
}

type VerifiedPredecessor struct {
	verified       bool
	State          string
	Country        string
	Rel            string
	Manifest       *VerifiedManifest
	Report         *evaluation.Report
	ReportBytes    []byte
	ReportSHA256   string
	ManifestSHA256 string
	BundleSHA256   string
	HasEvidence    bool
	FindingsSchema int
	Findings       *FindingsFile
	FindingsSHA256 string
	IdentitySHA256 string
	IdentityPath   string
	ArtifactSHA256 string
}

func (v VerifiedPredecessor) Verified() bool { return v.verified }

func (v VerifiedPredecessor) Proof() stage.PredecessorProof {
	return stage.PredecessorProof{
		Version:        1,
		State:          v.State,
		Country:        v.Country,
		Rel:            v.Rel,
		ReportSHA256:   v.ReportSHA256,
		ManifestSHA256: v.ManifestSHA256,
		BundleSHA256:   v.BundleSHA256,
		FindingsSHA256: v.FindingsSHA256,
		IdentitySHA256: v.IdentitySHA256,
		ArtifactSHA256: v.ArtifactSHA256,
	}
}

func (v VerifiedPredecessor) LockedPredecessor() stage.LockedPredecessor {
	return stage.LockedPredecessor{
		ReportSHA256:   v.ReportSHA256,
		Release:        v.Rel,
		IdentitySHA256: v.IdentitySHA256,
	}
}

func (v VerifiedPredecessor) CapsuleMembers() (map[string]string, error) {
	if !v.verified || v.State != "signed" {
		return nil, refuse("signed verified predecessor required for capsule members")
	}
	members := map[string]string{
		stage.PreviousReportFile: v.ReportSHA256,
		PredecessorManifestFile:  v.ManifestSHA256,
		PredecessorBundleFile:    v.BundleSHA256,
	}
	if v.HasEvidence {
		members[PredecessorFindingsFile] = v.FindingsSHA256
		members[PredecessorIdentityFile] = v.IdentitySHA256
	}
	return members, nil
}

func (v VerifiedPredecessor) FindingPredecessor() (VerifiedFindingPredecessor, error) {
	if !v.verified {
		return VerifiedFindingPredecessor{}, refuse("unverified predecessor cannot enter finding review")
	}
	if v.State == "no_previous" || !v.HasEvidence {
		return VerifiedFindingPredecessor{
			Schema:         0,
			Release:        v.Rel,
			FindingsSHA256: noneValue,
			Findings:       []Finding{},
		}, nil
	}
	if v.Findings == nil {
		return VerifiedFindingPredecessor{}, refuse("verified predecessor findings missing")
	}
	out := VerifiedFindingPredecessor{
		Schema:         v.FindingsSchema,
		Release:        v.Rel,
		RegistrySHA256: strings.TrimPrefix(v.Findings.Bindings.DetectorRegistrySHA256, hashPrefix),
		FindingsSHA256: v.FindingsSHA256,
		Findings:       slices.Clone(v.Findings.Findings),
	}
	if out.Findings == nil {
		out.Findings = []Finding{}
	}
	if v.FindingsSchema == 3 {
		if v.Findings.GapPolicy == nil || v.Findings.GapPolicy.ValidateOptedIn() != nil {
			return VerifiedFindingPredecessor{}, refuse("invalid schema 3 predecessor gap policy")
		}
		out.Mode = v.Findings.GapPolicy.Migrations[0].Mode
		out.EvidenceRecipeSHA256 = strings.TrimPrefix(v.Findings.Bindings.EvidenceRecipeSHA256, hashPrefix)
	}
	return out, nil
}

func (v VerifiedPredecessor) Predecessor() (Predecessor, error) {
	if !v.verified {
		return Predecessor{}, refuse("unverified predecessor cannot supply predecessor authority")
	}
	return Predecessor{
		Release:        v.Rel,
		FindingsSHA256: v.FindingsSHA256,
		Findings:       v.Findings,
		IdentityPath:   v.IdentityPath,
		IdentitySHA256: v.IdentitySHA256,
	}, nil
}

func VerifyNoPreviousPredecessor(country, currentRel string) (VerifiedPredecessor, error) {
	if err := ValidateCurrentOptInRelease(country, currentRel); err != nil {
		return VerifiedPredecessor{}, err
	}
	return VerifiedPredecessor{
		verified:       true,
		State:          "no_previous",
		Country:        country,
		Rel:            noneValue,
		ReportSHA256:   noneValue,
		ManifestSHA256: noneValue,
		BundleSHA256:   noneValue,
		FindingsSHA256: noneValue,
		IdentitySHA256: noneValue,
		ArtifactSHA256: noneValue,
	}, nil
}

func VerifySignedPredecessor(res *releaseverify.Result, country, currentRel string, reportBytes, findingsBytes []byte, identity *ValidatedIdentity) (VerifiedPredecessor, error) {
	if err := ValidateCurrentOptInRelease(country, currentRel); err != nil {
		return VerifiedPredecessor{}, err
	}
	if len(reportBytes) == 0 || len(reportBytes) > ReportSizeLimit {
		return VerifiedPredecessor{}, refuse("predecessor report exceeds size limit")
	}
	parsedReport, err := evaluation.ParseDecisionReport(reportBytes)
	if err != nil {
		return VerifiedPredecessor{}, refuse("parse predecessor report: %v", err)
	}
	manifest, err := ExtractVerifiedManifest(res, country, parsedReport.Rel)
	if err != nil {
		return VerifiedPredecessor{}, err
	}
	return buildVerifiedSignedPredecessor(manifest, res.ManifestBytes, res.BundleBytes, currentRel, reportBytes, findingsBytes, identity)
}

func VerifySignedPredecessorStream(res *releaseverify.Result, country, currentRel string, reportBytes, findingsBytes []byte, identityStream io.Reader) (VerifiedPredecessor, error) {
	if err := ValidateCurrentOptInRelease(country, currentRel); err != nil {
		return VerifiedPredecessor{}, err
	}
	if len(reportBytes) == 0 || len(reportBytes) > ReportSizeLimit {
		return VerifiedPredecessor{}, refuse("predecessor report exceeds size limit")
	}
	parsedReport, err := evaluation.ParseDecisionReport(reportBytes)
	if err != nil {
		return VerifiedPredecessor{}, refuse("parse predecessor report: %v", err)
	}
	manifest, err := ExtractVerifiedManifest(res, country, parsedReport.Rel)
	if err != nil {
		return VerifiedPredecessor{}, err
	}
	var identity *ValidatedIdentity
	if manifest.HasEvidence {
		if identityStream == nil {
			return VerifiedPredecessor{}, refuse("signed manifest requires identity.jsonl stream")
		}
		validated, streamErr := ValidateIdentityStream(identityStream)
		if streamErr != nil {
			return VerifiedPredecessor{}, streamErr
		}
		identity = &validated
	} else if identityStream != nil {
		return VerifiedPredecessor{}, refuse("signed manifest without evidence forbids predecessor identity stream")
	}
	return buildVerifiedSignedPredecessor(manifest, res.ManifestBytes, res.BundleBytes, currentRel, reportBytes, findingsBytes, identity)
}

func buildVerifiedSignedPredecessor(manifest VerifiedManifest, manifestBytes, bundleBytes []byte, currentRel string, reportBytes, findingsBytes []byte, identity *ValidatedIdentity) (VerifiedPredecessor, error) {
	report, reportSHA, err := VerifyPredecessorReport(reportBytes, manifest, currentRel)
	if err != nil {
		return VerifiedPredecessor{}, err
	}
	manifestSHA := sha256BytesHex(manifestBytes)
	bundleSHA := sha256BytesHex(bundleBytes)
	members := map[string]string{
		stage.PreviousReportFile: reportSHA,
		PredecessorManifestFile:  manifestSHA,
		PredecessorBundleFile:    bundleSHA,
	}
	out := VerifiedPredecessor{
		verified:       true,
		State:          "signed",
		Country:        manifest.Country,
		Rel:            manifest.Rel,
		Manifest:       &manifest,
		Report:         report,
		ReportBytes:    bytes.Clone(reportBytes),
		ReportSHA256:   reportSHA,
		ManifestSHA256: manifestSHA,
		BundleSHA256:   bundleSHA,
		HasEvidence:    manifest.HasEvidence,
		FindingsSHA256: noneValue,
		IdentitySHA256: noneValue,
	}
	if manifest.HasEvidence {
		if len(findingsBytes) == 0 || identity == nil || !identity.validated {
			return VerifiedPredecessor{}, refuse("signed manifest requires both findings.json and validated identity.jsonl")
		}
		if bindErr := CheckIdentityBindings(*identity, manifest); bindErr != nil {
			return VerifiedPredecessor{}, bindErr
		}
		schema, findings, findingsErr := ValidatePredecessorFindings(findingsBytes, manifest, currentRel)
		if findingsErr != nil {
			return VerifiedPredecessor{}, findingsErr
		}
		out.FindingsSchema = schema
		out.Findings = findings
		out.FindingsSHA256 = manifest.FindingsSHA256
		out.IdentitySHA256 = identity.sha256
		members[PredecessorFindingsFile] = manifest.FindingsSHA256
		members[PredecessorIdentityFile] = identity.sha256
	} else if len(findingsBytes) > 0 || identity != nil {
		return VerifiedPredecessor{}, refuse("signed manifest without evidence forbids predecessor sidecars")
	}
	artifactSHA, err := CapsuleManifestSHA256(members)
	if err != nil {
		return VerifiedPredecessor{}, err
	}
	out.ArtifactSHA256 = artifactSHA
	return out, nil
}

func CheckSnapshotProofConsistency(country, currentRel string, snap stage.Snapshot) error {
	if snap.GapPolicy == nil {
		if snap.PredecessorProof != nil {
			return refuse("non-opted-in snapshot cannot carry predecessor_proof")
		}
		return nil
	}
	if err := snap.GapPolicy.ValidateOptedIn(); err != nil {
		return refuse("invalid snapshot gap policy: %v", err)
	}
	if err := ValidateCurrentOptInRelease(country, currentRel); err != nil {
		return err
	}
	if snap.PredecessorProof == nil || snap.PreviousReport == nil || snap.LockedPredecessor == nil {
		return refuse("opted-in snapshot requires predecessor_proof, previous report and locked predecessor")
	}
	proof := *snap.PredecessorProof
	if err := proof.Validate(); err != nil {
		return refuse("invalid snapshot predecessor proof: %v", err)
	}
	if proof.Country != country {
		return refuse("predecessor proof country %q differs from %q", proof.Country, country)
	}
	lock := *snap.LockedPredecessor
	if lock.ReportSHA256 != proof.ReportSHA256 || lock.Release != proof.Rel || lock.IdentitySHA256 != proof.IdentitySHA256 {
		return refuse("locked predecessor differs from predecessor proof")
	}
	prev := *snap.PreviousReport
	switch proof.State {
	case "no_previous":
		if prev.SHA256 != noneValue || prev.Path != "" {
			return refuse("no_previous proof disagrees with previous report decision")
		}
	case "signed":
		if err := ValidateHistoricalRelease(proof.Rel); err != nil {
			return err
		}
		if order, err := CompareVerifiedReleases(proof.Rel, currentRel); err != nil || order >= 0 {
			return refuse("predecessor proof release %s is not below %s", proof.Rel, currentRel)
		}
		if prev.SHA256 != proof.ReportSHA256 || prev.Path == "" {
			return refuse("signed predecessor proof disagrees with previous report decision")
		}
		wantPath := "previous-report/" + proof.ArtifactSHA256 + "-" + PredecessorCapsuleRecipeHash()
		if prev.Path != wantPath {
			return refuse("signed predecessor path %q differs from pinned capsule %q", prev.Path, wantPath)
		}
	default:
		return refuse("unknown predecessor proof state %q", proof.State)
	}
	return nil
}
