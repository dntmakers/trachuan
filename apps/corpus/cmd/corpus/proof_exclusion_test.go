package main

import (
	"encoding/json"
	"errors"
	"go/build"
	"go/build/constraint"
	"go/scanner"
	"go/token"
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

func hasProofTag(expr constraint.Expr) bool {
	switch e := expr.(type) {
	case *constraint.TagExpr:
		return e.Tag == "frameworksproof"
	case *constraint.NotExpr:
		return hasProofTag(e.X)
	case *constraint.AndExpr:
		return hasProofTag(e.X) || hasProofTag(e.Y)
	case *constraint.OrExpr:
		return hasProofTag(e.X) || hasProofTag(e.Y)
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
	invalid := make(map[string]bool)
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
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		name := filepath.ToSlash(rel)
		directives := 0
		stubSeen := false
		var scan scanner.Scanner
		file := token.NewFileSet().AddFile(path, -1, len(data))
		scan.Init(file, data, nil, scanner.ScanComments)
		for {
			_, kind, line := scan.Scan()
			if kind == token.EOF || kind == token.PACKAGE {
				break
			}
			if kind != token.COMMENT {
				continue
			}
			isGoBuild := constraint.IsGoBuild(line)
			if !isGoBuild && !constraint.IsPlusBuild(line) {
				continue
			}
			directives++
			expr, parseErr := constraint.Parse(line)
			if parseErr != nil {
				return parseErr
			}
			if hasProofTag(expr) {
				if name == "apps/corpus/internal/cli/frameworks_proof_disabled.go" && isGoBuild && expr.String() == "!frameworksproof" {
					stubSeen = true
					continue
				}
				found[name] = true
				if !isGoBuild || expr.String() != "frameworksproof" {
					invalid[name] = true
				}
			}
		}
		if name == "apps/corpus/internal/cli/frameworks_proof_disabled.go" && (!stubSeen || directives != 1) {
			found[name] = true
		}
		if listed[name] && directives != 1 {
			invalid[name] = true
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
		} else if invalid[name] {
			t.Errorf("listed proof file has invalid constraint: %s", name)
		}
	}
}

func TestProof_InventoryRejectsUnlistedConstraints(t *testing.T) {
	for _, tc := range []struct {
		name, extra, listedConstraint, want string
	}{
		{"tab", "//go:build\tframeworksproof\n\npackage sample\n", "//go:build frameworksproof", "unlisted proof file"},
		{"tab platform", "//go:build\tframeworksproof\n\npackage sample\n", "//go:build frameworksproof", "unlisted proof file"},
		{"listed tab", "", "//go:build\tframeworksproof", ""},
		{"legacy", "// +build frameworksproof\n\npackage sample\n", "//go:build frameworksproof", "unlisted proof file"},
		{"or", "//go:build frameworksproof || linux\n\npackage sample\n", "//go:build frameworksproof", "unlisted proof file"},
		{"listed or", "", "//go:build frameworksproof || linux", "listed proof file has invalid constraint"},
		{"listed and", "", "//go:build frameworksproof && integration", "listed proof file has invalid constraint"},
		{"listed multiple", "", "//go:build frameworksproof\n//go:build linux", "listed proof file has invalid constraint"},
		{"listed after package", "", "package sample\n//go:build frameworksproof", "listed proof file missing constraint"},
		{"listed block comment", "", "/*\n//go:build frameworksproof\n*/", "listed proof file missing constraint"},
		{"negative", "//go:build !frameworksproof\n\npackage sample\n", "//go:build frameworksproof", "unlisted proof file"},
		{"stub duplicate", "//go:build !frameworksproof\n//go:build linux\n\npackage sample\n", "//go:build frameworksproof", "unlisted proof file"},
		{"stub missing", "package sample\n", "//go:build frameworksproof", "unlisted proof file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for _, name := range proof.ImplementationFiles() {
				path := filepath.Join(root, filepath.FromSlash(name))
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(tc.listedConstraint+"\n\npackage sample\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.extra != "" {
				name := "unlisted.go"
				switch tc.name {
				case "tab platform":
					name = "unlisted_linux_arm64.go"
				case "stub duplicate", "stub missing":
					name = "apps/corpus/internal/cli/frameworks_proof_disabled.go"
				}
				path := filepath.Join(root, name)
				if err := os.WriteFile(path, []byte(tc.extra), 0600); err != nil {
					t.Fatal(err)
				}
				if tc.name == "or" {
					platform := build.Default
					platform.GOOS, platform.GOARCH = "linux", "arm64"
					selected, matchErr := platform.MatchFile(root, name)
					if matchErr != nil || !selected {
						t.Fatalf("Linux did not select fixture: %v", matchErr)
					}
				}
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestProof_ImplementationInventoryExists$")
			cmd.Dir = filepath.Join(root, "apps", "corpus", "cmd", "corpus")
			if err := os.MkdirAll(cmd.Dir, 0700); err != nil {
				t.Fatal(err)
			}
			output, err := cmd.CombinedOutput()
			if tc.want == "" {
				if err != nil {
					t.Fatalf("valid source refused: %v: %s", err, output)
				}
			} else if err == nil || !strings.Contains(string(output), tc.want) {
				t.Fatalf("inventory accepted invalid source: %v: %s", err, output)
			}
		})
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
