package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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

func proofPackages(t *testing.T, env []string) []listedPackage {
	t.Helper()
	cmd := exec.Command("go", "list", "-deps", "-json", ".")
	cmd.Env = append(os.Environ(), env...)
	data, err := cmd.Output()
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

func imageBuildEnvironment(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "deploy", "images", "server.Containerfile"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "FROM docker.io/library/golang:") || !strings.Contains(text, "-trixie@") || strings.Contains(text, "frameworksproof") || strings.Contains(text, "GOOS=") || strings.Contains(text, "GOARCH=") || strings.Contains(strings.ToUpper(text), "GOFLAGS") {
		t.Fatal("unrecognized server image or proof tag")
	}
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && (strings.EqualFold(fields[0], "SHELL") || strings.EqualFold(fields[0], "ENV") && strings.ContainsAny(line, "$'\"\\")) {
			t.Fatal("unrecognized server build environment")
		}
	}
	serverBuild := regexp.MustCompile(`(?m)^RUN [^\n]*go build[^\n]*\./apps/server/cmd/server`).FindString(text)
	unquoted := strings.ReplaceAll(serverBuild, "-ldflags='-s -w'", "")
	if serverBuild == "" || strings.Contains(serverBuild, "-tags") || strings.Contains(serverBuild, "$") || strings.ContainsAny(unquoted, "'\"\\`") {
		t.Fatal("unrecognized server build flags")
	}
	arch := regexp.MustCompile(`RUN test "\$TARGETARCH" = ([a-z0-9]+)`).FindStringSubmatch(text)
	cgo := regexp.MustCompile(`CGO_ENABLED=([01]) go build[^\n]*\./apps/server/cmd/server`).FindStringSubmatch(text)
	if len(arch) != 2 || len(cgo) != 2 {
		t.Fatal("server image build settings missing")
	}
	return []string{"GOOS=linux", "GOARCH=" + arch[1], "CGO_ENABLED=" + cgo[1]}
}

func TestServer_ContainerfileProbe(t *testing.T) {
	if os.Getenv("PROOF_TEST_CONTAINERFILE_PROBE") == "1" {
		imageBuildEnvironment(t)
	}
}

func TestServer_RejectsIndirectBuildTags(t *testing.T) {
	original, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "deploy", "images", "server.Containerfile"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, text, want string }{
		{"ordinary", string(original), ""},
		{"unused argument", strings.Replace(string(original), "ARG TARGETARCH", "ARG TARGETARCH\nARG EXTRA", 1), ""},
		{"argument", strings.Replace(strings.Replace(string(original), "ARG TARGETARCH", "ARG TARGETARCH\nARG EXTRA", 1), "go build -trimpath", "go build -tags=$EXTRA -trimpath", 1), "unrecognized server build flags"},
		{"goflags", strings.Replace(string(original), "ARG TARGETARCH", "ARG TARGETARCH\nENV GOFLAGS=-tags=other", 1), "unrecognized server image or proof tag"},
		{"dynamic environment", strings.Replace(string(original), "ARG TARGETARCH", "ARG TARGETARCH\nARG NAME\nENV ${NAME}=-tags=other", 1), "unrecognized server build environment"},
		{"custom shell", strings.Replace(string(original), "ARG TARGETARCH", "ARG TARGETARCH\nSHELL [\"/bin/sh\", \"-c\"]", 1), "unrecognized server build environment"},
		{"ordinary tag", strings.Replace(string(original), "go build -trimpath", "go build -tags=other -trimpath", 1), "unrecognized server build flags"},
		{"separate tag", strings.Replace(string(original), "go build -trimpath", "go build -tags other -trimpath", 1), "unrecognized server build flags"},
		{"double dash tag", strings.Replace(string(original), "go build -trimpath", "go build --tags=other -trimpath", 1), "unrecognized server build flags"},
		{"proof tag", strings.Replace(string(original), "go build -trimpath", "go build -tags=frameworksproof -trimpath", 1), "unrecognized server image or proof tag"},
		{"quoted proof tag", strings.Replace(string(original), "go build -trimpath", "go build -tags=frame'worksproof' -trimpath", 1), "unrecognized server build flags"},
		{"dynamic flag", strings.Replace(string(original), "go build -trimpath", "go build $EXTRA -trimpath", 1), "unrecognized server build flags"},
		{"command substitution", strings.Replace(string(original), "go build -trimpath", "go build -tags=`printf other` -trimpath", 1), "unrecognized server build flags"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			cwd := filepath.Join(root, "apps", "server", "cmd", "server")
			imageDir := filepath.Join(root, "deploy", "images")
			if err := os.MkdirAll(cwd, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(imageDir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(imageDir, "server.Containerfile"), []byte(tc.text), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestServer_ContainerfileProbe$")
			cmd.Dir = cwd
			cmd.Env = append(os.Environ(), "PROOF_TEST_CONTAINERFILE_PROBE=1")
			output, runErr := cmd.CombinedOutput()
			if tc.want == "" {
				if runErr != nil {
					t.Fatalf("valid image refused: %v: %s", runErr, output)
				}
			} else if runErr == nil || !strings.Contains(string(output), tc.want) {
				t.Fatalf("invalid image: %v: %s", runErr, output)
			}
		})
	}
}

func TestServer_ExcludesFrameworksProof(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	files := make(map[string]bool)
	for _, name := range proof.ImplementationFiles() {
		files[filepath.Join(root, filepath.FromSlash(name))] = true
	}
	for _, tc := range []struct {
		name string
		env  []string
	}{{"host", nil}, {"image", imageBuildEnvironment(t)}} {
		t.Run(tc.name, func(t *testing.T) {
			for _, p := range proofPackages(t, tc.env) {
				if p.ImportPath == "danny.vn/trachuan/internal/frameworks/proof" || strings.HasPrefix(p.ImportPath, "danny.vn/trachuan/internal/frameworks/proof/") {
					t.Fatal("proof package selected")
				}
				for _, name := range append(p.GoFiles, p.CgoFiles...) {
					if files[filepath.Join(p.Dir, name)] {
						t.Fatalf("proof implementation selected: %s", name)
					}
				}
			}
		})
	}
}
