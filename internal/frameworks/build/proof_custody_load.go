//go:build frameworksproof

package build

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

type custodyMemberSpec struct {
	retain    bool
	exactSize int64
	maxSize   int64
}

const stepManifestBasename = "manifest" + ".json"

func loadCustodyTree(base, step string, manifestRaw []byte, outputs map[string]string, specFor func(rel string, files map[string][]byte) (custodyMemberSpec, error)) (map[string][]byte, map[string]string, map[string]bool, map[string]int64, error) {
	files := map[string][]byte{}
	hashes := map[string]string{}
	loaded := map[string]bool{}
	sizes := map[string]int64{}
	seen := map[string]bool{}
	seenManifest := false
	rootDir, err := ProofOpenCheckedDir(base, step)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	var walk func(dir *os.File, dirPath string, relPrefix string) error
	walk = func(dir *os.File, dirPath string, relPrefix string) error {
		defer func() { _ = dir.Close() }()
		entries, readErr := dir.ReadDir(-1)
		if readErr != nil {
			return hide("read private directory", readErr)
		}
		slices.SortFunc(entries, func(a, b os.DirEntry) int {
			return strings.Compare(a.Name(), b.Name())
		})
		dirFD := int(dir.Fd())
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink != 0 {
				return unsafePathError{fmt.Errorf("artifact tree contains symlink")}
			}
			relFromStep := entry.Name()
			if relPrefix != "" {
				relFromStep = relPrefix + "/" + entry.Name()
			}
			if entry.IsDir() {
				childDir, childPath, childErr := proofOpenCheckedChild(dirFD, dirPath, entry.Name())
				if childErr != nil {
					return childErr
				}
				if walkErr := walk(childDir, childPath, relFromStep); walkErr != nil {
					return walkErr
				}
				continue
			}
			if !entry.Type().IsRegular() {
				return unsafePathError{fmt.Errorf("artifact is not a regular file")}
			}
			expected, inOutputs := outputs[relFromStep]
			if !inOutputs {
				if relPrefix != "" || entry.Name() != stepManifestBasename || seenManifest {
					return fmt.Errorf("output validation failed")
				}
				gotManifest, readManErr := proofReadPrivateAt(dirFD, entry.Name(), -1, maxProofManifestBytes)
				if readManErr != nil {
					return readManErr
				}
				if !bytes.Equal(gotManifest, manifestRaw) {
					return fmt.Errorf("output validation failed")
				}
				seenManifest = true
				continue
			}
			spec, specErr := specFor(relFromStep, files)
			if specErr != nil {
				return specErr
			}
			if spec.retain {
				data, readFileErr := proofReadPrivateAt(dirFD, entry.Name(), spec.exactSize, spec.maxSize)
				if readFileErr != nil {
					return readFileErr
				}
				if digest(data) != expected {
					return fmt.Errorf("snapshot input changed")
				}
				if data == nil {
					data = []byte{}
				}
				files[relFromStep] = data
				loaded[relFromStep] = true
				sizes[relFromStep] = int64(len(data))
			} else {
				actual, size, hashErr := proofHashPrivateAt(dirFD, entry.Name(), spec.exactSize, spec.maxSize)
				if hashErr != nil {
					return hashErr
				}
				if actual != expected {
					return fmt.Errorf("snapshot input changed")
				}
				hashes[relFromStep] = actual
				sizes[relFromStep] = size
			}
			seen[relFromStep] = true
		}
		return nil
	}
	if err = walk(rootDir, filepath.Join(base, step), ""); err != nil {
		return nil, nil, nil, nil, err
	}
	if !seenManifest || len(seen) != len(outputs) {
		return nil, nil, nil, nil, fmt.Errorf("output validation failed")
	}
	return files, hashes, loaded, sizes, nil
}

func loadCustodySnapshot(base string, table parse.Table, manifestRaw []byte, parseSources bool) (*snapshotParseInputs, error) {
	const step = "snapshot"
	m, err := decodeSnapshotManifest(manifestRaw)
	if err != nil {
		return nil, err
	}
	if err = checkExactStepManifest(step, manifestRaw, m); err != nil {
		return nil, err
	}
	regDir, err := ProofOpenCheckedDir(base, step, "sources")
	if err != nil {
		return nil, err
	}
	regData, err := proofReadPrivateAt(int(regDir.Fd()), "frameworks.yaml", -1, maxProofRegistryBytes)
	_ = regDir.Close()
	if err != nil {
		return nil, err
	}
	if m.Outputs["sources/frameworks.yaml"] == "" || digest(regData) != m.Outputs["sources/frameworks.yaml"] {
		return nil, fmt.Errorf("snapshot input changed")
	}
	reg, err := parseSnapshotRegistry(regData, table, steprecipe.OCRSelection(m.Recipe.Version) != 0)
	if err != nil {
		return nil, hide("validate registry", err)
	}
	declaredSizes, consumed, err := snapshotCustodyPolicy(reg, table, m, parseSources)
	if err != nil {
		return nil, err
	}
	files, hashes, loaded, _, err := loadCustodyTree(
		base,
		step,
		manifestRaw,
		m.Outputs,
		func(name string, loadedFiles map[string][]byte) (custodyMemberSpec, error) {
			return proofCustodyMemberSpec(step, name, declaredSizes, consumed, loadedFiles)
		},
	)
	if err != nil {
		return nil, err
	}
	for _, opt := range optionalSnapshotInputs(m.Recipe.Version) {
		if _, exists := m.Outputs[opt]; !exists {
			loaded[opt] = true
		}
	}
	for _, opt := range []string{previousGoldenInput, runModeFile} {
		if _, exists := m.Outputs[opt]; !exists {
			loaded[opt] = true
		}
	}
	frozen := &snapshotParseInputs{
		dir:          filepath.Join(base, step),
		manifestHash: digest(manifestRaw),
		manifestData: append([]byte(nil), manifestRaw...),
		outputs:      m.Outputs,
		manifest:     m,
		files:        files,
		hashes:       hashes,
		loaded:       loaded,
		registry:     reg,
		sources:      map[string][]byte{},
	}
	if parseSources {
		if err = frozen.loadParseInputs(); err != nil {
			return nil, err
		}
	}
	return frozen, nil
}

func snapshotCustodyPolicy(reg *registry.Registry, table parse.Table, m manifest, parseSources bool) (map[string]int64, map[string]bool, error) {
	declaredSizes := map[string]int64{}
	consumed := map[string]bool{
		"sources/frameworks.yaml":        true,
		"sources/frameworks-floors.yaml": true,
		"trachuan/golden.csv":            true,
		"trachuan/golden-review.yaml":    true,
		"trachuan/floors.yaml":           true,
		"trachuan/ocr-waivers.yaml":      true,
		ocrApprovalsInput:                true,
		previousReportInput:              true,
		previousGoldenInput:              true,
	}
	if m.LawReleases != nil {
		for _, entry := range *m.LawReleases {
			for _, name := range lawFrozenInputs(entry.Country) {
				consumed[name] = true
			}
		}
	}
	if parseSources {
		consumed["trachuan/titles.csv"] = true
	} else {
		consumed["gap-kinds.json"] = true
		consumed["gaps.jsonl"] = true
		consumed[previousIdentityInput] = true
		consumed[previousManifestInput] = true
		consumed[mappingEdgesInput] = true
	}
	for _, v := range releaseVersions(reg) {
		for _, f := range v.Files {
			declaredSizes["files/"+f.Path] = f.Size
			if !parseSources && f.Parser != "" {
				consumed["files/"+f.Path] = true
			}
		}
		selected, err := v.SelectedSourceWithTable(table)
		if err != nil {
			return nil, nil, hide("select source", err)
		}
		consumed["files/"+selected.Path] = true
	}
	return declaredSizes, consumed, nil
}

func proofCustodyMemberSpec(step, name string, declaredSizes map[string]int64, consumed map[string]bool, loadedFiles map[string][]byte) (custodyMemberSpec, error) {
	if step == "snapshot" {
		exact := int64(-1)
		if sz, ok := declaredSizes[name]; ok {
			exact = sz
		}
		maxSize := snapshotMemberLimit(name)
		if exact < 0 && maxSize < 0 {
			return custodyMemberSpec{}, fmt.Errorf("artifact size bound missing")
		}
		return custodyMemberSpec{retain: consumed[name], exactSize: exact, maxSize: maxSize}, nil
	}
	switch step {
	case "parse":
		switch name {
		case "controls.jsonl", "catalogs.jsonl", "gaps.jsonl":
			return custodyMemberSpec{retain: true, exactSize: -1, maxSize: maxProofConsumedBytes}, nil
		}
	case "relate":
		switch name {
		case "edges.jsonl", "gaps.jsonl":
			return custodyMemberSpec{retain: true, exactSize: -1, maxSize: maxProofConsumedBytes}, nil
		case knowledgeReportOutput:
			return custodyMemberSpec{retain: true, exactSize: -1, maxSize: MaxPreviousReportBytes}, nil
		}
	case "chunk":
		switch name {
		case "chunks.jsonl", "gaps.jsonl":
			return custodyMemberSpec{retain: true, exactSize: -1, maxSize: maxProofConsumedBytes}, nil
		}
	case "embed":
		if name == "gaps.jsonl" {
			return custodyMemberSpec{retain: true, exactSize: -1, maxSize: maxProofConsumedBytes}, nil
		}
		parts := strings.Split(name, "/")
		if len(parts) == 3 && parts[0] == "artifacts" && parts[1] != "" {
			switch parts[2] {
			case "MANIFEST.sha256":
				return custodyMemberSpec{retain: false, exactSize: -1, maxSize: maxProofManifestBytes}, nil
			case "index.json":
				return custodyMemberSpec{retain: false, exactSize: -1, maxSize: maxProofConsumedBytes}, nil
			case "report.json":
				return custodyMemberSpec{retain: false, exactSize: -1, maxSize: MaxPreviousReportBytes}, nil
			case "vectors.f32":
				return custodyMemberSpec{retain: false, exactSize: -1, maxSize: maxProofVectorsBytes}, nil
			}
		}
	case "build":
		switch name {
		case "cases.jsonl", downstreamIdentityOutput, downstreamChangesOutput:
			return custodyMemberSpec{retain: true, exactSize: -1, maxSize: maxProofConsumedBytes}, nil
		case "frameworks.dump":
			sz, ok := declaredBuildDumpSize(loadedFiles)
			if !ok {
				return custodyMemberSpec{}, fmt.Errorf("artifact size bound missing")
			}
			return custodyMemberSpec{retain: false, exactSize: sz, maxSize: -1}, nil
		}
		if strings.HasSuffix(name, ".json") && !strings.Contains(name, "/") {
			return custodyMemberSpec{retain: true, exactSize: -1, maxSize: MaxPreviousReportBytes}, nil
		}
	case "evaluate":
		switch name {
		case "report.json", pairedAbstentionOutput:
			return custodyMemberSpec{retain: true, exactSize: -1, maxSize: MaxPreviousReportBytes}, nil
		case downstreamIdentityOutput, downstreamChangesOutput:
			return custodyMemberSpec{retain: false, exactSize: -1, maxSize: maxProofConsumedBytes}, nil
		}
	}
	return custodyMemberSpec{}, fmt.Errorf("artifact size bound missing")
}

func snapshotMemberLimit(name string) int64 {
	if limit := privateInputLimit(name); limit >= 0 {
		return limit
	}
	if name == runModeFile {
		return 64
	}
	if strings.HasPrefix(name, "files/") {
		return maxProofSourceBytes
	}
	if strings.HasPrefix(name, "ocr/") {
		return maxProofConsumedBytes
	}
	switch name {
	case "sources/frameworks.yaml", "sources/frameworks-floors.yaml", "trachuan/floors.yaml", "trachuan/golden-review.yaml", "gap-kinds.json":
		return maxProofRegistryBytes
	case "trachuan/golden.csv", "trachuan/titles.csv", "gaps.jsonl":
		return maxProofConsumedBytes
	default:
		return -1
	}
}

func cloneSnapshotInputs(src *snapshotParseInputs) *snapshotParseInputs {
	cp := *src
	cp.files = make(map[string][]byte, len(src.files))
	for k, v := range src.files {
		cp.files[k] = v
	}
	cp.hashes = make(map[string]string, len(src.hashes))
	for k, v := range src.hashes {
		cp.hashes[k] = v
	}
	cp.loaded = make(map[string]bool, len(src.loaded))
	for k, v := range src.loaded {
		cp.loaded[k] = v
	}
	return &cp
}

func loadCustodyStep(base, step string, state *runState, manifestRaw []byte) (map[string]int64, error) {
	f, err := state.captureBytes(base, step, manifestRaw)
	if err != nil {
		return nil, err
	}
	if err = checkExactStepManifest(step, manifestRaw, f.manifest); err != nil {
		return nil, err
	}
	files, hashes, loaded, sizes, err := loadCustodyTree(
		base,
		step,
		manifestRaw,
		f.manifest.Outputs,
		func(name string, loadedFiles map[string][]byte) (custodyMemberSpec, error) {
			return proofCustodyMemberSpec(step, name, nil, nil, loadedFiles)
		},
	)
	if err != nil {
		return nil, err
	}
	f.data.files = files
	f.data.hashes = hashes
	f.data.loaded = loaded
	return sizes, nil
}

func declaredBuildDumpSize(files map[string][]byte) (int64, bool) {
	for name, data := range files {
		if !strings.HasSuffix(name, ".json") || strings.Contains(name, "/") {
			continue
		}
		var doc struct {
			Dump *struct {
				Size int64 `json:"size"`
			} `json:"dump"`
		}
		if json.Unmarshal(data, &doc) == nil && doc.Dump != nil && doc.Dump.Size > 0 {
			return doc.Dump.Size, true
		}
	}
	return 0, false
}
