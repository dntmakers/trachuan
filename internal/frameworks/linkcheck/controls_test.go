package linkcheck

import (
	"reflect"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/knowledge"
)

func strPtr(s string) *string { return &s }

func controlKeyPtr(code, version, citation string) *knowledge.ControlKey {
	return &knowledge.ControlKey{Code: code, Version: version, Citation: citation}
}

func TestNewControls_MatchesKnowledgeControlSHA256Fixtures(t *testing.T) {
	versions := []VersionKey{
		{Code: "nist", Version: "1"},
		{Code: "nist", Version: "2"},
	}
	controls, err := NewControls([]ArtifactControl{
		{Code: "nist", Version: "1", Citation: "A", Kind: "control", Ordinal: 0, Status: "active"},
		{Code: "nist", Version: "2", Citation: "A", Kind: "group", Ordinal: 0, Status: "active"},
		{
			Code:       "nist",
			Version:    "2",
			Citation:   "A.1",
			Kind:       "control",
			Parent:     strPtr("A"),
			Ordinal:    1,
			Status:     "active",
			Title:      "Điều <&>\n",
			Supersedes: controlKeyPtr("nist", "1", "A.1"),
		},
	}, versions)
	if err != nil {
		t.Fatalf("NewControls: %v", err)
	}
	tests := []struct {
		key     knowledge.ControlKey
		wantSHA string
		wantOrd int
		wantPth []string
	}{
		{
			key:     knowledge.ControlKey{Code: "nist", Version: "1", Citation: "A"},
			wantSHA: "sha256:d73fa4427cbd6bd75bd7de1b7cbb3b9f4726174d805a320d1396d7f88abc9674",
			wantOrd: 1,
			wantPth: []string{},
		},
		{
			key:     knowledge.ControlKey{Code: "nist", Version: "2", Citation: "A.1"},
			wantSHA: "sha256:0dcaf092b61dc7b6709eb0b14cbc83ac456aa814843fb89c64fa4bc6a7d47e43",
			wantOrd: 2,
			wantPth: []string{"A"},
		},
	}
	for _, tc := range tests {
		rec, sha, ok := controls.Lookup(tc.key)
		if !ok {
			t.Fatalf("missing %+v", tc.key)
		}
		if sha != tc.wantSHA {
			t.Fatalf("%+v sha = %s, want %s", tc.key, sha, tc.wantSHA)
		}
		if rec.Ordinal != tc.wantOrd {
			t.Fatalf("%+v ordinal = %d, want %d", tc.key, rec.Ordinal, tc.wantOrd)
		}
		if !reflect.DeepEqual(rec.Path, tc.wantPth) {
			t.Fatalf("%+v path = %v, want %v", tc.key, rec.Path, tc.wantPth)
		}
	}
}

func TestNewControls_NineHashedFieldsAndNoExtraFields(t *testing.T) {
	wantFields := []string{"Code", "Version", "Citation", "Kind", "Parent", "Ordinal", "Status", "Title", "Supersedes", "Amends"}
	typ := reflect.TypeOf(ArtifactControl{})
	gotFields := make([]string, 0, typ.NumField())
	for i := range typ.NumField() {
		gotFields = append(gotFields, typ.Field(i).Name)
	}
	if !reflect.DeepEqual(gotFields, wantFields) {
		t.Fatalf("ArtifactControl fields = %v, want %v", gotFields, wantFields)
	}

	build := func(edit func(*[]VersionKey, *[]ArtifactControl, *knowledge.ControlKey)) (knowledge.ControlRecord, string) {
		versions := []VersionKey{{Code: "fw-a", Version: "2"}}
		list := []ArtifactControl{
			{Code: "fw-a", Version: "2", Citation: "R", Kind: "domain", Ordinal: 0, Status: "active"},
			{Code: "fw-a", Version: "2", Citation: "M", Kind: "group", Parent: strPtr("R"), Ordinal: 1, Status: "active"},
			{
				Code:       "fw-a",
				Version:    "2",
				Citation:   "L",
				Kind:       "control",
				Parent:     strPtr("M"),
				Ordinal:    2,
				Status:     "active",
				Title:      "Synthetic title",
				Supersedes: controlKeyPtr("fw-a", "1", "L"),
				Amends:     controlKeyPtr("fw-a", "1", "L-base"),
			},
		}
		target := knowledge.ControlKey{Code: "fw-a", Version: "2", Citation: "L"}
		if edit != nil {
			edit(&versions, &list, &target)
		}
		c, err := NewControls(list, versions)
		if err != nil {
			t.Fatalf("NewControls: %v", err)
		}
		rec, sha, ok := c.Lookup(target)
		if !ok {
			t.Fatalf("target %+v missing", target)
		}
		return rec, sha
	}

	baseRec, baseSHA := build(nil)
	if !reflect.DeepEqual(baseRec.Path, []string{"R", "M"}) {
		t.Fatalf("base path = %v, want [R M]", baseRec.Path)
	}

	cases := []struct {
		name string
		edit func(*[]VersionKey, *[]ArtifactControl, *knowledge.ControlKey)
	}{
		{
			name: "id code",
			edit: func(v *[]VersionKey, list *[]ArtifactControl, target *knowledge.ControlKey) {
				(*v)[0].Code = "fw-b"
				for i := range *list {
					(*list)[i].Code = "fw-b"
				}
				target.Code = "fw-b"
			},
		},
		{
			name: "id version",
			edit: func(v *[]VersionKey, list *[]ArtifactControl, target *knowledge.ControlKey) {
				(*v)[0].Version = "3"
				for i := range *list {
					(*list)[i].Version = "3"
				}
				target.Version = "3"
			},
		},
		{
			name: "id citation",
			edit: func(_ *[]VersionKey, list *[]ArtifactControl, target *knowledge.ControlKey) {
				(*list)[2].Citation = "L2"
				target.Citation = "L2"
			},
		},
		{
			name: "control_kind",
			edit: func(_ *[]VersionKey, list *[]ArtifactControl, _ *knowledge.ControlKey) {
				(*list)[2].Kind = "clause"
			},
		},
		{
			name: "parent",
			edit: func(_ *[]VersionKey, list *[]ArtifactControl, _ *knowledge.ControlKey) {
				(*list)[2].Parent = strPtr("R")
			},
		},
		{
			name: "path via ancestor citation",
			edit: func(_ *[]VersionKey, list *[]ArtifactControl, _ *knowledge.ControlKey) {
				(*list)[0].Citation = "R2"
				(*list)[1].Parent = strPtr("R2")
			},
		},
		{
			name: "ordinal",
			edit: func(_ *[]VersionKey, list *[]ArtifactControl, _ *knowledge.ControlKey) {
				(*list)[2].Ordinal = 9
			},
		},
		{
			name: "title",
			edit: func(_ *[]VersionKey, list *[]ArtifactControl, _ *knowledge.ControlKey) {
				(*list)[2].Title = "Changed synthetic title"
			},
		},
		{
			name: "status",
			edit: func(_ *[]VersionKey, list *[]ArtifactControl, _ *knowledge.ControlKey) {
				(*list)[2].Status = "withdrawn"
			},
		},
		{
			name: "supersedes",
			edit: func(_ *[]VersionKey, list *[]ArtifactControl, _ *knowledge.ControlKey) {
				(*list)[2].Supersedes = nil
			},
		},
		{
			name: "amends",
			edit: func(_ *[]VersionKey, list *[]ArtifactControl, _ *knowledge.ControlKey) {
				(*list)[2].Amends = nil
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, sha := build(tc.edit)
			if sha == baseSHA {
				t.Fatalf("changing %s did not change control_sha256", tc.name)
			}
		})
	}
}

func TestNewControls_ImmutabilityAndEmptyVersionPresence(t *testing.T) {
	parent := "R"
	sup := controlKeyPtr("fw-a", "1", "C")
	am := controlKeyPtr("fw-a", "1", "B")
	versions := []VersionKey{
		{Code: "fw-a", Version: "2"},
		{Code: "fw-empty", Version: "1"},
	}
	list := []ArtifactControl{
		{Code: "fw-a", Version: "2", Citation: "R", Kind: "group", Ordinal: 0, Status: "active"},
		{Code: "fw-a", Version: "2", Citation: "C", Kind: "control", Parent: &parent, Ordinal: 1, Status: "active", Title: "Initial", Supersedes: sup, Amends: am},
	}
	controls, err := NewControls(list, versions)
	if err != nil {
		t.Fatalf("NewControls: %v", err)
	}
	key := knowledge.ControlKey{Code: "fw-a", Version: "2", Citation: "C"}
	_, beforeSHA, ok := controls.Lookup(key)
	if !ok {
		t.Fatal("missing control")
	}
	parent = "MUTATED"
	sup.Citation = "MUTATED"
	am.Citation = "MUTATED"
	rec, afterSHA, _ := controls.Lookup(key)
	rec.Path[0] = "MUTATED"
	rec.Parent.Citation = "MUTATED"
	rec.Supersedes.Citation = "MUTATED"
	rec.Amends.Citation = "MUTATED"

	rec2, afterSHA2, _ := controls.Lookup(key)
	if beforeSHA != afterSHA || afterSHA != afterSHA2 {
		t.Fatalf("sha mutated: %s vs %s vs %s", beforeSHA, afterSHA, afterSHA2)
	}
	if rec2.Path[0] != "R" || rec2.Parent.Citation != "R" || rec2.Supersedes.Citation != "C" || rec2.Amends.Citation != "B" {
		t.Fatalf("stored record mutated: %+v", rec2)
	}
	if !controls.HasVersion(VersionKey{Code: "fw-empty", Version: "1"}) {
		t.Fatal("empty present version reported absent")
	}
	if controls.HasVersion(VersionKey{Code: "fw-missing", Version: "1"}) {
		t.Fatal("absent version reported present")
	}
}

func TestNewControls_Refusals(t *testing.T) {
	secretTitle := "SENSITIVE_TITLE_SHOULD_NOT_APPEAR"
	badKeySecret := "SENSITIVE_BAD_KEY_ECHO"
	invalidUTF8 := string([]byte{0xff, 0xfe}) + secretTitle
	nulValue := "prefix\x00" + secretTitle
	tests := []struct {
		name     string
		versions []VersionKey
		controls []ArtifactControl
		forbid   []string
	}{
		{
			name:     "duplicate version",
			versions: []VersionKey{{Code: "fw", Version: "1"}, {Code: "fw", Version: "1"}},
		},
		{
			name:     "invalid version key does not echo value",
			versions: []VersionKey{{Code: badKeySecret, Version: "1"}},
			forbid:   []string{badKeySecret},
		},
		{
			name:     "duplicate control key",
			versions: []VersionKey{{Code: "fw", Version: "1"}},
			controls: []ArtifactControl{
				{Code: "fw", Version: "1", Citation: "A", Kind: "control", Ordinal: 0, Status: "active", Title: secretTitle},
				{Code: "fw", Version: "1", Citation: "A", Kind: "control", Ordinal: 1, Status: "active", Title: secretTitle},
			},
		},
		{
			name:     "control version not in versions",
			versions: []VersionKey{{Code: "fw", Version: "1"}},
			controls: []ArtifactControl{
				{Code: "fw", Version: "2", Citation: "A", Kind: "control", Ordinal: 0, Status: "active", Title: secretTitle},
			},
		},
		{
			name:     "missing parent",
			versions: []VersionKey{{Code: "fw", Version: "1"}},
			controls: []ArtifactControl{
				{Code: "fw", Version: "1", Citation: "A.1", Kind: "control", Parent: strPtr("A"), Ordinal: 0, Status: "active", Title: secretTitle},
			},
		},
		{
			name:     "parent in different version",
			versions: []VersionKey{{Code: "fw", Version: "1"}, {Code: "fw", Version: "2"}},
			controls: []ArtifactControl{
				{Code: "fw", Version: "1", Citation: "A", Kind: "group", Ordinal: 0, Status: "active"},
				{Code: "fw", Version: "2", Citation: "A.1", Kind: "control", Parent: strPtr("A"), Ordinal: 0, Status: "active", Title: secretTitle},
			},
		},
		{
			name:     "self parent cycle",
			versions: []VersionKey{{Code: "fw", Version: "1"}},
			controls: []ArtifactControl{
				{Code: "fw", Version: "1", Citation: "A", Kind: "control", Parent: strPtr("A"), Ordinal: 0, Status: "active", Title: secretTitle},
			},
		},
		{
			name:     "two node parent cycle",
			versions: []VersionKey{{Code: "fw", Version: "1"}},
			controls: []ArtifactControl{
				{Code: "fw", Version: "1", Citation: "A", Kind: "group", Parent: strPtr("B"), Ordinal: 0, Status: "active", Title: secretTitle},
				{Code: "fw", Version: "1", Citation: "B", Kind: "group", Parent: strPtr("A"), Ordinal: 1, Status: "active", Title: secretTitle},
			},
		},
		{
			name:     "negative ordinal",
			versions: []VersionKey{{Code: "fw", Version: "1"}},
			controls: []ArtifactControl{
				{Code: "fw", Version: "1", Citation: "A", Kind: "control", Ordinal: -1, Status: "active", Title: secretTitle},
			},
		},
		{
			name:     "invalid control citation does not echo value",
			versions: []VersionKey{{Code: "fw", Version: "1"}},
			controls: []ArtifactControl{
				{Code: "fw", Version: "1", Citation: badKeySecret + "\nB", Kind: "control", Ordinal: 0, Status: "active", Title: secretTitle},
			},
			forbid: []string{badKeySecret},
		},
		{
			name:     "invalid UTF-8 in kind",
			versions: []VersionKey{{Code: "fw", Version: "1"}},
			controls: []ArtifactControl{
				{Code: "fw", Version: "1", Citation: "A", Kind: invalidUTF8, Ordinal: 0, Status: "active", Title: secretTitle},
			},
			forbid: []string{invalidUTF8},
		},
		{
			name:     "NUL in kind",
			versions: []VersionKey{{Code: "fw", Version: "1"}},
			controls: []ArtifactControl{
				{Code: "fw", Version: "1", Citation: "A", Kind: nulValue, Ordinal: 0, Status: "active", Title: secretTitle},
			},
			forbid: []string{nulValue},
		},
		{
			name:     "invalid UTF-8 in status",
			versions: []VersionKey{{Code: "fw", Version: "1"}},
			controls: []ArtifactControl{
				{Code: "fw", Version: "1", Citation: "A", Kind: "control", Ordinal: 0, Status: invalidUTF8, Title: secretTitle},
			},
			forbid: []string{invalidUTF8},
		},
		{
			name:     "NUL in status",
			versions: []VersionKey{{Code: "fw", Version: "1"}},
			controls: []ArtifactControl{
				{Code: "fw", Version: "1", Citation: "A", Kind: "control", Ordinal: 0, Status: nulValue, Title: secretTitle},
			},
			forbid: []string{nulValue},
		},
		{
			name:     "invalid UTF-8 in title",
			versions: []VersionKey{{Code: "fw", Version: "1"}},
			controls: []ArtifactControl{
				{Code: "fw", Version: "1", Citation: "A", Kind: "control", Ordinal: 0, Status: "active", Title: invalidUTF8},
			},
			forbid: []string{invalidUTF8},
		},
		{
			name:     "NUL in title",
			versions: []VersionKey{{Code: "fw", Version: "1"}},
			controls: []ArtifactControl{
				{Code: "fw", Version: "1", Citation: "A", Kind: "control", Ordinal: 0, Status: "active", Title: nulValue},
			},
			forbid: []string{nulValue},
		},
		{
			name:     "invalid supersedes key",
			versions: []VersionKey{{Code: "fw", Version: "1"}},
			controls: []ArtifactControl{
				{Code: "fw", Version: "1", Citation: "A", Kind: "control", Ordinal: 0, Status: "active", Title: secretTitle, Supersedes: controlKeyPtr(badKeySecret, "1", "A")},
			},
			forbid: []string{badKeySecret},
		},
		{
			name:     "invalid UTF-8 and NUL in supersedes citation",
			versions: []VersionKey{{Code: "fw", Version: "1"}},
			controls: []ArtifactControl{
				{Code: "fw", Version: "1", Citation: "A", Kind: "control", Ordinal: 0, Status: "active", Title: secretTitle, Supersedes: controlKeyPtr("fw", "1", nulValue)},
			},
			forbid: []string{nulValue},
		},
		{
			name:     "invalid amends key",
			versions: []VersionKey{{Code: "fw", Version: "1"}},
			controls: []ArtifactControl{
				{Code: "fw", Version: "1", Citation: "A", Kind: "control", Ordinal: 0, Status: "active", Title: secretTitle, Amends: controlKeyPtr("fw", badKeySecret, "A")},
			},
			forbid: []string{badKeySecret},
		},
		{
			name:     "invalid UTF-8 in amends citation",
			versions: []VersionKey{{Code: "fw", Version: "1"}},
			controls: []ArtifactControl{
				{Code: "fw", Version: "1", Citation: "A", Kind: "control", Ordinal: 0, Status: "active", Title: secretTitle, Amends: controlKeyPtr("fw", "1", invalidUTF8)},
			},
			forbid: []string{invalidUTF8},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewControls(tc.controls, tc.versions)
			if err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
			for _, forbidden := range append([]string{secretTitle}, tc.forbid...) {
				if strings.Contains(err.Error(), forbidden) {
					t.Fatalf("error leaked %q: %v", forbidden, err)
				}
			}
		})
	}
}
