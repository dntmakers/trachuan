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

const proofStub = "apps/corpus/internal/cli/frameworks_proof_disabled.go"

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
	stubPresent := false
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
		if name == proofStub {
			stubPresent = true
		}
		directives := 0
		stubSeen := false
		var scan scanner.Scanner
		file := token.NewFileSet().AddFile(path, -1, len(data))
		scan.Init(file, data, nil, scanner.ScanComments)
		for {
			pos, kind, line := scan.Scan()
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
				if name == proofStub && isGoBuild && line == "//go:build !frameworksproof" && file.PositionFor(pos, false).Column == 1 {
					stubSeen = true
					continue
				}
				found[name] = true
				if !isGoBuild || expr.String() != "frameworksproof" {
					invalid[name] = true
				}
			}
		}
		if name == proofStub && (!stubSeen || directives != 1) {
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
	if !stubPresent {
		t.Error("proof stub missing")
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
		{"stub absent", "", "//go:build frameworksproof", "proof stub missing"},
		{"stub duplicate", "//go:build !frameworksproof\n//go:build linux\n\npackage sample\n", "//go:build frameworksproof", "unlisted proof file"},
		{"stub missing", "package sample\n", "//go:build frameworksproof", "unlisted proof file"},
		{"stub indented", "  //go:build !frameworksproof\n\npackage sample\n", "//go:build frameworksproof", "unlisted proof file"},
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
			if tc.name != "stub absent" && tc.name != "stub duplicate" && tc.name != "stub missing" && tc.name != "stub indented" {
				path := filepath.Join(root, "apps/corpus/internal/cli/frameworks_proof_disabled.go")
				if err := os.WriteFile(path, []byte("//go:build !frameworksproof\n\npackage sample\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.extra != "" {
				name := "unlisted.go"
				switch tc.name {
				case "tab platform":
					name = "unlisted_linux_arm64.go"
				case "stub duplicate", "stub missing", "stub indented":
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

func TestProof_StubSelectionRejectsInvalidGraph(t *testing.T) {
	for _, tc := range []struct{ name, test, graph, want string }{
		{"untagged missing", "TestCorpus_ExcludesFrameworksProof", `{"ImportPath":"example.invalid/other","Dir":"/invented","GoFiles":["other.go"]}`, "proof stub not selected"},
		{"tagged present", "TestCorpus_IncludesFrameworksProof", `{"ImportPath":"danny.vn/trachuan/internal/frameworks/proof"}` + "\n" + `{"ImportPath":"danny.vn/trachuan/apps/corpus/internal/cli","GoFiles":["frameworks_proof_enabled.go","frameworks_proof_disabled.go"]}`, "proof stub selected"},
		{"tagged adapter missing", "TestCorpus_IncludesFrameworksProof", `{"ImportPath":"danny.vn/trachuan/internal/frameworks/proof"}` + "\n" + `{"ImportPath":"danny.vn/trachuan/apps/corpus/internal/cli","GoFiles":["frameworks_proof_enabled.go"]}` + "\n" + `{"ImportPath":"danny.vn/trachuan/internal/frameworks/serve","Dir":"/invented","GoFiles":["search.go"]}`, "tagged proof adapter missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			fake := filepath.Join(dir, "go")
			if err := os.WriteFile(fake, []byte("#!/bin/sh\nprintf '%s' \"$PROOF_TEST_GRAPH\"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^"+tc.test+"$")
			cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"), "PROOF_TEST_GRAPH="+tc.graph)
			output, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(output), tc.want) {
				t.Fatalf("invalid graph accepted: %v: %s", err, output)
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
	stubSelected := false
	for _, p := range proofPackages(t, "") {
		if p.ImportPath == "danny.vn/trachuan/internal/frameworks/proof" || strings.HasPrefix(p.ImportPath, "danny.vn/trachuan/internal/frameworks/proof/") {
			t.Fatal("proof package selected")
		}
		for _, name := range append(p.GoFiles, p.CgoFiles...) {
			if p.ImportPath == "danny.vn/trachuan/apps/corpus/internal/cli" && name == filepath.Base(proofStub) {
				stubSelected = true
			}
			if files[filepath.Join(p.Dir, name)] {
				t.Fatalf("proof implementation selected: %s", name)
			}
		}
	}
	if !stubSelected {
		t.Fatal("proof stub not selected")
	}
}

func TestCorpus_IncludesFrameworksProof(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	adapter := make(map[string]bool)
	for _, name := range proof.ImplementationFiles() {
		if strings.HasPrefix(name, "internal/frameworks/serve/") {
			adapter[filepath.Join(root, filepath.FromSlash(name))] = false
		}
	}
	foundPackage, foundHandler := false, false
	for _, p := range proofPackages(t, "frameworksproof") {
		if p.ImportPath == "danny.vn/trachuan/internal/frameworks/proof" {
			foundPackage = true
		}
		if p.ImportPath == "danny.vn/trachuan/internal/frameworks/serve" {
			for _, name := range append(p.GoFiles, p.CgoFiles...) {
				if _, listed := adapter[filepath.Join(p.Dir, name)]; listed {
					adapter[filepath.Join(p.Dir, name)] = true
				}
			}
		}
		if p.ImportPath == "danny.vn/trachuan/apps/corpus/internal/cli" {
			for _, name := range append(p.GoFiles, p.CgoFiles...) {
				if name == filepath.Base(proofStub) {
					t.Fatal("proof stub selected")
				}
				if name == "frameworks_proof_enabled.go" {
					foundHandler = true
				}
			}
		}
	}
	if !foundPackage || !foundHandler {
		t.Fatal("tagged proof handler missing")
	}
	if len(adapter) == 0 {
		t.Fatal("tagged proof adapter missing: none listed")
	}
	for name, selected := range adapter {
		if !selected {
			t.Fatalf("tagged proof adapter missing: %s", name)
		}
	}
}
