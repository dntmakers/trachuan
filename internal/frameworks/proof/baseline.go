//go:build frameworksproof

package proof

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/downstream"
	"danny.vn/trachuan/internal/releaseverify"
)

var originalSteps = []string{"snapshot", "parse", "relate", "chunk", "embed", "build", "evaluate"}

type stagedBaseline struct {
	Active   stagedActive
	Recorded map[string]string
}

type stagedActive struct {
	Rel            string
	Sequence       int64
	ManifestSHA256 string
}

func readStagedBaseline(work, id string) (stagedBaseline, Member, error) {
	raw, member, err := ReadBounded(work, "proof/"+id+"/input/baseline.json", maxBaselineBytes)
	if errors.Is(err, errTooLarge) {
		return stagedBaseline{}, Member{}, fail(CodeFreeze, err)
	}
	if err != nil {
		return stagedBaseline{}, Member{}, err
	}
	return decodeStagedBaseline(raw, member)
}

func decodeStagedBaseline(raw []byte, member Member) (stagedBaseline, Member, error) {
	root, err := closedObject(raw, "active", "recorded")
	if err != nil {
		return stagedBaseline{}, Member{}, fail(CodeFreeze, err)
	}
	activeFields, err := closedObject(root["active"], "rel", "sequence", "manifest_sha256")
	if err != nil {
		return stagedBaseline{}, Member{}, fail(CodeFreeze, err)
	}
	rel, ok := decodeString(activeFields["rel"])
	if !ok || !releaseverify.ValidFrameworksRelease(rel) {
		return stagedBaseline{}, Member{}, fail(CodeFreeze, errors.New("invalid active release"))
	}
	seq, ok := decodeCount(activeFields["sequence"])
	if !ok || seq <= 0 {
		return stagedBaseline{}, Member{}, fail(CodeFreeze, errors.New("invalid active sequence"))
	}
	manifestSHA, ok := decodeString(activeFields["manifest_sha256"])
	if !ok || !isHex64(manifestSHA) {
		return stagedBaseline{}, Member{}, fail(CodeFreeze, errors.New("invalid active manifest digest"))
	}
	recFields, err := closedObject(root["recorded"], "two", "eight")
	if err != nil {
		return stagedBaseline{}, Member{}, fail(CodeFreeze, err)
	}
	two, ok := decodeString(recFields["two"])
	if !ok || !releaseverify.ValidFrameworksRelease(two) {
		return stagedBaseline{}, Member{}, fail(CodeFreeze, errors.New("invalid recorded two release"))
	}
	eight, ok := decodeString(recFields["eight"])
	if !ok || !releaseverify.ValidFrameworksRelease(eight) {
		return stagedBaseline{}, Member{}, fail(CodeFreeze, errors.New("invalid recorded eight release"))
	}
	if rel == two || rel == eight || two == eight {
		return stagedBaseline{}, Member{}, fail(CodeFreeze, errors.New("duplicate baseline release"))
	}
	return stagedBaseline{
		Active:   stagedActive{Rel: rel, Sequence: seq, ManifestSHA256: manifestSHA},
		Recorded: map[string]string{"two": two, "eight": eight},
	}, member, nil
}

func checkReleasePairEntries(work, rel string) error {
	dir, err := openCheckedDir(work, "release-inputs", "frameworks-"+rel)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return fail(CodeIO, err)
	}
	if len(entries) != 2 {
		return fail(CodeBinding, errors.New("unexpected signed pair entries"))
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			return fail(CodeUnsafePath, errors.New("non-regular signed pair entry"))
		}
		name := entry.Name()
		if (name != "manifest.json" && name != "manifest.sigstore.json") || seen[name] {
			return fail(CodeBinding, errors.New("unexpected signed pair entry"))
		}
		seen[name] = true
	}
	return nil
}

func verifyActiveBaseline(ctx context.Context, work string, env Env, sel stagedActive, inputs map[string]Member, evidence map[string]FrozenEvidence) (FrozenActiveBaseline, json.RawMessage, [][2]string, error) {
	if err := checkReleasePairEntries(work, sel.Rel); err != nil {
		return FrozenActiveBaseline{}, nil, nil, err
	}
	manifestKey := "release-inputs/frameworks-" + sel.Rel + "/manifest.json"
	bundleKey := "release-inputs/frameworks-" + sel.Rel + "/manifest.sigstore.json"
	manifestBytes, manifestMember, err := ReadBounded(work, manifestKey, build.MaxPreviousManifestBytes)
	if errors.Is(err, errTooLarge) {
		return FrozenActiveBaseline{}, nil, nil, fail(CodeBinding, err)
	}
	if err != nil {
		return FrozenActiveBaseline{}, nil, nil, err
	}
	bundleBytes, bundleMember, err := ReadBounded(work, bundleKey, build.MaxPreviousSigstoreBytes)
	if errors.Is(err, errTooLarge) {
		return FrozenActiveBaseline{}, nil, nil, fail(CodeBinding, err)
	}
	if err != nil {
		return FrozenActiveBaseline{}, nil, nil, err
	}
	if manifestMember.SHA256 != sel.ManifestSHA256 {
		return FrozenActiveBaseline{}, nil, nil, fail(CodeBinding, errors.New("active manifest digest mismatch"))
	}
	verified, err := env.verify()(ctx, releaseverify.Frameworks, "", sel.Rel, manifestBytes, bundleBytes)
	if err != nil {
		if Code(err) == CodeCancelled || Code(err) == CodeUnsafePath {
			return FrozenActiveBaseline{}, nil, nil, err
		}
		return FrozenActiveBaseline{}, nil, nil, fail(CodeBinding, err)
	}
	if verified == nil || verified.Manifest == nil || verified.SHA256 != sel.ManifestSHA256 ||
		!bytes.Equal(verified.ManifestBytes, manifestBytes) || !bytes.Equal(verified.BundleBytes, bundleBytes) {
		return FrozenActiveBaseline{}, nil, nil, fail(CodeBinding, errors.New("verified active manifest mismatch"))
	}
	signed, dense, err := extractSignedActive(verified.Manifest, sel)
	if err != nil {
		return FrozenActiveBaseline{}, nil, nil, err
	}
	dumpKey := sel.Rel + "/build/frameworks.dump"
	buildKey := sel.Rel + "/build/build.json"
	reportKey := sel.Rel + "/evaluate/report.json"
	identityKey := sel.Rel + "/evaluate/identity.jsonl"
	goldenKey := sel.Rel + "/snapshot/trachuan/golden.csv"
	dumpMember, err := BindFile(ctx, work, dumpKey)
	if err != nil {
		return FrozenActiveBaseline{}, nil, nil, err
	}
	if dumpMember.Size != signed.dumpSize || dumpMember.SHA256 != signed.dumpSHA {
		return FrozenActiveBaseline{}, nil, nil, fail(CodeBinding, errors.New("active dump mismatch"))
	}
	buildBytes, buildMember, err := ReadBounded(work, buildKey, maxManifestBytes)
	if errors.Is(err, errTooLarge) {
		return FrozenActiveBaseline{}, nil, nil, fail(CodeBinding, err)
	}
	if err != nil {
		return FrozenActiveBaseline{}, nil, nil, err
	}
	if buildMember.SHA256 != signed.buildSHA {
		return FrozenActiveBaseline{}, nil, nil, fail(CodeBinding, errors.New("active build record mismatch"))
	}
	reportBytes, reportMember, err := ReadBounded(work, reportKey, build.MaxPreviousReportBytes)
	if errors.Is(err, errTooLarge) {
		return FrozenActiveBaseline{}, nil, nil, fail(CodeBinding, err)
	}
	if err != nil {
		return FrozenActiveBaseline{}, nil, nil, err
	}
	if reportMember.SHA256 != signed.reportSHA {
		return FrozenActiveBaseline{}, nil, nil, fail(CodeBinding, errors.New("active report mismatch"))
	}
	identityBytes, identityMember, err := ReadBounded(work, identityKey, build.MaxPreviousIdentityBytes)
	if errors.Is(err, errTooLarge) {
		return FrozenActiveBaseline{}, nil, nil, fail(CodeBinding, err)
	}
	if err != nil {
		return FrozenActiveBaseline{}, nil, nil, err
	}
	if identityMember.SHA256 != signed.identitySHA {
		return FrozenActiveBaseline{}, nil, nil, fail(CodeBinding, errors.New("active identity mismatch"))
	}
	goldenBytes, goldenMember, err := ReadBounded(work, goldenKey, build.MaxPreviousReportBytes)
	if errors.Is(err, errTooLarge) {
		return FrozenActiveBaseline{}, nil, nil, fail(CodeBinding, err)
	}
	if err != nil {
		return FrozenActiveBaseline{}, nil, nil, err
	}
	if goldenMember.Size == 0 {
		return FrozenActiveBaseline{}, nil, nil, fail(CodeBinding, errors.New("empty active golden file"))
	}
	if err = build.ValidateProofActiveRun(sel.Rel, buildBytes, reportBytes, identityBytes, goldenBytes, dumpMember.SHA256, dumpMember.Size, dense); err != nil {
		return FrozenActiveBaseline{}, nil, nil, err
	}
	versions, err := readIdentityVersions(identityBytes, sel.Rel)
	if err != nil {
		return FrozenActiveBaseline{}, nil, nil, err
	}
	signedRun, err := build.ReadProofSignedCases(goldenBytes, reportBytes)
	if err != nil {
		return FrozenActiveBaseline{}, nil, nil, err
	}
	signedBuild, err := build.ReadProofSignedBuild(buildBytes, identityBytes)
	if err != nil {
		return FrozenActiveBaseline{}, nil, nil, err
	}
	if !exactjson.EqualJSON(signed.retrieval, signedBuild.RetrievalRecipe) {
		return FrozenActiveBaseline{}, nil, nil, fail(CodeBinding, errors.New("active retrieval recipe mismatch"))
	}
	evidence[sel.Rel] = FrozenEvidence{
		Cases: signedRun.Cases, Report: &signedRun.Report, ReportRaw: signedRun.ReportRaw, Golden: signedRun.Golden,
		Controls: signedBuild.Controls, RetrievalRecipe: signedBuild.RetrievalRecipe, LexicalRuntime: signedBuild.LexicalRuntime,
	}
	inputs[manifestKey] = manifestMember
	inputs[bundleKey] = bundleMember
	inputs[dumpKey] = dumpMember
	inputs[buildKey] = buildMember
	inputs[reportKey] = reportMember
	inputs[identityKey] = identityMember
	inputs[goldenKey] = goldenMember
	return FrozenActiveBaseline{
		Rel:            sel.Rel,
		Sequence:       sel.Sequence,
		ManifestSHA256: sel.ManifestSHA256,
		PairManifest:   manifestMember,
		PairBundle:     bundleMember,
		Report:         reportMember,
		Identity:       identityMember,
		Dump:           dumpMember,
		Build:          buildMember,
		Golden:         goldenMember,
	}, dense, versions, nil
}

type signedActiveFields struct {
	dumpSHA     string
	dumpSize    int64
	buildSHA    string
	reportSHA   string
	identitySHA string
	retrieval   json.RawMessage
}

func extractSignedActive(m releaseverify.Manifest, sel stagedActive) (signedActiveFields, json.RawMessage, error) {
	rel, ok := m["rel"].(string)
	if !ok || rel != sel.Rel {
		return signedActiveFields{}, nil, fail(CodeBinding, errors.New("signed manifest release mismatch"))
	}
	seq, ok := manifestPositiveInt64(m["sequence"])
	if !ok || seq != sel.Sequence {
		return signedActiveFields{}, nil, fail(CodeBinding, errors.New("signed manifest sequence mismatch"))
	}
	buildSHA, ok := m["build_artifact_sha256"].(string)
	if !ok || !isHex64(buildSHA) {
		return signedActiveFields{}, nil, fail(CodeBinding, errors.New("signed manifest build digest invalid"))
	}
	reportObj, ok := m["report"].(map[string]any)
	if !ok {
		return signedActiveFields{}, nil, fail(CodeBinding, errors.New("signed manifest report missing"))
	}
	passed, ok := reportObj["quality_pass"].(bool)
	reportSHA, shaOK := reportObj["sha256"].(string)
	if !ok || !passed || !shaOK || !isHex64(reportSHA) {
		return signedActiveFields{}, nil, fail(CodeBinding, errors.New("signed manifest report invalid"))
	}
	dumpObj, ok := m["dump"].(map[string]any)
	if !ok {
		return signedActiveFields{}, nil, fail(CodeBinding, errors.New("signed manifest dump missing"))
	}
	dumpObjKey, ok := dumpObj["object"].(string)
	dumpSHA, shaOK := dumpObj["sha256"].(string)
	dumpSize, sizeOK := manifestPositiveInt64(dumpObj["size"])
	if !ok || dumpObjKey != "frameworks/"+sel.Rel+"/frameworks.dump" || !shaOK || !isHex64(dumpSHA) || !sizeOK {
		return signedActiveFields{}, nil, fail(CodeBinding, errors.New("signed manifest dump invalid"))
	}
	downObj, ok := m["downstream"].(map[string]any)
	if !ok {
		return signedActiveFields{}, nil, fail(CodeBinding, errors.New("signed manifest downstream missing"))
	}
	downVer, verOK := manifestPositiveInt64(downObj["version"])
	identitySHA, idOK := downObj["identity_sha256"].(string)
	changesSHA, chOK := downObj["changes_sha256"].(string)
	if !verOK || downVer != downstream.FormatVersion || !idOK || !isHex64(identitySHA) || !chOK || !isHex64(changesSHA) {
		return signedActiveFields{}, nil, fail(CodeBinding, errors.New("signed manifest downstream invalid"))
	}
	recipesObj, ok := m["recipes"].(map[string]any)
	if !ok {
		return signedActiveFields{}, nil, fail(CodeRuntime, errors.New("signed manifest recipes missing"))
	}
	denseRaw, err := json.Marshal(recipesObj["dense"])
	if err != nil {
		return signedActiveFields{}, nil, fail(CodeRuntime, err)
	}
	pair, err := build.ProofDumpPair(denseRaw)
	if err != nil {
		return signedActiveFields{}, nil, err
	}
	retrieval, err := json.Marshal(recipesObj["retrieval"])
	if err != nil {
		return signedActiveFields{}, nil, fail(CodeBinding, err)
	}
	return signedActiveFields{
		dumpSHA:     dumpSHA,
		dumpSize:    dumpSize,
		buildSHA:    buildSHA,
		reportSHA:   reportSHA,
		identitySHA: identitySHA,
		retrieval:   retrieval,
	}, pair, nil
}

func manifestPositiveInt64(v any) (int64, bool) {
	num, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	value, err := strconv.ParseInt(num.String(), 10, 64)
	return value, err == nil && value > 0
}
