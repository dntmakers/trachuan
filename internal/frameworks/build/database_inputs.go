package build

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/relate"
	"danny.vn/trachuan/internal/frameworks/releaserow"
)

type stepProvenance = releaserow.Provenance

type databaseInputs struct {
	build       recipe
	parserTable parse.Table
	versions    []registry.Framework
	controls    []Control
	chunks      []Chunk
	edges       []relate.TypedEdge
	lawReleases []lawRelease
	gaps        []Gap
	textSources map[string]string
	steps       map[string]stepProvenance
	cases       []GoldenCase
	caseHash    string
	state       *runState
}

func (d databaseInputs) retrievalDraft() map[string]any {
	return d.build.Parameters["retrieval_recipe"].(map[string]any)
}

func (d databaseInputs) relateRecipeVersion() int {
	if step, ok := d.steps["relate"]; ok {
		return step.Recipe.Version
	}
	return 0
}

func readDatabaseInputs(base string, frozen *snapshotParseInputs) (databaseInputs, error) {
	return readDatabaseInputsContext(context.Background(), base, frozen, buildRecipe())
}

func readDatabaseInputsContext(ctx context.Context, base string, frozen *snapshotParseInputs, build recipe) (databaseInputs, error) {
	d := databaseInputs{build: build}
	d.parserTable = frozen.registry.ParserTable
	d.state = frozen.artifactState()
	d.state.parserTable = d.parserTable
	reg := frozen.registry
	policy, err := frozen.read("gap-kinds.json", false)
	if err != nil {
		return d, err
	}
	expected, err := json.Marshal(gapKinds())
	if err != nil {
		return d, hide("encode gap kind table", err)
	}
	if !equalJSON(policy, expected) {
		return d, fmt.Errorf("gap kind table changed")
	}
	d.versions = releaseVersions(reg)
	if frozen.manifest.LawReleases != nil {
		d.lawReleases = slices.Clone(*frozen.manifest.LawReleases)
	}
	if d.controls, err = readStepRows[Control](frozen, base, "parse", "controls.jsonl"); err != nil {
		return d, err
	}
	if d.textSources, err = frozen.catalogProvenance(base); err != nil {
		return d, err
	}
	if d.cases, d.caseHash, err = frozen.goldenCases(d.controls); err != nil {
		return d, err
	}

	if d.chunks, err = readStepRows[Chunk](frozen, base, "chunk", "chunks.jsonl"); err != nil {
		return d, err
	}
	if d.edges, err = readRelateRows(frozen, base); err != nil {
		return d, err
	}
	relateArtifact, err := frozen.artifactState().capture(base, "relate")
	if err != nil {
		return d, err
	}
	if relateArtifact.manifest.Recipe.Version >= 5 {
		if err = verifyRelateArtifact(ctx, frozen, base, relateArtifact.manifest.Recipe.Version); err != nil {
			return d, err
		}
	}
	d.steps = map[string]stepProvenance{}
	access := map[string]string{}
	for _, v := range d.versions {
		access[v.Code+":"+v.Version] = v.Access
	}
	seen := map[string]bool{}
	for _, step := range []string{"snapshot", "parse", "relate", "chunk", "embed"} {
		m := frozen.manifest
		if step != "snapshot" {
			artifact, captureErr := d.state.capture(base, step)
			if captureErr != nil {
				return d, captureErr
			}
			m = artifact.manifest
		}
		var raw []byte
		d.steps[step] = stepProvenance{Recipe: m.Recipe, InputHash: stepInputHash(m.Inputs)}
		var gaps []Gap
		if step == "snapshot" {
			raw, err = frozen.read("gaps.jsonl", false)
			if err == nil {
				gaps, err = decodeRows[Gap](raw)
			}
		} else {
			gaps, err = readStepRows[Gap](frozen, base, step, "gaps.jsonl")
		}
		if err != nil {
			return d, err
		}
		for _, g := range gaps {
			if _, _, err = classifyGap(g.Kind, access[g.Code+":"+g.Version]); err != nil {
				return d, err
			}
			var detail string
			if detail, err = gapDetail(g); err != nil {
				return d, err
			}
			key, _ := json.Marshal([]string{g.Kind, g.Code, g.Version, gapSubject(g), detail})
			if seen[string(key)] {
				return d, fmt.Errorf("duplicate gap key")
			}
			seen[string(key)] = true
			d.gaps = append(d.gaps, g)
		}
	}
	return d, nil
}

func gapSubject(g Gap) string {
	if g.Citation != nil {
		return *g.Citation
	}
	return "fw:" + g.Code + ":" + g.Version
}

func (frozen *snapshotParseInputs) goldenCases(controls []Control) ([]GoldenCase, string, error) {
	caseData, err := frozen.read("trachuan/golden.csv", true)
	if err != nil {
		return nil, "", err
	}
	review, err := frozen.read("trachuan/golden-review.yaml", true)
	if err != nil {
		return nil, "", err
	}
	if err = validateGoldenReviewData(caseData, review); err != nil {
		return nil, "", err
	}
	if caseData == nil {
		return nil, "", nil
	}
	cases, err := MapGoldenCases(bytes.NewReader(caseData), frozen.registry, controls)
	if err != nil {
		return nil, "", err
	}
	return cases, digest(caseData), nil
}
