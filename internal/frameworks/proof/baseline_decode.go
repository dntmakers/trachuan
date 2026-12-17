//go:build frameworksproof

package proof

import (
	"bytes"
	"encoding/json"
	"errors"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/releaseverify"
)

func decodeFrozenBaseline(raw json.RawMessage) (FrozenBaseline, error) {
	obj, err := closedObject(raw, "selection", "active", "recorded", "floors", "pools")
	if err != nil {
		return FrozenBaseline{}, err
	}
	selection, err := decodeMember(obj["selection"])
	if err != nil {
		return FrozenBaseline{}, err
	}
	active, err := decodeFrozenActive(obj["active"])
	if err != nil {
		return FrozenBaseline{}, err
	}
	recObj, err := closedObject(obj["recorded"], "two", "eight")
	if err != nil {
		return FrozenBaseline{}, err
	}
	recorded := make(map[string]FrozenRecordedRun, 2)
	for _, name := range []string{"two", "eight"} {
		run, recErr := decodeFrozenRecorded(recObj[name])
		if recErr != nil {
			return FrozenBaseline{}, recErr
		}
		recorded[name] = run
	}
	floorsObj, err := closedObject(obj["floors"], "public", "licensed")
	if err != nil {
		return FrozenBaseline{}, err
	}
	pubFloor, err := decodeMember(floorsObj["public"])
	if err != nil {
		return FrozenBaseline{}, err
	}
	licFloor, err := decodeMember(floorsObj["licensed"])
	if err != nil {
		return FrozenBaseline{}, err
	}
	poolsMap, err := exactjson.Object(obj["pools"])
	if err != nil || len(poolsMap) < 3 {
		return FrozenBaseline{}, errors.New("invalid pool inputs")
	}
	poolInputs := make(map[string]FrozenPoolInputs, len(poolsMap))
	for name, entry := range poolsMap {
		pi, piErr := decodeFrozenPoolInputs(entry)
		if piErr != nil {
			return FrozenBaseline{}, piErr
		}
		poolInputs[name] = pi
	}
	return FrozenBaseline{
		Selection: selection,
		Active:    active,
		Recorded:  recorded,
		Floors:    FrozenFloors{Public: pubFloor, Licensed: licFloor},
		Pools:     poolInputs,
	}, nil
}

func decodeFrozenActive(raw json.RawMessage) (FrozenActiveBaseline, error) {
	obj, err := closedObject(raw, "rel", "sequence", "manifest_sha256", "pair_manifest", "pair_bundle", "report", "identity", "dump", "build", "golden")
	if err != nil {
		return FrozenActiveBaseline{}, err
	}
	rel, ok := decodeString(obj["rel"])
	seq, seqOK := decodeCount(obj["sequence"])
	sha, shaOK := decodeString(obj["manifest_sha256"])
	if !ok || !releaseverify.ValidFrameworksRelease(rel) || !seqOK || seq <= 0 || !shaOK || !isHex64(sha) {
		return FrozenActiveBaseline{}, errors.New("invalid active baseline")
	}
	pairM, err := decodeMember(obj["pair_manifest"])
	if err != nil {
		return FrozenActiveBaseline{}, err
	}
	pairB, err := decodeMember(obj["pair_bundle"])
	if err != nil {
		return FrozenActiveBaseline{}, err
	}
	report, err := decodeMember(obj["report"])
	if err != nil {
		return FrozenActiveBaseline{}, err
	}
	identity, err := decodeMember(obj["identity"])
	if err != nil {
		return FrozenActiveBaseline{}, err
	}
	dump, err := decodeMember(obj["dump"])
	if err != nil {
		return FrozenActiveBaseline{}, err
	}
	bld, err := decodeMember(obj["build"])
	if err != nil {
		return FrozenActiveBaseline{}, err
	}
	golden, err := decodeMember(obj["golden"])
	if err != nil {
		return FrozenActiveBaseline{}, err
	}
	return FrozenActiveBaseline{
		Rel: rel, Sequence: seq, ManifestSHA256: sha,
		PairManifest: pairM, PairBundle: pairB, Report: report,
		Identity: identity, Dump: dump, Build: bld, Golden: golden,
	}, nil
}

func decodeFrozenRecorded(raw json.RawMessage) (FrozenRecordedRun, error) {
	obj, err := closedObject(raw, "rel", "dump", "build", "report", "identity", "golden", "lexical_runtime", "manifests")
	if err != nil {
		return FrozenRecordedRun{}, err
	}
	rel, ok := decodeString(obj["rel"])
	if !ok || !releaseverify.ValidFrameworksRelease(rel) {
		return FrozenRecordedRun{}, errors.New("invalid recorded release")
	}
	dump, err := decodeMember(obj["dump"])
	if err != nil {
		return FrozenRecordedRun{}, err
	}
	bld, err := decodeMember(obj["build"])
	if err != nil {
		return FrozenRecordedRun{}, err
	}
	report, err := decodeMember(obj["report"])
	if err != nil {
		return FrozenRecordedRun{}, err
	}
	identity, err := decodeMember(obj["identity"])
	if err != nil {
		return FrozenRecordedRun{}, err
	}
	golden, err := decodeMember(obj["golden"])
	if err != nil {
		return FrozenRecordedRun{}, err
	}
	lexObj, err := closedObject(obj["lexical_runtime"], "go", "golang.org/x/text")
	if err != nil {
		return FrozenRecordedRun{}, err
	}
	goVer, okGo := decodeString(lexObj["go"])
	textVer, okText := decodeString(lexObj["golang.org/x/text"])
	if !okGo || !okText || goVer == "" || textVer == "" {
		return FrozenRecordedRun{}, errors.New("invalid recorded lexical runtime")
	}
	lex := map[string]string{"go": goVer, "golang.org/x/text": textVer}
	manifestsObj, err := closedObject(obj["manifests"], originalSteps...)
	if err != nil {
		return FrozenRecordedRun{}, err
	}
	manifests := make(map[string]Member, len(originalSteps))
	for _, step := range originalSteps {
		m, mErr := decodeMember(manifestsObj[step])
		if mErr != nil {
			return FrozenRecordedRun{}, mErr
		}
		manifests[step] = m
	}
	return FrozenRecordedRun{
		Rel: rel, Dump: dump, Build: bld, Report: report,
		Identity: identity, Golden: golden, LexicalRuntime: lex, Manifests: manifests,
	}, nil
}

func decodeFrozenPoolInputs(raw json.RawMessage) (FrozenPoolInputs, error) {
	obj, err := closedObject(raw, "golden", "review", "mapped_cases_sha256", "case_counts", "mapping_edges", "titles", "law_releases", "law_inputs")
	if err != nil {
		return FrozenPoolInputs{}, err
	}
	golden, err := decodeMember(obj["golden"])
	if err != nil {
		return FrozenPoolInputs{}, err
	}
	review, err := decodeMember(obj["review"])
	if err != nil {
		return FrozenPoolInputs{}, err
	}
	mappedSHA, ok := decodeString(obj["mapped_cases_sha256"])
	if !ok || !isHex64(mappedSHA) {
		return FrozenPoolInputs{}, errors.New("invalid mapped cases digest")
	}
	counts, err := decodeCaseCounts(obj["case_counts"])
	if err != nil {
		return FrozenPoolInputs{}, err
	}
	mappingEdges, err := decodeNullableMember(obj["mapping_edges"])
	if err != nil {
		return FrozenPoolInputs{}, err
	}
	titles, err := decodeNullableMember(obj["titles"])
	if err != nil {
		return FrozenPoolInputs{}, err
	}
	var lawArr []json.RawMessage
	if err = decodeArray(obj["law_releases"], &lawArr); err != nil {
		return FrozenPoolInputs{}, err
	}
	lawInputs, err := decodeMembers(obj["law_inputs"])
	if err != nil {
		return FrozenPoolInputs{}, err
	}
	return FrozenPoolInputs{
		Golden: golden, Review: review, MappedCasesSHA256: mappedSHA, CaseCounts: counts,
		MappingEdges: mappingEdges, Titles: titles, LawReleases: obj["law_releases"], LawInputs: lawInputs,
	}, nil
}

func decodeCaseCounts(raw json.RawMessage) ([]build.GoldenCaseCount, error) {
	var items []json.RawMessage
	if err := decodeArray(raw, &items); err != nil {
		return nil, err
	}
	out := make([]build.GoldenCaseCount, 0, len(items))
	for _, item := range items {
		obj, err := closedObject(item, "code", "version", "accepted", "rejected", "unverified", "out_of_release")
		if err != nil {
			return nil, err
		}
		code, ok1 := decodeString(obj["code"])
		ver, ok2 := decodeString(obj["version"])
		acc, ok3 := decodeCount(obj["accepted"])
		rej, ok4 := decodeCount(obj["rejected"])
		unv, ok5 := decodeCount(obj["unverified"])
		oor, ok6 := decodeCount(obj["out_of_release"])
		if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 {
			return nil, errors.New("invalid case count")
		}
		out = append(out, build.GoldenCaseCount{
			Code: code, Version: ver,
			Accepted: int(acc), Rejected: int(rej), Unverified: int(unv), OutOfRelease: int(oor),
		})
	}
	return out, nil
}

func decodeNullableMember(raw json.RawMessage) (*Member, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, nil
	}
	m, err := decodeMember(raw)
	if err != nil {
		return nil, err
	}
	return &m, nil
}
