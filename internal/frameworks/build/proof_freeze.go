//go:build frameworksproof

package build

import (
	"bytes"
	"cmp"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/relate"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/releaseverify"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

const (
	ProofBaselineMode = "proof-retrieval-2"
	ProofTrialMode    = "trial-retrieval-4"
)

type PairVerifier = func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error)

func (o RunOptions) WithPairVerifier(verify PairVerifier) RunOptions {
	o.verifyPredecessor = verify
	o.law.verifySignature = verify
	return o
}

type ProofCalibrationPolicy struct {
	Name                 string  `json:"name"`
	PairVersion          int     `json:"pair_version"`
	PublicEngineSHA256   string  `json:"public_engine_sha256"`
	EntitledEngineSHA256 *string `json:"entitled_engine_sha256"`
}

type ProofRelease struct {
	Mode              string
	ManifestSHA256    string
	Inputs            map[string]*string
	Outputs           map[string]string
	Versions          [][2]string
	Recipes           map[string]json.RawMessage
	RetrievalDraft    json.RawMessage
	CalibrationPolicy ProofCalibrationPolicy
	LawReleases       json.RawMessage
	MappedCasesSHA256 string
	CaseCounts        []GoldenCaseCount
	manifest          manifest
}

func ProofWorkDir(path string) (string, error) {
	checked, err := checkedDir(path)
	if err != nil {
		return "", err
	}
	if checked != path {
		return "", unsafePathError{fmt.Errorf("work directory is not its real path")}
	}
	return checked, nil
}

func ReadProofRelease(ctx context.Context, base string, options RunOptions, marker, snapshotManifest []byte, snapshotOnly bool) (ProofRelease, error) {
	if err := ctx.Err(); err != nil {
		return ProofRelease{}, err
	}
	baseDir, err := ProofOpenCheckedDir(base)
	if err != nil {
		return ProofRelease{}, proofSnapshotFailure(err)
	}
	if snapshotOnly {
		entries, readErr := baseDir.ReadDir(-1)
		_ = baseDir.Close()
		if readErr != nil {
			return ProofRelease{}, proofFailure("io", hide("read release directory", readErr))
		}
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink != 0 {
				return ProofRelease{}, unsafePathError{fmt.Errorf("release directory contains symlink")}
			}
			switch entry.Name() {
			case ".lock", runModeFile, "snapshot":
			default:
				return ProofRelease{}, proofFailure("freeze", fmt.Errorf("release holds state after snapshot"))
			}
		}
	} else {
		_ = baseDir.Close()
	}
	var version int
	switch string(marker) {
	case ProofBaselineMode + "\n":
		version = 2
	case trialMode:
		version = 4
	default:
		return ProofRelease{}, proofFailure("freeze", fmt.Errorf("release mode is not a proof mode"))
	}
	table := options.ParserTable
	if table == nil {
		table = parse.Default()
	}
	table = table.Clone()
	if err = table.Validate(); err != nil {
		return ProofRelease{}, proofFailure("freeze", err)
	}
	options.ParserTable = table
	frozen, err := loadCustodySnapshot(base, table, snapshotManifest, true, options.OCRCapture)
	if err != nil {
		return ProofRelease{}, proofSnapshotFailure(err)
	}
	frozen.ocr = options.OCRCapture
	goldenBytes, err := checkProofSnapshotInputs(frozen)
	if err != nil {
		return ProofRelease{}, err
	}
	validation := cloneSnapshotInputs(frozen)
	inputs, err := snapshotInputsFrozen(validation)
	if err == nil {
		err = validateExistingSnapshot(ctx, validation, stepRecipe("snapshot"), inputs, options)
	}
	if err != nil {
		return ProofRelease{}, proofSnapshotFailure(err)
	}
	bound := frozen.manifest.Inputs[runModeFile]
	if bound == nil || *bound != digest(marker) || frozen.outputs[runModeFile] != digest(marker) {
		return ProofRelease{}, proofFailure("input_changed", fmt.Errorf("release mode binding changed"))
	}
	parseRecipe, err := prepareProofParseRecipe(ctx, frozen, options)
	if err != nil {
		return ProofRelease{}, err
	}
	controls, err := parseProofControls(ctx, frozen, options.PDFRuntime)
	if err != nil {
		return ProofRelease{}, err
	}
	cases, err := MapGoldenCases(bytes.NewReader(goldenBytes), frozen.registry, controls)
	if err != nil {
		return ProofRelease{}, proofFailure("freeze", err)
	}
	recipes, draft, policy, err := proofRecipes(frozen, parseRecipe, version)
	if err != nil {
		return ProofRelease{}, err
	}
	lawReleases, err := proofLawReleases(frozen.manifest.LawReleases)
	if err != nil {
		return ProofRelease{}, err
	}
	versions := [][2]string{}
	for _, v := range releaseVersions(frozen.registry) {
		versions = append(versions, [2]string{v.Code, v.Version})
	}
	slices.SortFunc(versions, func(a, b [2]string) int {
		return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1]))
	})
	return ProofRelease{
		Mode:              string(marker[:len(marker)-1]),
		ManifestSHA256:    frozen.manifestHash,
		Inputs:            frozen.manifest.Inputs,
		Outputs:           frozen.outputs,
		Versions:          versions,
		Recipes:           recipes,
		RetrievalDraft:    draft,
		CalibrationPolicy: policy,
		LawReleases:       lawReleases,
		MappedCasesSHA256: RecipeSHA256(cases),
		CaseCounts:        CountGoldenCases(cases),
		manifest:          frozen.manifest,
	}, nil
}

func (r ProofRelease) SameExceptMode(other ProofRelease) bool {
	left, leftErr := json.Marshal(withoutRunMode(r.manifest))
	right, rightErr := json.Marshal(withoutRunMode(other.manifest))
	return leftErr == nil && rightErr == nil && equalJSON(left, right)
}

func prepareProofParseRecipe(ctx context.Context, frozen *snapshotParseInputs, options RunOptions) (recipe, error) {
	reg := frozen.registry
	table := options.ParserTable
	needsPDF := false
	for _, v := range releaseVersions(reg) {
		if table.NeedsPDF(v.Parser) {
			needsPDF = true
		}
	}
	pdfIdentity := ""
	if needsPDF && availablePDFRuntime(options.PDFRuntime) {
		pdfIdentity = options.PDFRuntime.RuntimeIdentity()
		if pdfIdentity == "" {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return recipe{}, ctxErr
			}
			return recipe{}, proofFailure("runtime", fmt.Errorf("PDF runtime configuration error"))
		}
	}
	r, err := pdfParseRecipe(reg, pdfIdentity, table)
	if err != nil {
		if strings.Contains(err.Error(), "PDF runtime") {
			return recipe{}, proofFailure("runtime", err)
		}
		return recipe{}, proofFailure("freeze", err)
	}
	if selection := steprecipe.OCRSelection(frozen.manifest.Recipe.Version); selection != 0 {
		r, err = parseRecipeOCR(r, table, selection)
		if err != nil {
			return recipe{}, proofFailure("freeze", err)
		}
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return recipe{}, proofFailure("freeze", err)
	}
	if _, err = steprecipe.DecodeStep("parse", raw, table); err != nil {
		return recipe{}, proofFailure("freeze", fmt.Errorf("invalid parse recipe"))
	}
	if _, pdfRequired := r.Parameters["pdf_runtime_sha256"]; pdfRequired {
		if verifyErr := options.PDFRuntime.VerifyRuntime(ctx); verifyErr != nil || options.PDFRuntime.RuntimeIdentity() != pdfIdentity {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return recipe{}, ctxErr
			}
			return recipe{}, proofFailure("runtime", fmt.Errorf("PDF runtime verification failed"))
		}
	}
	return r, nil
}

func parseProofControls(ctx context.Context, frozen *snapshotParseInputs, extractor PDFExtractor) ([]Control, error) {
	reg := frozen.registry
	table := reg.ParserTable
	titles := map[relate.Key]string{}
	if frozen.titles != nil {
		var err error
		titles, err = parseTitles(frozen.titles)
		if err != nil {
			return nil, proofFailure("freeze", err)
		}
	}
	var decisions map[OCREditionKey]OCRGateDecision
	selection := steprecipe.OCRSelection(frozen.manifest.Recipe.Version)
	if selection != 0 {
		if frozen.ocr == nil {
			return nil, proofFailure("freeze", fmt.Errorf("OCR gate unavailable"))
		}
		var err error
		decisions, err = frozen.ocr.Gate(frozen.dir, reg, frozen.manifest.Outputs, frozen.waivers, frozen.approvals, selection)
		if err != nil {
			return nil, proofFailure("freeze", err)
		}
	}
	versions := releaseVersions(reg)
	if _, err := orderedVersions(versions); err != nil {
		return nil, proofFailure("freeze", err)
	}
	var catalogs []catalog
	titleCatalog := newTitleCatalog()
	for _, v := range versions {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		file, err := v.SelectedSourceWithTable(table)
		if err != nil {
			return nil, proofFailure("freeze", err)
		}
		data, ok := frozen.sources[file.Path]
		if !ok {
			return nil, proofFailure("freeze", fmt.Errorf("snapshot source missing"))
		}
		var pages []string
		entry, _ := table.Requirements(v.Parser)
		if entry.OCRPages && selection != 0 {
			decision, exists := decisions[OCREditionKey{Code: v.Code, Version: v.Version}]
			if !exists {
				return nil, proofFailure("freeze", fmt.Errorf("OCR gate decision missing"))
			}
			if !decision.Admitted {
				titleCatalog.blocked[OCREditionKey{Code: v.Code, Version: v.Version}] = true
				catalogs = append(catalogs, catalog{v.Code, v.Version, "", []parse.Node{}})
				continue
			}
			pages = decision.Pages
		}
		result, err := parseSourceWithOCR(ctx, v, data, extractor, table, pages)
		if err != nil {
			return nil, proofFailure("freeze", err)
		}
		if err = validateLineage(result.Nodes); err != nil {
			return nil, proofFailure("freeze", err)
		}
		catalogs = append(catalogs, catalog{v.Code, v.Version, "", result.Nodes})
		titleCatalog.add(v, result.Nodes)
	}
	if _, err := titleCatalog.validate(titles, false); err != nil {
		return nil, proofFailure("freeze", err)
	}
	var controls []Control
	for i, v := range versions {
		var rows []Control
		for _, n := range catalogs[i].Nodes {
			row := Control{Code: v.Code, Version: v.Version, Citation: n.Citation, CitationNorm: n.CitationNorm, Kind: n.Kind, Ordinal: n.Ordinal, Status: n.Status}
			if n.Kind == "amendment" {
				citation := n.Citation
				row.Amends = &citation
			}
			rows = append(rows, row)
		}
		sort.Slice(rows, func(a, b int) bool { return rows[a].CitationNorm < rows[b].CitationNorm })
		controls = append(controls, rows...)
	}
	if err := validateAmendments(versions, controls, table); err != nil {
		return nil, proofFailure("freeze", err)
	}
	return controls, nil
}

func checkProofSnapshotInputs(frozen *snapshotParseInputs) ([]byte, error) {
	for _, name := range []string{"trachuan/golden.csv", "trachuan/golden-review.yaml", "sources/frameworks-floors.yaml", "trachuan/floors.yaml"} {
		if _, ok := frozen.outputs[name]; !ok {
			return nil, proofFailure("freeze", fmt.Errorf("snapshot missing required %s", name))
		}
	}
	golden, err := frozen.read("trachuan/golden.csv", false)
	if err != nil {
		return nil, proofSnapshotFailure(err)
	}
	if _, err = goldenColumns(csv.NewReader(bytes.NewReader(golden))); err != nil {
		return nil, proofFailure("freeze", err)
	}
	if _, err = frozen.read("trachuan/golden-review.yaml", false); err != nil {
		return nil, proofSnapshotFailure(err)
	}
	for _, name := range []string{"sources/frameworks-floors.yaml", "trachuan/floors.yaml"} {
		raw, readErr := frozen.read(name, false)
		if readErr != nil {
			return nil, proofSnapshotFailure(readErr)
		}
		if _, parseErr := parseFloors(raw); parseErr != nil {
			return nil, proofFailure("freeze", parseErr)
		}
	}
	return golden, nil
}

func proofRecipes(frozen *snapshotParseInputs, parseStep recipe, version int) (map[string]json.RawMessage, json.RawMessage, ProofCalibrationPolicy, error) {
	built, err := buildRecipeFor(version, frozen.registry)
	if err != nil {
		return nil, nil, ProofCalibrationPolicy{}, proofFailure("freeze", err)
	}
	values := map[string]any{"build": built, "parse": parseStep, "snapshot": frozen.manifest.Recipe}
	for _, step := range []string{"relate", "chunk", "embed", "evaluate"} {
		values[step] = stepRecipe(step)
	}
	recipes := make(map[string]json.RawMessage, len(values))
	for name, value := range values {
		canonical, canonicalErr := canonicalValue(value)
		if canonicalErr != nil {
			return nil, nil, ProofCalibrationPolicy{}, proofFailure("internal", canonicalErr)
		}
		recipes[name] = canonical
	}
	draftRaw, err := canonicalValue(built.Parameters["retrieval_recipe"])
	if err != nil {
		return nil, nil, ProofCalibrationPolicy{}, proofFailure("internal", err)
	}
	draft, err := steprecipe.DecodeRetrieval(draftRaw)
	if err != nil {
		return nil, nil, ProofCalibrationPolicy{}, proofFailure("internal", err)
	}
	name, _ := built.Parameters["calibration"].(string)
	dense, lex := denseRecipe(), lexical.Recipe1()
	policy := ProofCalibrationPolicy{
		Name:               name,
		PairVersion:        1,
		PublicEngineSHA256: steprecipe.CalibrationHash(draft, dense, lex),
	}
	if version == 4 {
		policy.PairVersion = 2
		entitled := steprecipe.EntitledCalibrationHash(draft, dense, lex)
		policy.EntitledEngineSHA256 = &entitled
	}
	return recipes, draftRaw, policy, nil
}
