package parse

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

func cisDatabaseSequence() ([]cisChecklistRow, []cisBodyHeading) {
	rows := []cisChecklistRow{{ID: "9.8", Title: "Teal", Page: 199, Assessment: "Manual"}, {ID: "9.9", Title: "Pink Petal", Page: 199, Assessment: "Automated"}, {ID: "10", Page: 200, Title: "Lilac"}}
	heads := []cisBodyHeading{{ID: "9.8", Title: "Teal", Page: 186, Assessment: "Manual", Profile: true}, {ID: "9.9", Title: "Pink  Petal", Page: 190, Assessment: "Automated", Profile: true}, {ID: "10", Page: 191, Title: "Lilac"}}
	for i, v := range []string{"Profile Applicability:", "• Level 1", "References:", "1. Rose", "2. Orchid", "CIS Controls:", "Controls", "Control IG 1 IG 2 IG 3", "Version", "Coral", "v8 Fern", "Pearl", "Gold", "Ash", "v7 Oak", "Lily"} {
		n := []int{2, 4, 6, 7, 8, 10, 12, 13, 14, 16, 17, 18, 20, 21, 22, 24}[i]
		block := i + 1
		if i >= 4 {
			block--
		}
		l := cisComputeSample(190, n, block, pciBox{72, 100, 200, 113.38}, v)
		if n == 4 || n == 6 || n == 10 || n == 12 || n == 16 || n == 20 {
			l.layout.blanks = 1
		}
		switch n {
		case 2, 6, 10:
			l.kind = cisLabel
			l.label = v
		case 4:
			l.list = true
			l.style.marker = true
		case 7, 8:
			l.list = true
			l.style.proportional = true
			l.index = n - 7
			l.fragments[0].index = n - 7
			l.fragments[0].count = 2
		case 12, 13, 14:
			l.kind = cisMappingRow
			l.role = cisHeader
		default:
			l.kind = cisMappingRow
			l.role = cisRowCell
		}
		if n == 22 {
			l.layout.second = &cisLayout{raw: "     ●", physical: 23}
		}
		heads[1].lines = append(heads[1].lines, l)
	}
	return rows, heads
}

func TestCISBenchmark_AzureDatabaseOmission(t *testing.T) {
	p := cisAzureDatabase201()
	check := func(rows []cisChecklistRow, heads []cisBodyHeading, f cisText) (string, bool) {
		i, err := f.omissionIndex(rows, heads)
		if err != nil || i != 1 {
			return "", false
		}
		text, err := f.fields(heads[i], p.main, true)
		return text, err == nil
	}
	rows, heads := cisDatabaseSequence()
	want := "Assessment Status:\nAutomated\n\nProfile Applicability:\n• Level 1\n\nReferences:\n1. Rose\n2. Orchid\n\nCIS Controls:\nControls\nControl IG 1 IG 2 IG 3\nVersion\n\nCoral\nv8 Fern\nPearl\n\nGold\nAsh\nv7 Oak\n     ●\nLily"
	if text, ok := check(rows, heads, p.text); !ok || text != want {
		t.Errorf("wrong omitted field serialization %q", text)
	}
	for _, f := range []cisText{cisAzureFoundations700().text, cisAzureCompute201().text, p.text} {
		if _, err := f.fields(heads[1], p.main, false); err == nil {
			t.Error("accepted missing ordinary fields")
		}
		if !f.database {
			if _, err := f.fields(heads[1], p.main, true); err == nil {
				t.Error("accepted Database exception in another profile")
			}
		}
	}
	for _, name := range []string{"missing", "repeat", "first", "last", "previous", "next", "previous section", "next assessed", "wrong owner", "assessment", "no profile", "extra label", "empty profile", "empty reference", "unlabeled prose", "missing header", "wrong row", "wrong split", "blank split", "lost split", "extra split", "extra fragment", "split profile", "missing final row", "later page", "moved value", "different role", "no marker", "lost list", "joined list", "empty split", "changed label"} {
		t.Run(name, func(t *testing.T) {
			r, h := cisDatabaseSequence()
			l := h[1].lines
			switch name {
			case "missing":
				r[1].ID = "9.7"
				h[1].ID = "9.7"
			case "repeat":
				r = append(r, r...)
				h = append(h, h...)
			case "first":
				r = r[1:]
				h = h[1:]
			case "last":
				r = r[:2]
				h = h[:2]
			case "previous":
				r[0].ID = "9.7"
				h[0].ID = "9.7"
			case "next":
				r[2].ID = "11"
				h[2].ID = "11"
			case "previous section":
				r[0].Assessment = ""
				h[0].Assessment = ""
				h[0].Profile = false
			case "next assessed":
				r[2].Assessment = "Manual"
				h[2].Assessment = "Manual"
				h[2].Profile = true
			case "wrong owner":
				h[1].ID = "5.3.4"
				r[1].ID = h[1].ID
			case "assessment":
				h[1].Assessment = ""
				r[1].Assessment = ""
			case "no profile":
				h[1].Profile = false
			case "extra label":
				l[3].kind = cisLabel
				l[3].label = "Description:"
			case "empty profile":
				l[1].text = ""
			case "empty reference":
				l[3].text = ""
			case "unlabeled prose":
				h[1].lines = slices.Insert(l, 2, l[3])
			case "missing header":
				l[7].role = cisRowCell
			case "wrong row":
				l[11].role = cisHeader
			case "wrong split":
				l[14].layout.second.physical++
			case "blank split":
				l[14].layout.second.blanks++
			case "lost split":
				l[14].layout.second = nil
			case "extra split":
				l[13].layout.second = l[14].layout.second
			case "extra fragment":
				l[3].fragments = append(l[3].fragments, cisFragment{})
			case "split profile":
				l[1].fragments = append(l[1].fragments, cisFragment{})
				l[1].joined = true
			case "missing final row":
				h[1].lines = l[:12]
			case "later page":
				l[15].page++
			case "moved value":
				l[4].index++
			case "different role":
				l[3].kind = cisLiteral
			case "lost list":
				l[3].list = false
			case "joined list":
				l[4].list = false
			case "empty split":
				l[14].layout.second.raw = " "
			case "changed label":
				l[2].label = "Audit:"
			case "no marker":
				l[1].style.marker = false
			}
			if _, ok := check(r, h, p.text); ok {
				t.Error("accepted altered omission")
			}
		})
	}
	for i := range rows {
		for _, key := range []string{"page", "summary page", "title", "assessment", "profile", "id"} {
			r, h := cisDatabaseSequence()
			switch key {
			case "page":
				h[i].Page++
			case "summary page":
				r[i].Page++
			case "title":
				r[i].Title += "!"
			case "assessment":
				r[i].Assessment = "Changed"
			case "profile":
				h[i].Profile = !h[i].Profile
			case "id":
				r[i].ID = "11"
			}
			if _, ok := check(r, h, p.text); ok {
				t.Errorf("accepted %s on row %d", key, i)
			}
		}
	}
	for i := range heads[1].lines {
		for _, key := range []string{"blank", "physical", "page", "kind", "block", "index", "remove"} {
			r, h := cisDatabaseSequence()
			l := &h[1].lines[i]
			if i >= 6 && (key == "index" || key == "block") {
				continue
			}
			switch key {
			case "blank":
				l.layout.blanks++
			case "physical":
				l.layout.physical++
			case "page":
				l.page++
			case "kind":
				l.kind = cisTableRow
			case "block":
				l.block++
			case "index":
				l.index++
			case "remove":
				h[1].lines = slices.Delete(h[1].lines, i, i+1)
			}
			if _, ok := check(r, h, p.text); ok {
				t.Errorf("accepted %s on line %d", key, i)
			}
		}
	}
	for i, field := range cisFields() {
		if i == 0 || i == 7 || i == 9 {
			continue
		}
		_, h := cisDatabaseSequence()
		l := h[1].lines
		pos := 2
		if i == 8 {
			pos = 5
		}
		label := cisLine{cisOwnership: cisOwnership{kind: cisLabel, label: field.label}}
		h[1].lines = slices.Insert(l, pos, label, cisLine{text: "New"})
		if _, err := p.text.fields(h[1], p.main, true); err == nil {
			t.Errorf("allowed field %d in omission", i)
		}
	}
}

func TestCISBenchmark_AzureDatabaseChecklist(t *testing.T) {
	s := cisAzureDatabase201().summary
	for _, page := range []int{199, 200} {
		sample := func() []cisLine {
			var lines []cisLine
			top := 120.
			add := func(n int, id, text string, marked, wrap bool) {
				l := cisLine{layout: &cisLayout{physical: n, order: len(lines)}, page: page}
				if !wrap {
					l.layout.blanks = 1
				}
				for i, v := range []string{id, text, "☐", "☐"} {
					if v == "" || i > 1 && !marked {
						continue
					}
					x := []float64{77, 161, 481, 516}[i]
					l.words = append(l.words, cisWord{pciBox{x, top, x + 14, top + 13.38}, v})
				}
				cisAzureChecklistTokens(&l)
				lines = append(lines, l)
				top += 29
			}
			if page == 200 {
				add(3, "10", "Lilac", false, false)
				return lines
			}
			for i := range 14 {
				add(23+i*2, strconv.Itoa(i+21), "Sun", false, false)
			}
			for i, id := range []string{"9.8", "9.9"} {
				n := 51 + i*4
				add(n, "", "Sky", false, false)
				top -= 22.095
				add(n+1, id, "", true, true)
				top -= 22.095
				add(n+2, "", "(Manual)", false, true)
			}
			return lines
		}
		lines := sample()
		if _, err := s.rows(lines, 100, nil); err != nil {
			t.Fatalf("valid page %d: %v", page, err)
		}
		for i := range lines {
			if page == 199 && i < 14 {
				continue
			}
			for _, what := range []string{"tokens", "layout", "page"} {
				l := sample()
				switch what {
				case "tokens":
					l[i].layout.raw += " Extra"
				case "layout":
					l[i].layout.physical++
				case "page":
					l[i].page++
				}
				if _, err := s.rows(l, 100, nil); err == nil {
					t.Errorf("accepted %s at %d/%d", what, page, i)
				}
			}
		}
		if page == 199 {
			if _, err := s.rows(lines[1:], 100, nil); err == nil {
				t.Error("moved checklist rows")
			}
		} else {
			lines[0].words[0].Text = "11"
			lines[0].layout.raw = strings.Replace(lines[0].layout.raw, "10", "11", 1)
			if _, err := s.rows(lines, 100, nil); err == nil {
				t.Error("wrong checklist successor")
			}
		}
	}
}

func TestCISBenchmark_AzureDatabaseOrdinaryFields(t *testing.T) {
	p := cisAzureDatabase201()
	heads, err := cisReadFields(cisFixtureFields(), 2, cisFixtureGeometry(), cisFixtureMain(), cisFixtureText())
	if err != nil || len(heads) == 0 {
		t.Fatalf("fixture: %v", err)
	}
	h := heads[0]
	h.ID = "9.8"
	h.Page = 186
	if _, err = p.text.fields(h, p.main, false); err != nil {
		t.Fatalf("full fields: %v", err)
	}
	if _, err = p.text.fields(h, p.main, true); err == nil {
		t.Fatal("accepted full sequence as omission")
	}
	for i, field := range cisFields() {
		start := slices.IndexFunc(h.lines, func(l cisLine) bool { return l.label == field.label })
		if start < 0 {
			t.Fatal("missing fixture label")
		}
		end := start + 1
		for end < len(h.lines) && h.lines[end].kind != cisLabel {
			end++
		}
		changed := h
		changed.lines = slices.Delete(slices.Clone(h.lines), start, end)
		_, err = p.text.fields(changed, p.main, false)
		if (err == nil) != (i == 3 || i == 6 || i == 8) {
			t.Errorf("field %d", i)
		}
	}
}
