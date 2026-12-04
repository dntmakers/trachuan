package build

import (
	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/frameworks/linkcheck"
	"danny.vn/trachuan/internal/knowledge"
)

type frozenLawInputs struct {
	releases     []CheckLinksLawRelease
	controls     []Control
	indexed      linkcheck.Controls
	files        map[string]knowledge.File
	rawKnowledge map[string][]byte
	projections  map[string]lawinput.Projection
}

func loadFrozenLawInputs(frozen *snapshotParseInputs, base string) (frozenLawInputs, error) {
	controls, err := readStepRows[Control](frozen, base, "parse", "controls.jsonl")
	if err != nil {
		return frozenLawInputs{}, err
	}
	artifactControls, versionKeys, err := linkCheckControls(controls, releaseVersions(frozen.registry))
	if err != nil {
		return frozenLawInputs{}, err
	}
	indexedControls, err := linkcheck.NewControls(artifactControls, versionKeys)
	if err != nil {
		return frozenLawInputs{}, hide("build link check controls", err)
	}

	var releases []lawRelease
	if frozen.manifest.LawReleases != nil {
		releases = *frozen.manifest.LawReleases
	}
	reportReleases := make([]CheckLinksLawRelease, 0, len(releases))
	files := make(map[string]knowledge.File, len(releases))
	rawKnowledge := make(map[string][]byte, len(releases))
	projections := make(map[string]lawinput.Projection, len(releases))
	for _, entry := range releases {
		knowledgeName := lawKnowledgeInput(entry.Country)
		knowledgeBytes, readErr := frozen.read(knowledgeName, false)
		if readErr != nil {
			return frozenLawInputs{}, readErr
		}
		parsedKnowledge, parseErr := knowledge.Parse(entry.Country, knowledgeBytes)
		if parseErr != nil {
			return frozenLawInputs{}, hide("parse frozen knowledge "+entry.Country, parseErr)
		}
		projBytes, readErr := frozen.read(lawProjectionInput(entry.Country), false)
		if readErr != nil {
			return frozenLawInputs{}, readErr
		}
		proj, projErr := lawinput.ParseProjection(projBytes)
		if projErr != nil {
			return frozenLawInputs{}, hide("parse frozen law projection "+entry.Country, projErr)
		}
		reportReleases = append(reportReleases, CheckLinksLawRelease{
			Country:         entry.Country,
			Rel:             entry.Rel,
			Sequence:        entry.Sequence,
			ManifestSHA256:  entry.ManifestSHA,
			DumpSHA256:      entry.DumpSHA,
			KnowledgeSHA256: frozen.outputs[knowledgeName],
		})
		files[entry.Country] = parsedKnowledge
		rawKnowledge[entry.Country] = knowledgeBytes
		projections[entry.Country] = proj
	}
	return frozenLawInputs{
		releases:     reportReleases,
		controls:     controls,
		indexed:      indexedControls,
		files:        files,
		rawKnowledge: rawKnowledge,
		projections:  projections,
	}, nil
}

func checkFrozenLawLinks(frozen *snapshotParseInputs, base string) ([]CheckLinksLawRelease, []Control, linkcheck.Result, error) {
	loaded, err := loadFrozenLawInputs(frozen, base)
	if err != nil {
		return nil, nil, linkcheck.Result{}, err
	}
	linksByCountry := make(map[string][]knowledge.ControlLawLink, len(loaded.files))
	for country, file := range loaded.files {
		linksByCountry[country] = file.ControlLawLinks
	}
	res, checkErr := linkcheck.Check(linksByCountry, loaded.indexed, loaded.projections)
	if checkErr != nil {
		return nil, nil, linkcheck.Result{}, hide("validate control-law links", checkErr)
	}
	return loaded.releases, loaded.controls, res, nil
}
