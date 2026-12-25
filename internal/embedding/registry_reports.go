package embedding

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"regexp"
	"slices"
)

const (
	registryFile       = "compatibility.json"
	maxRecipeFileBytes = 1 << 20
)

var (
	recipeFilePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*\.json$`)
	textPattern       = regexp.MustCompile(`^[!-~]+$`)
	componentPattern  = regexp.MustCompile(`^[!-~]+ [!-~]+$`)
)

func listRecipeFiles(directory fs.FS) ([]string, error) {
	entries, err := fs.ReadDir(directory, ".")
	if err != nil {
		return nil, fmt.Errorf("list recipe files: %w", withoutPath(err))
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if !recipeFilePattern.MatchString(name) {
			return nil, broken(ruleFileName, "%s", quoted(name))
		}
		if !entry.Type().IsRegular() {
			return nil, broken(ruleFileType, "%s is not a regular file", quoted(name))
		}
		names = append(names, name)
	}
	if !slices.Contains(names, registryFile) {
		return nil, broken(ruleMissingRegistry, "%s is absent", registryFile)
	}
	return names, nil
}

func readRecipeFile(directory fs.FS, name string) (_ []byte, err error) {
	file, err := directory.Open(name)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", quoted(name), withoutPath(err))
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	raw, err := io.ReadAll(io.LimitReader(file, maxRecipeFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", quoted(name), withoutPath(err))
	}
	if len(raw) > maxRecipeFileBytes {
		return nil, broken(ruleFileSize, "%s exceeds %d bytes", quoted(name), maxRecipeFileBytes)
	}
	return raw, nil
}

func readReports(directory fs.FS, names []string) (map[string]Recipe, error) {
	reports := make(map[string]Recipe, len(names))
	for _, name := range names {
		if name == registryFile {
			continue
		}
		raw, err := readRecipeFile(directory, name)
		if err != nil {
			return nil, err
		}
		var report Recipe
		if err = decodeClosed(raw, &report); err != nil {
			return nil, fmt.Errorf("decode %s: %w", quoted(name), err)
		}
		if err = validateReport(report); err != nil {
			return nil, fmt.Errorf("report %s: %w", quoted(name), err)
		}
		hash := report.Hash()
		if _, ok := reports[hash]; ok {
			return nil, broken(ruleAmbiguousReport, "%s repeats digest %s", quoted(name), hash)
		}
		reports[hash] = report
	}
	return reports, nil
}

func ValidatePair(document, query Recipe) error {
	for _, side := range []struct {
		name   string
		report Recipe
	}{{"document", document}, {"query", query}} {
		if err := validateReport(side.report); err != nil {
			return fmt.Errorf("%s report: %w", side.name, err)
		}
		if side.report.Runtime != side.name {
			return broken(ruleReportSide, "the %s side holds a %s report", side.name, side.report.Runtime)
		}
	}
	return checkSharedFields(document, query)
}

func checkSharedFields(document, query Recipe) error {
	if document.Model != query.Model || document.ResolvedRevision != query.ResolvedRevision || document.TokenizerSHA256 != query.TokenizerSHA256 ||
		document.Pooling != query.Pooling || document.Normalization != query.Normalization || document.Dimensions != query.Dimensions {
		return broken(ruleSharedFields, "the document and query reports disagree")
	}
	return nil
}

func validateReport(r Recipe) error {
	for _, field := range []struct {
		name, value string
		pattern     *regexp.Regexp
		rule        registryRule
	}{
		{"model", r.Model, textPattern, ruleReportText},
		{"revision", r.Revision, textPattern, ruleReportText},
		{"resolved_revision", r.ResolvedRevision, textPattern, ruleReportText},
		{"tokenizer_revision", r.TokenizerRevision, textPattern, ruleReportText},
		{"tokenizer_sha256", r.TokenizerSHA256, digestPattern, ruleDigest},
		{"weights_sha256", r.WeightsSHA256, digestPattern, ruleDigest},
		{"language", r.Language, componentPattern, ruleReportComponent},
		{"tokenizer_library", r.TokenizerLibrary, componentPattern, ruleReportComponent},
		{"runtime_library", r.RuntimeLibrary, componentPattern, ruleReportComponent},
	} {
		if !field.pattern.MatchString(field.value) {
			return broken(field.rule, "%s is %s", field.name, quoted(field.value))
		}
	}
	if r.Dimensions < 1 || r.TokenCap < 1 {
		return broken(ruleReportNumber, "dimensions %d and token_cap %d must be positive", r.Dimensions, r.TokenCap)
	}
	if r.Pooling != "cls" || r.Normalization != "l2-float32" || r.Input != "raw" || !r.SpecialTokens || r.Truncation {
		return broken(ruleReportFixed, "a fixed field differs from the report contract")
	}
	document := r.Runtime == "document" && r.Backend == "torch-mps" && r.Precision == "fp16"
	query := r.Runtime == "query" && r.Backend == "onnxruntime-cpu" && r.Precision == "int8"
	if !document && !query {
		return broken(ruleReportRuntime, "runtime, backend and precision name no side")
	}
	return nil
}

func sideReport(reports map[string]Recipe, side, hash string) (Recipe, error) {
	if err := checkDigest(side+"_hash", hash); err != nil {
		return Recipe{}, err
	}
	report, ok := reports[hash]
	if !ok {
		return Recipe{}, broken(ruleNoReport, "%s digest %s", side, hash)
	}
	if report.Runtime != side {
		return Recipe{}, broken(ruleReportSide, "digest %s is a %s report, want %s", hash, report.Runtime, side)
	}
	return report, nil
}
