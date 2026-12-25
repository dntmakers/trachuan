package embedding

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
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
	Hex     map[string]string `json:"hex"`
	Entries []struct {
		File   string `json:"file"`
		Type   string `json:"type"`
		Target string `json:"target"`
	} `json:"entries"`
	Valid       bool   `json:"valid"`
	Reason      string `json:"reason"`
	ServicePair string `json:"service_pair"`
	WriterPair  string `json:"writer_pair"`
}

type registryQuestionCase struct {
	Name           string `json:"name"`
	Registry       string `json:"registry"`
	First          hashes `json:"first"`
	Second         hashes `json:"second"`
	FirstReadable  bool   `json:"first_readable"`
	SecondReadable bool   `json:"second_readable"`
	FirstServed    bool   `json:"first_served"`
	SecondServed   bool   `json:"second_served"`
	InOneClass     bool   `json:"in_one_approved_class"`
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
	for name, encoded := range tc.Hex {
		data, err := hex.DecodeString(encoded)
		if err != nil {
			t.Fatal(err)
		}
		directory[name] = &fstest.MapFile{Data: data}
	}
	for _, entry := range tc.Entries {
		switch entry.Type {
		case "symlink":
			directory[entry.File] = &fstest.MapFile{Data: []byte(entry.Target), Mode: fs.ModeSymlink}
		case "directory":
			directory[entry.File] = &fstest.MapFile{Mode: fs.ModeDir}
		default:
			t.Fatalf("unknown entry type %q", entry.Type)
		}
	}
	return directory
}

func requireRegistryRule(t *testing.T, registry *Registry, err error, want string) {
	t.Helper()
	var broken *registryError
	if registry != nil || !errors.As(err, &broken) || want == "" || string(broken.rule) != want {
		t.Fatalf("LoadRegistry = %v, %v, want rule %q", registry, err, want)
	}
	if message := err.Error(); len(message) > 512 || strings.ContainsFunc(message, func(r rune) bool { return r < ' ' || r > '~' }) {
		t.Errorf("error of %d bytes is not short printable text: %.200q", len(message), message)
	}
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
			requireRegistryRule(t, registry, err, tc.Reason)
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
			first, second := PairHashes(tc.First), PairHashes(tc.Second)
			for _, side := range []struct {
				name             string
				hashes           PairHashes
				readable, served bool
			}{{"first", first, tc.FirstReadable, tc.FirstServed}, {"second", second, tc.SecondReadable, tc.SecondServed}} {
				pair, ok := registry.Lookup(side.hashes)
				if ok != side.readable {
					t.Errorf("%s readable = %v, want %v", side.name, ok, side.readable)
				}
				if ok && pair.Hashes() != side.hashes {
					t.Errorf("%s pair = %+v, want %+v", side.name, pair.Hashes(), side.hashes)
				}
				if got := registry.ServiceAccepts(side.hashes); got != side.served {
					t.Errorf("service accepts the %s pair = %v, want %v", side.name, got, side.served)
				}
			}
			if got := registry.InOneApprovedClass(first, second); got != tc.InOneClass {
				t.Errorf("in one approved class = %v, want %v", got, tc.InOneClass)
			}
			if got := registry.InOneApprovedClass(second, first); got != tc.InOneClass {
				t.Errorf("reversed in one approved class = %v, want %v", got, tc.InOneClass)
			}
		})
	}
}

func TestLoadRegistry_BoundsEchoedValues(t *testing.T) {
	cases := readRegistryCases(t)
	long := strings.Repeat("a", 200_000)
	for _, tc := range []struct{ name, registry, old, updated, file, rule string }{
		{"invalid pair ID", "unadmitted", `"id":"reference"`, `"id":"` + long + `\n"`, "", "pair_id"},
		{"pair ID with a missing report", "unadmitted", `"id":"reference","document_hash":"`, `"id":"` + long + `","document_hash":"g`, "", "digest"},
		{"unknown service pair", "unadmitted", `"service_pair":"reference"`, `"service_pair":"` + long + `\n"`, "", "unknown_pair"},
		{"proof side", "admitted", `"side":"document"`, `"side":"` + long + `\n"`, "", "proof_surplus"},
		{"proof platform", "document-only", `"platform":"darwin-arm64"`, `"platform":"` + long + `\n"`, "", "proof_surplus"},
		{"control bytes", "unadmitted", `"id":"reference"`, `"id":"` + strings.Repeat(`\u0001`, 200_000/8) + `"`, "", "pair_id"},
		{"astral characters", "unadmitted", `"id":"reference"`, `"id":"` + strings.Repeat("\U0001F600", 1000) + `"`, "", "pair_id"},
		{"file name", "unadmitted", "", "", "\n" + long, "file_name"},
		{"report name", "unadmitted", "", "", long + ".json", "json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			directory := cases.directory(t, tc.registry)
			if tc.file != "" {
				directory[tc.file] = &fstest.MapFile{}
			} else {
				text := string(directory[registryFile].Data)
				if strings.Count(text, tc.old) != 1 {
					t.Fatal("edit does not match once")
				}
				directory[registryFile] = &fstest.MapFile{Data: []byte(strings.Replace(text, tc.old, tc.updated, 1))}
			}
			registry, err := LoadRegistry(directory)
			requireRegistryRule(t, registry, err, tc.rule)
		})
	}
}

type unreadableFS struct {
	fs.FS
	name string
}

func (f unreadableFS) Open(name string) (fs.File, error) {
	if name == f.name {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrPermission}
	}
	return f.FS.Open(name)
}

func TestLoadRegistry_ReportsUnreadableFiles(t *testing.T) {
	cases := readRegistryCases(t)
	name := strings.Repeat("a", 200_000) + ".json"
	for _, unreadable := range []string{".", registryFile, name} {
		directory := cases.directory(t, "unadmitted")
		directory[name] = &fstest.MapFile{}
		registry, err := LoadRegistry(unreadableFS{directory, unreadable})
		if registry != nil || !errors.Is(err, fs.ErrPermission) || len(err.Error()) > 512 {
			t.Errorf("LoadRegistry with unreadable %.40q = %v, %.200v", unreadable, registry, err)
		}
	}
}

func TestQuoted_BoundsEscapedLength(t *testing.T) {
	for _, value := range []string{"", "a", strings.Repeat("a", 80), strings.Repeat("a", 81), strings.Repeat("\x01", 40), strings.Repeat("\xff", 1000), strings.Repeat("\U0001F600", 80), strings.Repeat(`"`, 80)} {
		if got := quoted(value); len(got) > maxEchoedBytes+5 {
			t.Errorf("quoted value of %d bytes has %d bytes: %s", len(value), len(got), got)
		}
	}
	if got := quoted(strings.Repeat("a", 80)); got != `"`+strings.Repeat("a", 80)+`"` {
		t.Errorf("value at the limit = %s", got)
	}
}
