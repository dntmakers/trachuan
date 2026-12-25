package embedding

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

type registryCases struct {
	Version    int                          `json:"version"`
	Files      map[string]string            `json:"files"`
	Registries map[string]map[string]string `json:"registries"`
	Documents  []registryDocumentCase       `json:"documents"`
	Questions  []registryQuestionCase       `json:"questions"`
}

type registryDocumentCase struct {
	Name     string `json:"name"`
	Registry string `json:"registry"`
	Edits    []struct {
		File string `json:"file"`
		Old  string `json:"old"`
		New  string `json:"new"`
	} `json:"edits"`
	Add    map[string]string `json:"add"`
	Remove []string          `json:"remove"`
	Pad    *struct {
		File string `json:"file"`
		Size int    `json:"size"`
	} `json:"pad"`
	Valid       bool   `json:"valid"`
	Reason      string `json:"reason"`
	ServicePair string `json:"service_pair"`
	WriterPair  string `json:"writer_pair"`
}

type registryQuestionCase struct {
	Name           string `json:"name"`
	Registry       string `json:"registry"`
	Stored         hashes `json:"stored"`
	Live           hashes `json:"live"`
	StoredReadable bool   `json:"stored_readable"`
	LiveReadable   bool   `json:"live_readable"`
	Compatible     bool   `json:"compatible"`
}

type hashes struct {
	Document string `json:"document_hash"`
	Query    string `json:"query_hash"`
}

func readRegistryCases(t *testing.T) registryCases {
	t.Helper()
	raw, err := os.ReadFile("testdata/registry-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases registryCases
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&cases); err != nil {
		t.Fatal(err)
	}
	if cases.Version != 1 || len(cases.Documents) == 0 || len(cases.Questions) == 0 {
		t.Fatal("incomplete registry cases")
	}
	return cases
}

func (c registryCases) directory(t *testing.T, registry string) fstest.MapFS {
	t.Helper()
	names, ok := c.Registries[registry]
	if !ok {
		t.Fatalf("unknown registry %q", registry)
	}
	directory := fstest.MapFS{}
	c.add(t, directory, names)
	return directory
}

func (c registryCases) add(t *testing.T, directory fstest.MapFS, names map[string]string) {
	t.Helper()
	for name, file := range names {
		text, ok := c.Files[file]
		if !ok {
			t.Fatalf("unknown file %q", file)
		}
		directory[name] = &fstest.MapFile{Data: []byte(text)}
	}
}

func (c registryCases) document(t *testing.T, tc registryDocumentCase) fstest.MapFS {
	t.Helper()
	directory := c.directory(t, tc.Registry)
	for _, edit := range tc.Edits {
		text := string(directory[edit.File].Data)
		if strings.Count(text, edit.Old) != 1 {
			t.Fatalf("edit of %s does not match once: %q", edit.File, edit.Old)
		}
		directory[edit.File] = &fstest.MapFile{Data: []byte(strings.Replace(text, edit.Old, edit.New, 1))}
	}
	c.add(t, directory, tc.Add)
	for _, name := range tc.Remove {
		if _, ok := directory[name]; !ok {
			t.Fatalf("removed file %q is absent", name)
		}
		delete(directory, name)
	}
	if tc.Pad != nil {
		data := directory[tc.Pad.File].Data
		directory[tc.Pad.File] = &fstest.MapFile{Data: append(bytes.Clone(data), bytes.Repeat([]byte(" "), tc.Pad.Size-len(data))...)}
	}
	return directory
}

func TestLoadRegistry_SharedDocuments(t *testing.T) {
	cases := readRegistryCases(t)
	for _, tc := range cases.Documents {
		t.Run(tc.Name, func(t *testing.T) {
			registry, err := LoadRegistry(cases.document(t, tc))
			if tc.Valid {
				if err != nil {
					t.Fatal(err)
				}
				if registry.Service().ID != tc.ServicePair || registry.Writer().ID != tc.WriterPair {
					t.Errorf("selections = %q, %q, want %q, %q", registry.Service().ID, registry.Writer().ID, tc.ServicePair, tc.WriterPair)
				}
				return
			}
			if err == nil || registry != nil {
				t.Fatalf("accepted: %v", registry)
			}
			if tc.Reason == "" || !strings.Contains(err.Error(), tc.Reason) {
				t.Errorf("error = %q, want reason %q", err, tc.Reason)
			}
		})
	}
}

func TestRegistry_SharedQuestions(t *testing.T) {
	cases := readRegistryCases(t)
	for _, tc := range cases.Questions {
		t.Run(tc.Name, func(t *testing.T) {
			registry, err := LoadRegistry(cases.directory(t, tc.Registry))
			if err != nil {
				t.Fatal(err)
			}
			stored, live := PairHashes(tc.Stored), PairHashes(tc.Live)
			for _, side := range []struct {
				name   string
				hashes PairHashes
				want   bool
			}{{"stored", stored, tc.StoredReadable}, {"live", live, tc.LiveReadable}} {
				pair, ok := registry.Lookup(side.hashes)
				if ok != side.want {
					t.Errorf("%s readable = %v, want %v", side.name, ok, side.want)
				}
				if ok && pair.Hashes() != side.hashes {
					t.Errorf("%s pair = %+v, want %+v", side.name, pair.Hashes(), side.hashes)
				}
			}
			if got := registry.Compatible(stored, live); got != tc.Compatible {
				t.Errorf("compatible = %v, want %v", got, tc.Compatible)
			}
			if got := registry.Compatible(live, stored); got != tc.Compatible {
				t.Errorf("reversed compatible = %v, want %v", got, tc.Compatible)
			}
		})
	}
}

func TestLoadRegistry_RejectsHostileFiles(t *testing.T) {
	cases := readRegistryCases(t)
	for _, tc := range []struct {
		name, file, reason string
		entry              *fstest.MapFile
	}{
		{"invalid UTF-8 registry", registryFile, "strict JSON", &fstest.MapFile{Data: []byte("{\"version\":1,\"service_pair\":\"\xff\"}")}},
		{"invalid UTF-8 report", "document-reference.json", "strict JSON", &fstest.MapFile{Data: []byte("{\"model\":\"\xff\"}")}},
		{"symbolic link", "document-reference.json", "unexpected file", &fstest.MapFile{Data: []byte("query-reference.json"), Mode: fs.ModeSymlink}},
		{"directory", "extra.json", "unexpected file", &fstest.MapFile{Mode: fs.ModeDir}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			directory := maps.Clone(cases.directory(t, "admitted"))
			directory[tc.file] = tc.entry
			registry, err := LoadRegistry(directory)
			if err == nil || registry != nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("LoadRegistry = %v, %v, want reason %q", registry, err, tc.reason)
			}
		})
	}
}
