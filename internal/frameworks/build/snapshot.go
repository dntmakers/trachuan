package build

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

func readRegistry(path string, tables ...parse.Table) (*registry.Registry, error) {
	var table parse.Table
	if len(tables) > 0 {
		table = tables[0]
	}
	data, err := readFile(path)
	if err != nil {
		return nil, err
	}
	reg, err := registry.ParseWithTable(bytes.NewReader(data), table)
	if err != nil {
		return nil, hide("validate registry", err)
	}
	return reg, nil
}

func releaseVersions(reg *registry.Registry) []registry.Framework {
	var versions []registry.Framework
	for _, v := range reg.Frameworks {
		if v.Parser != "" {
			versions = append(versions, v)
		}
	}
	sort.Slice(versions, func(i, j int) bool {
		a, b := versions[i], versions[j]
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		ad, bd := "", ""
		if a.Released != nil {
			ad = *a.Released
		}
		if b.Released != nil {
			bd = *b.Released
		}
		if ad != bd {
			return ad < bd
		}
		if a.Ordinal != b.Ordinal {
			return a.Ordinal < b.Ordinal
		}
		return a.Version < b.Version
	})
	ordered, err := orderedVersions(versions)
	if err == nil {
		return ordered
	}
	return versions
}

func snapshotWithCapture(ctx context.Context, dir, sourceDir, work string, table parse.Table, stage *stagedOutputs, pair recipePair, capture OCRCapture, count func(context.Context, []byte) (int, error)) (map[string]*string, error) {
	data, err := readFile("sources/frameworks.yaml")
	if err != nil {
		return nil, err
	}
	return snapshotWithRegistry(ctx, dir, sourceDir, work, table, stage, pair, capture, count, data)
}

func snapshotWithRegistry(ctx context.Context, dir, sourceDir, work string, table parse.Table, stage *stagedOutputs, pair recipePair, capture OCRCapture, count func(context.Context, []byte) (int, error), data []byte) (map[string]*string, error) {
	return snapshotWithPredecessor(ctx, dir, sourceDir, work, "", table, stage, pair, capture, count, data, nil, false, nil, lawRunOptions{})
}

func snapshotWithPredecessor(ctx context.Context, dir, sourceDir, work, currentRel string, table parse.Table, stage *stagedOutputs, pair recipePair, capture OCRCapture, count func(context.Context, []byte) (int, error), data []byte, verify predecessorVerifier, skipPredecessor bool, lawSelections []lawinput.Selection, lawOpts lawRunOptions) (map[string]*string, error) {
	selection := steprecipe.OCRSelection(pair.snapshot)
	reg, err := parseSnapshotRegistry(data, table, selection != 0)
	if err != nil {
		return nil, hide("validate registry", err)
	}
	if len(releaseVersions(reg)) == 0 {
		return nil, fmt.Errorf("no release versions")
	}
	root, err := os.OpenRoot(sourceDir)
	if err != nil {
		return nil, hide("open private inputs", err)
	}
	defer func() { _ = root.Close() }()
	var predecessor *verifiedPredecessor
	var lawInputs []frozenLawCountry
	if pair.snapshot == 4 {
		if !skipPredecessor {
			predecessor, err = verifyStagedPredecessor(ctx, root, sourceDir, work, currentRel, verify)
			if err != nil {
				return nil, err
			}
		}
		lawInputs, err = prepareLawInputs(ctx, work, lawSelections, lawOpts)
		if err != nil {
			return nil, err
		}
	} else if len(lawSelections) > 0 {
		return nil, fmt.Errorf("law release selections require snapshot version 4")
	}
	if err = writeFile(dir, "sources/frameworks.yaml", data, stage); err != nil {
		return nil, err
	}
	if err = writeJSON(dir, "gap-kinds.json", gapKinds(), stage); err != nil {
		return nil, err
	}
	for _, v := range releaseVersions(reg) {
		for _, file := range v.Files {
			if contextErr := ctx.Err(); contextErr != nil {
				return nil, contextErr
			}
			name, readErr := checkedSourceFile(sourceDir, file.Path)
			if readErr != nil {
				return nil, readErr
			}
			if err = os.Setenv("FRAMEWORKS_SOURCE_DIR", sourceDir); err != nil {
				return nil, hide("set source directory", err)
			}
			original := file.Path
			file.Path = name
			registered := registry.Registry{Frameworks: []registry.Framework{{Files: []registry.File{file}}}}
			source, readErr := registered.Read(name)
			if readErr != nil {
				return nil, hide("read registered source", readErr)
			}
			if err = writeFile(dir, "files/"+original, source, stage); err != nil {
				return nil, err
			}
		}
	}
	if err = snapshotPublicFloors(dir, stage); err != nil {
		return nil, err
	}
	var waivers, approvals []byte
	for _, name := range optionalPrivateInputs(pair.snapshot) {
		if pair.snapshot == 4 && name == previousReportInput {
			continue
		}
		checked, err := checkedSourceFile(sourceDir, name)
		if err != nil {
			return nil, err
		}
		if checked != name {
			return nil, fmt.Errorf("private input must not be a symlink")
		}
		info, err := root.Lstat(checked)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, hide("inspect private input", err)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("private input is not a regular file")
		}
		var privateData []byte
		var readErr error
		switch name {
		case "trachuan/ocr-waivers.yaml":
			privateData, readErr = ReadOCRWaiver(root, checked)
			waivers = privateData
		case ocrApprovalsInput:
			privateData, readErr = ReadOCRApprovals(root, checked)
			approvals = privateData
		case mappingEdgesInput:
			privateData, readErr = readMappingEdges(root, checked)
		default:
			privateData, readErr = root.ReadFile(checked)
		}
		if readErr != nil {
			return nil, hide("read private input", readErr)
		}
		if err := writeFile(dir, name, privateData, stage); err != nil {
			return nil, err
		}
	}
	if err := freezePredecessor(dir, stage, predecessor); err != nil {
		return nil, err
	}
	if lawErr := freezeLawInputs(dir, stage, lawInputs); lawErr != nil {
		return nil, lawErr
	}
	if err := writeRows(dir, "gaps.jsonl", []Gap{}, stage); err != nil {
		return nil, err
	}
	if selection != 0 {
		request := OCRCaptureRequest{Registry: data, Waivers: waivers, Approvals: approvals, Table: table, Work: work, Output: dir, Count: count, Selection: selection}
		if err := captureSnapshot(ctx, request, capture, stage); err != nil {
			return nil, err
		}
	}
	inputs, inputErr := snapshotInputsWithMode(dir, table, pair.snapshot)
	if inputErr != nil {
		return nil, inputErr
	}
	if pair.snapshot == 4 && stage != nil {
		if addErr := addFrozenLawInputs(dir, inputs, stage.lawReleases); addErr != nil {
			return nil, addErr
		}
	}
	return inputs, nil
}

func CheckedSourceFile(source, name string) (string, error) {
	return checkedSourceFile(source, name)
}

func checkedSourceFile(source, name string) (string, error) {
	path, err := realPath(filepath.Join(source, name))
	if err != nil {
		return "", err
	}
	parent, err := checkedDir(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	path = filepath.Join(parent, filepath.Base(path))
	if !contained(path, source) {
		return "", fmt.Errorf("source file outside source directory")
	}
	name, err = filepath.Rel(source, path)
	if err != nil {
		return "", hide("resolve source file", err)
	}
	return filepath.ToSlash(name), nil
}

func snapshotInputs(dir string, tables ...parse.Table) (map[string]*string, error) {
	var table parse.Table
	if len(tables) > 0 {
		table = tables[0]
	}
	return snapshotInputsWithMode(dir, table, 2)
}

func snapshotInputsWithMode(dir string, table parse.Table, version int) (map[string]*string, error) {
	if err := checkSnapshotTree(dir); err != nil {
		return nil, err
	}
	cache := map[string][]byte{}
	loaded := map[string]bool{}
	read := func(name string, optional bool) ([]byte, error) {
		if loaded[name] {
			return cache[name], nil
		}
		data, err := readSnapshotFile(dir, name)
		if optional && errors.Is(err, fs.ErrNotExist) {
			loaded[name] = true
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		loaded[name] = true
		cache[name] = data
		return data, nil
	}
	csv, err := read("trachuan/golden.csv", true)
	if err != nil {
		return nil, err
	}
	review, err := read("trachuan/golden-review.yaml", true)
	if err != nil {
		return nil, err
	}
	if err = validateGoldenReviewData(csv, review); err != nil {
		return nil, err
	}
	data, err := read("sources/frameworks.yaml", false)
	if err != nil {
		return nil, err
	}
	reg, err := parseSnapshotRegistry(data, table, steprecipe.OCRSelection(version) != 0)
	if err != nil {
		return nil, hide("validate registry", err)
	}
	names := fixedSnapshotInputs(version)
	for _, v := range releaseVersions(reg) {
		for _, file := range v.Files {
			names = append(names, "files/"+file.Path)
		}
	}
	optional := map[string]bool{}
	for _, name := range optionalSnapshotInputs(version) {
		optional[name] = true
	}
	inputs := map[string]*string{}
	for _, name := range names {
		data, readErr := read(name, optional[name])
		if readErr != nil {
			return nil, readErr
		}
		if data == nil && optional[name] {
			inputs[name] = nil
			continue
		}
		hash := digest(data)
		inputs[name] = &hash
	}
	return inputs, nil
}

func fixedSnapshotInputs(version int) []string {
	return append([]string{"sources/frameworks.yaml", "gap-kinds.json"}, optionalSnapshotInputs(version)...)
}

func optionalSnapshotInputs(version int) []string {
	names := append(optionalPrivateInputs(version), "sources/frameworks-floors.yaml")
	if version == 4 {
		names = append(names, previousIdentityInput, previousManifestInput, previousSigstoreInput)
	}
	return names
}

func optionalPrivateInputs(version int) []string {
	names := []string{"trachuan/titles.csv", "trachuan/ocr-waivers.yaml", "trachuan/golden.csv", "trachuan/golden-review.yaml", "trachuan/floors.yaml", "trachuan/previous-report.json"}
	if version == 4 {
		names = append(names, ocrApprovalsInput, mappingEdgesInput)
	}
	return names
}

func snapshotPublicFloors(dir string, stage *stagedOutputs) error {
	raw, err := optionalArtifact("sources/frameworks-floors.yaml")
	if err != nil {
		return err
	}
	if raw == nil {
		return nil
	}
	return writeFile(dir, "sources/frameworks-floors.yaml", raw, stage)
}

func parseSnapshotRegistry(data []byte, table parse.Table, capture bool) (*registry.Registry, error) {
	if capture {
		return registry.ParseForCapture(bytes.NewReader(data), table)
	}
	return registry.ParseWithTable(bytes.NewReader(data), table)
}
