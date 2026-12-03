package build

import (
	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/frameworks/linkcheck"
	"danny.vn/trachuan/internal/knowledge"
)

func checkFrozenLawLinks(frozen *snapshotParseInputs, base string) ([]CheckLinksLawRelease, []Control, linkcheck.Result, error) {
	controls, err := readStepRows[Control](frozen, base, "parse", "controls.jsonl")
	if err != nil {
		return nil, nil, linkcheck.Result{}, err
	}
	artifactControls, versionKeys, err := linkCheckControls(controls, releaseVersions(frozen.registry))
	if err != nil {
		return nil, nil, linkcheck.Result{}, err
	}
	indexedControls, err := linkcheck.NewControls(artifactControls, versionKeys)
	if err != nil {
		return nil, nil, linkcheck.Result{}, hide("build link check controls", err)
	}

	var releases []lawRelease
	if frozen.manifest.LawReleases != nil {
		releases = *frozen.manifest.LawReleases
	}
	reportReleases := make([]CheckLinksLawRelease, 0, len(releases))
	linksByCountry := make(map[string][]knowledge.ControlLawLink, len(releases))
	projections := make(map[string]lawinput.Projection, len(releases))
	for _, entry := range releases {
		knowledgeName := lawKnowledgeInput(entry.Country)
		knowledgeBytes, readErr := frozen.read(knowledgeName, false)
		if readErr != nil {
			return nil, nil, linkcheck.Result{}, readErr
		}
		parsedKnowledge, parseErr := knowledge.Parse(entry.Country, knowledgeBytes)
		if parseErr != nil {
			return nil, nil, linkcheck.Result{}, hide("parse frozen knowledge "+entry.Country, parseErr)
		}
		projBytes, readErr := frozen.read(lawProjectionInput(entry.Country), false)
		if readErr != nil {
			return nil, nil, linkcheck.Result{}, readErr
		}
		proj, projErr := lawinput.ParseProjection(projBytes)
		if projErr != nil {
			return nil, nil, linkcheck.Result{}, hide("parse frozen law projection "+entry.Country, projErr)
		}
		reportReleases = append(reportReleases, CheckLinksLawRelease{
			Country:         entry.Country,
			Rel:             entry.Rel,
			Sequence:        entry.Sequence,
			ManifestSHA256:  entry.ManifestSHA,
			DumpSHA256:      entry.DumpSHA,
			KnowledgeSHA256: frozen.outputs[knowledgeName],
		})
		linksByCountry[entry.Country] = parsedKnowledge.ControlLawLinks
		projections[entry.Country] = proj
	}

	res, checkErr := linkcheck.Check(linksByCountry, indexedControls, projections)
	if checkErr != nil {
		return nil, nil, linkcheck.Result{}, hide("validate control-law links", checkErr)
	}
	return reportReleases, controls, res, nil
}
