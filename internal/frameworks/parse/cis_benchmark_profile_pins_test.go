package parse

import (
	"math"
	"testing"
)

func TestCISBenchmark_ProfilePins(t *testing.T) {
	allowed := map[string]cisPins{
		"cisbenchawscompute-v2-0-1-pdf":  {fieldPresence: true},
		"cisbenchawsdatabase-v2-1-1-pdf": {fieldPresence: true, headerBands: true, historyLimit: true},
		"cisbenchawsstorage-v1-0-1-pdf":  {fieldPresence: true, fieldSubhead: true},
	}
	set := map[string]func(*cisProfile){
		"field presence": func(p *cisProfile) { p.text.fieldSHA = cisTestFieldHash(1) },
		"header bands":   func(p *cisProfile) { p.summary.yesHeader, p.summary.noHeader = cisBand{379, 400}, cisBand{425, 450} },
		"history limit":  func(p *cisProfile) { p.regions.historyLimit = 5 },
		"field subhead":  func(p *cisProfile) { p.text.subheads = []cisFieldSubhead{{field: 1}} },
		"label lines":    func(p *cisProfile) { p.text.labelLines.sha = cisTestLabelHash([5]uint32{0, 1, 9, 8, 6}) },
	}
	want := map[string]cisPins{
		"field presence": {fieldPresence: true},
		"header bands":   {headerBands: true},
		"history limit":  {historyLimit: true},
		"field subhead":  {fieldSubhead: true},
		"label lines":    {labelLines: true},
	}
	constants := map[string]func(*cisProfile){
		"none":            func(*cisProfile) {},
		"grid":            func(p *cisProfile) { p.gridSHA = cisFixtureDigest },
		"page width":      func(p *cisProfile) { p.geometry.width++ },
		"page count":      func(p *cisProfile) { p.regions.pages++ },
		"title tokens":    func(p *cisProfile) { p.titleTokens = !p.titleTokens },
		"ordinary limit":  func(p *cisProfile) { p.text.baseline++ },
		"lone Yes header": func(p *cisProfile) { p.summary.noHeader = cisBand{} },
	}
	specs := cisKnownBenchmarks()
	if len(specs) < 8 {
		t.Fatalf("known bindings: %d", len(specs))
	}
	for i, spec := range specs {
		other := allowed[spec.id]
		other.labelLines = true
		if got := spec.profile().pins(); got != other {
			t.Errorf("%s sets pins %+v", spec.id, got)
		}
		if !cisBenchmarkProfileMatches(spec.sha, spec.profile()) {
			t.Errorf("%s rejected its own profile", spec.id)
		}
		if next := specs[(i+1)%len(specs)].sha; cisBenchmarkProfileMatches(cisFixtureDigest, spec.profile()) || cisBenchmarkProfileMatches(next, spec.profile()) {
			t.Errorf("%s profile accepted under another digest", spec.id)
		}
	}
	for name, pin := range set {
		t.Run(name, func(t *testing.T) {
			_, fixture := cisFixtureDocument()
			pin(&fixture)
			if got := fixture.pins(); got != want[name] {
				t.Errorf("wrong pin flags %+v", got)
			}
			profiles := map[string]cisProfile{"fixture": fixture}
			for _, spec := range specs {
				p := spec.profile()
				pin(&p)
				profiles[spec.id] = p
			}
			for id, base := range profiles {
				for constant, change := range constants {
					p := base
					change(&p)
					if cisBenchmarkProfileMatches(cisFixtureDigest, p) {
						t.Errorf("%s with %s changed accepted under an unlisted digest", id, constant)
					}
					for _, spec := range specs {
						if cisBenchmarkProfileMatches(spec.sha, p) {
							t.Errorf("%s with %s changed accepted under %s", id, constant, spec.id)
						}
					}
				}
			}
			in, _ := cisFixtureDocument()
			if nodes, err := cisBenchmarkPages(in, cisFixtureDigest, fixture); err == nil || nodes != nil || err.Error() != "source fingerprint mismatch" {
				t.Errorf("pinned profile parsed under an unlisted digest: %v", err)
			}
		})
	}
	_, plain := cisFixtureDocument()
	if !cisBenchmarkProfileMatches(cisFixtureDigest, plain) {
		t.Error("rejected a profile without pins")
	}
}

func TestCISBenchmark_EveryLabelLinePin(t *testing.T) {
	specs := cisKnownBenchmarks()
	for i, spec := range specs {
		t.Run(spec.id, func(t *testing.T) {
			next := specs[(i+1)%len(specs)].profile().text.labelLines.sha
			for name, change := range map[string]func(*cisLabelLines){
				"removed":           func(l *cisLabelLines) { l.sha = "" },
				"changed":           func(l *cisLabelLines) { l.sha = cisTestLabelHash([5]uint32{0, 1, 9, 8, 6}) },
				"of another":        func(l *cisLabelLines) { l.sha = next },
				"floors removed":    func(l *cisLabelLines) { l.before, l.after = 0, 0 },
				"before one lower":  func(l *cisLabelLines) { l.before = math.Nextafter(l.before, 0) },
				"before one higher": func(l *cisLabelLines) { l.before = math.Nextafter(l.before, math.Inf(1)) },
				"after one lower":   func(l *cisLabelLines) { l.after = math.Nextafter(l.after, 0) },
				"after one higher":  func(l *cisLabelLines) { l.after = math.Nextafter(l.after, math.Inf(1)) },
			} {
				p := spec.profile()
				if !cisPinnedDigest(p.text.labelLines.sha) {
					t.Fatal("binding without a label-line pin")
				}
				change(&p.text.labelLines)
				entry := cisBenchmarkPDF(spec.code, spec.version, spec.revision, spec.sha, p)
				if cisBenchmarkProfileMatches(spec.sha, p) || cisBenchmarkProfileMatches(cisFixtureDigest, p) && p.text.labelLines.sha != "" || entry.Validate() == nil {
					t.Errorf("accepted a profile with its label lines %s", name)
				}
				if nodes, err := cisBenchmarkPages(PDFInputs{}, spec.sha, p); err == nil || nodes != nil || err.Error() != "source fingerprint mismatch" {
					t.Errorf("parsed a profile with its label lines %s: %v", name, err)
				}
			}
		})
	}
}
