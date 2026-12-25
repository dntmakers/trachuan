package build

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"

	"golang.org/x/sys/unix"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/relate"
)

type LocalOCRGate func(context.Context, *registry.Registry) (map[OCREditionKey]OCRGateDecision, error)

func titleSourcesWithConfig(ctx context.Context, cfg Config, extractor PDFExtractor, table parse.Table, gate LocalOCRGate) (*titleCatalog, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	if err := disableCoreDumps(); err != nil {
		return nil, "", err
	}
	source := cfg.SourceDir
	if source == "" {
		return nil, "", fmt.Errorf("source directory missing")
	}
	if !filepath.IsAbs(source) {
		return nil, "", fmt.Errorf("source directory must be absolute")
	}
	source, err := checkedDir(source)
	if err != nil {
		return nil, "", err
	}
	dir, err := checkedDir(filepath.Join(source, "trachuan"))
	if err != nil || !contained(dir, source) {
		return nil, "", unsafePathError{fmt.Errorf("invalid title directory")}
	}
	if cfg.RegistryPath == "" {
		return nil, "", fmt.Errorf("registry path is required")
	}
	if !filepath.IsAbs(cfg.RegistryPath) {
		return nil, "", fmt.Errorf("registry path must be absolute")
	}
	registryData, err := readFile(cfg.RegistryPath)
	if err != nil {
		return nil, "", err
	}
	reg, err := registry.ParseForCapture(bytes.NewReader(registryData), table)
	if err != nil {
		return nil, "", hide("validate registry", err)
	}
	catalog := newTitleCatalog()
	versions := releaseVersions(reg)
	var decisions map[OCREditionKey]OCRGateDecision
	for _, v := range versions {
		entry, ok := table.Requirements(v.Parser)
		if ok && entry.OCRPages && gate != nil {
			decisions, err = gate(ctx, reg)
			if err != nil {
				return nil, "", err
			}
			break
		}
	}
	var controls []Control
	if len(versions) == 0 {
		return nil, "", fmt.Errorf("no release versions")
	}
	for _, v := range versions {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		file, err := v.SelectedSourceWithTable(table)
		if err != nil {
			return nil, "", err
		}
		name, err := checkedSourceFile(source, file.Path)
		if err != nil {
			return nil, "", err
		}
		data, err := reg.ReadResolvedAt(source, file, name, table)
		if err != nil {
			return nil, "", hide("read source", err)
		}
		var pages []string
		if entry, ok := table.Requirements(v.Parser); ok && entry.OCRPages {
			decision := decisions[OCREditionKey{Code: v.Code, Version: v.Version}]
			if !decision.Admitted {
				return nil, "", fmt.Errorf("parse source: OCR blocked")
			}
			pages = decision.Pages
		}
		result, err := parseSourceWithOCR(ctx, v, data, extractor, table, pages)
		if err != nil {
			return nil, "", hide("parse source", err)
		}
		if err := validateLineage(result.Nodes); err != nil {
			return nil, "", err
		}
		catalog.add(v, result.Nodes)
		for _, node := range result.Nodes {
			c := Control{Code: v.Code, Version: v.Version, Citation: node.Citation, Kind: node.Kind}
			if node.Kind == "amendment" {
				citation := node.Citation
				c.Amends = &citation
			}
			controls = append(controls, c)
		}
	}
	if err := validateAmendments(versions, controls, table); err != nil {
		return nil, "", err
	}
	return catalog, dir, nil
}

func ImportTitlesWithOptions(ctx context.Context, input string, extractor PDFExtractor, table parse.Table) error {
	return ImportTitlesWithLocalGate(ctx, input, extractor, table, nil)
}

func ImportTitlesWithLocalGate(ctx context.Context, input string, extractor PDFExtractor, table parse.Table, gate LocalOCRGate) error {
	cfg, err := ConfigFromEnv()
	if err != nil {
		return err
	}
	return ImportTitlesWithConfig(ctx, cfg, input, extractor, table, gate)
}

func ImportTitlesWithConfig(ctx context.Context, cfg Config, input string, extractor PDFExtractor, table parse.Table, gate LocalOCRGate) error {
	table = table.Clone()
	if err := table.Validate(); err != nil {
		return err
	}
	catalog, dir, err := titleSourcesWithConfig(ctx, cfg, extractor, table, gate)
	if err != nil {
		return err
	}
	input, err = realPath(input)
	if err != nil {
		return err
	}
	inputDir, err := checkedDir(filepath.Dir(input))
	if err != nil {
		return err
	}
	fd, err := unix.Open(filepath.Join(inputDir, filepath.Base(input)), unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return hide("open title input", err)
	}
	f := os.NewFile(uintptr(fd), "title input")
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return hide("stat title input", err)
	}
	if !info.Mode().IsRegular() {
		return unsafePathError{fmt.Errorf("title input is not a regular file")}
	}
	r := csv.NewReader(f)
	header, err := r.Read()
	if err != nil || !reflect.DeepEqual(header, []string{"framework_code", "version_label", "citation_norm", "title"}) {
		return fmt.Errorf("invalid input header")
	}
	rows := map[relate.Key]string{}
	for {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		row, readErr := r.Read()
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return fmt.Errorf("invalid input CSV")
		}
		k := titleKey(row[0], row[1], row[2])
		if _, exists := rows[k]; exists {
			return fmt.Errorf("duplicate title key")
		}
		rows[k] = row[3]
	}
	rows, err = catalog.validate(rows, true)
	if err != nil {
		return err
	}
	keys := make([]relate.Key, 0, len(rows))
	for k := range rows {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		if a.Version != b.Version {
			return a.Version < b.Version
		}
		return titleKey(a.Code, a.Version, a.Citation).Citation < titleKey(b.Code, b.Version, b.Citation).Citation
	})
	temp, err := os.CreateTemp(dir, ".titles-*")
	if err != nil {
		return hide("create staged titles", err)
	}
	name := temp.Name()
	defer func() { _ = os.Remove(name) }()
	if chmodErr := temp.Chmod(0600); chmodErr != nil {
		_ = temp.Close()
		return hide("chmod staged titles", chmodErr)
	}
	w := csv.NewWriter(temp)
	err = w.Write([]string{"code", "version", "citation", "title"})
	for _, k := range keys {
		if err == nil {
			err = w.Write([]string{k.Code, k.Version, k.Citation, rows[k]})
		}
	}
	w.Flush()
	if err == nil {
		err = w.Error()
	}
	if err == nil {
		err = temp.Sync()
	}
	closeErr := temp.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return hide("write staged titles", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(name, filepath.Join(dir, "titles.csv")); err != nil {
		return hide("replace titles", err)
	}
	return nil
}

func CheckTitlesWithOptions(ctx context.Context, extractor PDFExtractor, table parse.Table) error {
	return CheckTitlesWithLocalGate(ctx, extractor, table, nil)
}

func CheckTitlesWithLocalGate(ctx context.Context, extractor PDFExtractor, table parse.Table, gate LocalOCRGate) error {
	cfg, err := ConfigFromEnv()
	if err != nil {
		return err
	}
	return CheckTitlesWithConfig(ctx, cfg, extractor, table, gate)
}

func CheckTitlesWithConfig(ctx context.Context, cfg Config, extractor PDFExtractor, table parse.Table, gate LocalOCRGate) error {
	table = table.Clone()
	if err := table.Validate(); err != nil {
		return err
	}
	catalog, dir, err := titleSourcesWithConfig(ctx, cfg, extractor, table, gate)
	if err != nil {
		return err
	}
	path, err := realPath(filepath.Join(dir, "titles.csv"))
	if err != nil {
		return err
	}
	titleDir, err := checkedDir(filepath.Dir(path))
	if err != nil || !contained(titleDir, dir) {
		return unsafePathError{fmt.Errorf("invalid title path")}
	}
	path = filepath.Join(titleDir, filepath.Base(path))
	if _, statErr := os.Stat(path); statErr != nil {
		return hide("open titles", statErr)
	}
	rows, err := readTitles(path)
	if err != nil {
		return err
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	_, err = catalog.validate(rows, true)
	return err
}
