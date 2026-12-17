package main

import (
	"encoding/json"
	"errors"
	"go/build/constraint"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/proof"
)

type listedPackage struct {
	ImportPath string
	Dir        string
	GoFiles    []string
	CgoFiles   []string
}

func proofPackages(t *testing.T, tags string) []listedPackage {
	t.Helper()
	args := []string{"list", "-deps", "-json"}
	if tags != "" {
		args = append(args, "-tags", tags)
	}
	args = append(args, ".")
	data, err := exec.Command("go", args...).Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	var packages []listedPackage
	for {
		var p listedPackage
		if err := decoder.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		packages = append(packages, p)
	}
	return packages
}

func hasProofTag(expr constraint.Expr, positive bool) bool {
	switch e := expr.(type) {
	case *constraint.TagExpr:
		return positive && e.Tag == "frameworksproof"
	case *constraint.NotExpr:
		return hasProofTag(e.X, !positive)
	case *constraint.AndExpr:
		return hasProofTag(e.X, positive) || hasProofTag(e.Y, positive)
	case *constraint.OrExpr:
		return hasProofTag(e.X, positive) || hasProofTag(e.Y, positive)
	default:
		return false
	}
}

func TestProof_ImplementationInventoryExists(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	listed := make(map[string]bool)
	for _, name := range proof.ImplementationFiles() {
		if listed[name] {
			t.Fatalf("duplicate proof file: %s", name)
		}
		listed[name] = true
	}
	found := make(map[string]bool)
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if strings.HasPrefix(entry.Name(), ".") || entry.Name() == "node_modules" || entry.Name() == "work" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		for _, line := range strings.Split(string(data), "\n") {
			if !strings.HasPrefix(line, "//go:build ") {
				continue
			}
			expr, parseErr := constraint.Parse(line)
			if parseErr != nil {
				return parseErr
			}
			if hasProofTag(expr, true) {
				rel, relErr := filepath.Rel(root, path)
				if relErr != nil {
					return relErr
				}
				found[filepath.ToSlash(rel)] = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for name := range found {
		if !listed[name] {
			t.Errorf("unlisted proof file: %s", name)
		}
	}
	for name := range listed {
		if !found[name] {
			t.Errorf("listed proof file missing constraint: %s", name)
		}
	}
}

func TestCorpus_ExcludesFrameworksProof(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	files := make(map[string]bool)
	for _, name := range proof.ImplementationFiles() {
		files[filepath.Join(root, filepath.FromSlash(name))] = true
	}
	for _, p := range proofPackages(t, "") {
		if p.ImportPath == "danny.vn/trachuan/internal/frameworks/proof" || strings.HasPrefix(p.ImportPath, "danny.vn/trachuan/internal/frameworks/proof/") {
			t.Fatal("proof package selected")
		}
		for _, name := range append(p.GoFiles, p.CgoFiles...) {
			if files[filepath.Join(p.Dir, name)] {
				t.Fatalf("proof implementation selected: %s", name)
			}
		}
	}
}

func TestCorpus_IncludesFrameworksProof(t *testing.T) {
	foundPackage, foundHandler := false, false
	for _, p := range proofPackages(t, "frameworksproof") {
		if p.ImportPath == "danny.vn/trachuan/internal/frameworks/proof" {
			foundPackage = true
		}
		if p.ImportPath == "danny.vn/trachuan/apps/corpus/internal/cli" {
			for _, name := range p.GoFiles {
				if name == "frameworks_proof_enabled.go" {
					foundHandler = true
				}
			}
		}
	}
	if !foundPackage || !foundHandler {
		t.Fatal("tagged proof handler missing")
	}
}
