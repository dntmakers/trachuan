package embedding

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
)

const maxRegistryFileBytes = 1 << 20

var (
	reportTextPattern   = regexp.MustCompile(`^[!-~]+$`)
	loadedModulePattern = regexp.MustCompile(`^[!-~]+ [!-~]+$`)
)

func readRegistryFile(directory fs.FS, name string) (_ []byte, err error) {
	file, err := directory.Open(name)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", name, err)
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	raw, err := io.ReadAll(io.LimitReader(file, maxRegistryFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	if len(raw) > maxRegistryFileBytes {
		return nil, fmt.Errorf("%s exceeds the size limit of %d bytes", name, maxRegistryFileBytes)
	}
	return raw, nil
}

func readReports(directory fs.FS) (map[string]Recipe, error) {
	entries, err := fs.ReadDir(directory, ".")
	if err != nil {
		return nil, fmt.Errorf("list recipe files: %w", err)
	}
	reports := make(map[string]Recipe, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || path.Ext(name) != ".json" {
			return nil, fmt.Errorf("unexpected file %q", name)
		}
		if name == registryFile {
			continue
		}
		raw, readErr := readRegistryFile(directory, name)
		if readErr != nil {
			return nil, readErr
		}
		var report Recipe
		if err = decodeClosed(raw, &report); err != nil {
			return nil, fmt.Errorf("decode %s: %w", name, err)
		}
		if err = validateReport(report); err != nil {
			return nil, fmt.Errorf("incomplete report %s: %w", name, err)
		}
		hash := report.Hash()
		if _, ok := reports[hash]; ok {
			return nil, fmt.Errorf("ambiguous report %s: another file has digest %s", name, hash)
		}
		reports[hash] = report
	}
	return reports, nil
}

func validateReport(r Recipe) error {
	for name, value := range map[string]string{
		"model": r.Model, "revision": r.Revision, "resolved_revision": r.ResolvedRevision, "tokenizer_revision": r.TokenizerRevision,
	} {
		if !reportTextPattern.MatchString(value) {
			return fmt.Errorf("%s is not printable text", name)
		}
	}
	for name, value := range map[string]string{
		"language": r.Language, "tokenizer_library": r.TokenizerLibrary, "runtime_library": r.RuntimeLibrary,
	} {
		if !loadedModulePattern.MatchString(value) {
			return fmt.Errorf("%s is not a name and a version", name)
		}
	}
	if !digestPattern.MatchString(r.TokenizerSHA256) || !digestPattern.MatchString(r.WeightsSHA256) {
		return errors.New("a file hash is not a digest")
	}
	if r.Dimensions < 1 || r.TokenCap < 1 {
		return errors.New("dimensions and token_cap must be positive")
	}
	if r.Pooling != "cls" || r.Normalization != "l2-float32" || r.Input != "raw" || !r.SpecialTokens || r.Truncation {
		return errors.New("fixed fields differ from the report contract")
	}
	document := r.Runtime == "document" && r.Backend == "torch-mps" && r.Precision == "fp16"
	query := r.Runtime == "query" && r.Backend == "onnxruntime-cpu" && r.Precision == "int8"
	if !document && !query {
		return errors.New("runtime, backend and precision name no side")
	}
	return nil
}

func sideReport(reports map[string]Recipe, side, hash string) (Recipe, error) {
	if !digestPattern.MatchString(hash) {
		return Recipe{}, fmt.Errorf("%s hash is not a digest", side)
	}
	report, ok := reports[hash]
	if !ok {
		return Recipe{}, fmt.Errorf("no report for %s digest %s", side, hash)
	}
	if report.Runtime != side {
		return Recipe{}, fmt.Errorf("report side of digest %s is %s, want %s", hash, report.Runtime, side)
	}
	return report, nil
}
