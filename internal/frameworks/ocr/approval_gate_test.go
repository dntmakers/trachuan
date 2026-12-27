package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func localParserGate(ctx context.Context, managed, work string, reg *registry.Registry, waiverBytes, approvalBytes []byte, read func(registry.File) ([]byte, error), count func(context.Context, []byte) (int, error), layout func(context.Context, []byte) ([]string, error), renderer VisionRenderer, clock func() time.Time) (map[EditionKey]GateDecision, error) {
	policy, err := approvalPolicy(reg, approvalBytes)
	if err != nil {
		return nil, err
	}
	return localPolicyGate(ctx, policy, managed, work, reg, waiverBytes, read, count, layout, renderer, clock)
}

func withParserLessEdition(base *registry.Registry) *registry.Registry {
	reg := *base
	other := base.Frameworks[0]
	other.Code, other.Parser, other.OCR = "other", "", nil
	reg.Frameworks = append(slices.Clone(base.Frameworks), other)
	return &reg
}

func (f *correctedFixture) approval(pages string) parserApproval {
	return approvalFor(f.code, f.version, f.vision.Vision.PDFSHA256, pages)
}

func (s *sealedCorrection) parserInput(t *testing.T, reg *registry.Registry, approvals []byte) GateDecision {
	t.Helper()
	decisions, err := CaptureService{}.Gate(s.out, reg, s.bound(), nil, approvals, 2)
	if err != nil {
		t.Fatal(err)
	}
	return decisions[EditionKey{Code: s.code, Version: s.version}]
}

func (f *correctedFixture) localParserInput(t *testing.T, reg *registry.Registry, approvals []byte) (map[EditionKey]GateDecision, error) {
	t.Helper()
	managed := f.l.lock.path
	if err := f.l.Close(); err != nil {
		t.Fatal(err)
	}
	f.l = nil
	return localParserGate(context.Background(), managed, f.work, reg, nil, approvals, f.opts.ReadPDF, f.opts.Count, f.opts.Layout, f.opts.Renderer, func() time.Time { return f.at.Add(time.Hour) })
}

func TestParserApproval_VisionReading(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"Vision registry v2", "correction opt-in"} {
		t.Run(name, func(t *testing.T) {
			f := newCorrectedFixture(t, false)
			reg := f.captureRegistry()
			if name == "Vision registry v2" {
				reg = f.legacyRegistry()
			}
			s, err := f.sealWith(t, reg, nil, nil)
			if err != nil || s.row.correction != nil {
				t.Fatalf("seal Vision: %v", err)
			}
			if registeredOCRPDF(reg.Frameworks[0], parse.Default()) != f.vision.Vision.PDFSHA256 {
				t.Fatal("fixture PDF digest differs from the registry")
			}
			gate, err := ocrGateVersion(s.out, reg, s.bound(), nil, 2)
			if err != nil {
				t.Fatal(err)
			}
			reading := gate[EditionKey{Code: f.code, Version: f.version}]
			if !reading.Admitted || reading.PagesSHA256 != f.vision.Vision.Pages.SHA256 || hashLine(f.parseStream(t, s)) != reading.PagesSHA256 {
				t.Fatalf("OCR gate reading %+v", reading)
			}
			scoped := withParserLessEdition(reg)
			approved := approvalYAML(f.approval(f.vision.Vision.Pages.SHA256), approvalFor("other", f.version, approvalPDF, approvalPages))
			got := s.parserInput(t, scoped, approved)
			if !reflect.DeepEqual(got, reading) || !slices.Equal(got.Pages, f.parseStreamPages(t, s)) {
				t.Fatalf("approved parser input %+v", got)
			}
			for blocked, approvals := range map[string][]byte{
				"absent file":         nil,
				"absent entry":        approvalYAML(),
				"another edition":     approvalYAML(approvalFor("other", f.version, f.vision.Vision.PDFSHA256, f.vision.Vision.Pages.SHA256)),
				"another PDF digest":  approvalYAML(approvalFor(f.code, f.version, strings.Repeat("d", 64), f.vision.Vision.Pages.SHA256)),
				"another page stream": approvalYAML(f.approval(strings.Repeat("e", 64))),
			} {
				if input := s.parserInput(t, scoped, approvals); !reflect.DeepEqual(input, GateDecision{}) {
					t.Fatalf("%s: parser input %+v", blocked, input)
				}
			}
			malformed := approvalYAML(f.approval(f.vision.Vision.Pages.SHA256), approvalFor("other", f.version, "x", approvalPages))
			if _, err = (CaptureService{}).Gate(s.out, scoped, s.bound(), nil, malformed, 2); err == nil || !strings.Contains(err.Error(), "parse OCR approvals") {
				t.Fatalf("replay accepted a malformed out-of-scope entry: %v", err)
			}
			if _, err = (CaptureService{}).Gate(s.out, scoped, s.bound(), nil, approved, 1); err == nil {
				t.Fatal("selection 1 accepted approvals")
			}
			local, err := f.localParserInput(t, scoped, approved)
			if err != nil || !reflect.DeepEqual(local, map[EditionKey]GateDecision{{Code: f.code, Version: f.version}: got}) {
				t.Fatalf("local parser input differs from replay: %+v %v", local, err)
			}
			if _, err = localParserGate(context.Background(), "", f.work, scoped, nil, malformed, f.opts.ReadPDF, f.opts.Count, f.opts.Layout, f.opts.Renderer, nil); err == nil || !strings.Contains(err.Error(), "parse OCR approvals") {
				t.Fatalf("local gate accepted a malformed out-of-scope entry: %v", err)
			}
		})
	}
}

func (f *correctedFixture) parseStreamPages(t *testing.T, s *sealedCorrection) []string {
	t.Helper()
	var pages []string
	if err := scanBundlePages(bytes.NewReader(f.parseStream(t, s)), func(row bundlePage) error {
		pages = append(pages, row.Text)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return pages
}

func TestParserApproval_NewerCorrectionNeedsNewEntry(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, false)
	first := f.sealCorrection(t, nil)
	visionApproval := approvalYAML(f.approval(f.vision.Vision.Pages.SHA256))
	if got := first.parserInput(t, first.reg, visionApproval); !got.Admitted || got.Corrected {
		t.Fatalf("approved Vision reading %+v", got)
	}
	f.checkedCorrection(t)
	second := f.sealCorrection(t, nil)
	if second.row.correction == nil {
		t.Fatal("newer gate-passing correction not selected")
	}
	corrected := second.row.correction.choice.decision.PagesSHA256
	if corrected == f.vision.Vision.Pages.SHA256 || hashLine(f.parseStream(t, second)) != corrected {
		t.Fatalf("corrected page stream digest %q", corrected)
	}
	if got := second.parserInput(t, second.reg, visionApproval); !reflect.DeepEqual(got, GateDecision{}) {
		t.Fatalf("older approval admitted the newer correction: %+v", got)
	}
	replaced := approvalYAML(f.approval(corrected))
	got := second.parserInput(t, second.reg, replaced)
	if !got.Admitted || !got.Corrected || !slices.Equal(got.Pages, []string{"Article 8 section x"}) {
		t.Fatalf("replaced approval %+v", got)
	}
	visionPages := f.parseStreamPages(t, first)
	if old := first.parserInput(t, first.reg, replaced); !reflect.DeepEqual(old, GateDecision{}) {
		t.Fatalf("first snapshot admitted under another approval: %+v", old)
	}
	local, err := f.localParserInput(t, second.reg, replaced)
	if err != nil || !reflect.DeepEqual(local, map[EditionKey]GateDecision{{Code: f.code, Version: f.version}: got}) {
		t.Fatalf("local parser input differs from replay: %+v %v", local, err)
	}
	if err = os.Rename(filepath.Join(f.work, "ocr"), filepath.Join(f.work, "ocr-moved")); err != nil {
		t.Fatal(err)
	}
	if old := first.parserInput(t, first.reg, visionApproval); !old.Admitted || old.Corrected || !slices.Equal(old.Pages, visionPages) {
		t.Fatalf("first snapshot does not replay offline with its sealed approval: %+v", old)
	}
	if newer := second.parserInput(t, second.reg, replaced); !reflect.DeepEqual(newer, got) {
		t.Fatalf("second snapshot does not replay offline: %+v", newer)
	}
}

func TestParserApproval_AcceptanceReadsNoApprovals(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, false)
	s := f.sealCorrection(t, nil)
	source := t.TempDir()
	if err := os.Mkdir(filepath.Join(source, "trachuan"), 0700); err != nil {
		t.Fatal(err)
	}
	managed, clock := f.closedLedger(t)
	accept := func() map[string][]byte {
		t.Helper()
		run, err := acceptSourceEdition(context.Background(), managed, source, f.work, f.acceptanceRegistry(), f.code, f.version, f.opts, clock)
		if err != nil {
			t.Fatal(err)
		}
		return acceptanceTree(t, f.work, run)
	}
	absent := accept()
	if err := os.WriteFile(filepath.Join(source, "trachuan", "ocr-approvals.yaml"), []byte("schema_version: 1\napprovals: []\nextra: 1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	malformed := accept()
	if !reflect.DeepEqual(absent, malformed) || len(absent) != 2 {
		t.Fatalf("acceptance changed with a malformed approval file")
	}
	var decision acceptanceDecision
	if err := json.Unmarshal(absent["decision.json"], &decision); err != nil || !decision.Admitted || decision.PagesSHA256 == nil {
		t.Fatalf("acceptance decision %s: %v", absent["decision.json"], err)
	}
	got := s.parserInput(t, s.reg, approvalYAML(approvalFor(f.code, f.version, decision.PDFSHA256, *decision.PagesSHA256)))
	rows := make([]bundlePage, len(got.Pages))
	for i, text := range got.Pages {
		rows[i] = bundlePage{Page: i + 1, Text: text, ImageSHA256: f.vision.Vision.Images[i].SHA256}
	}
	stream, _, err := encodeBundlePages(rows)
	if err != nil || !got.Admitted || !bytes.Equal(stream, absent["resolved-pages.jsonl"]) {
		t.Fatalf("parser input differs from the acceptance reading: %+v %v", got, err)
	}
}
