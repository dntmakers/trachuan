package ocr

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

type roundFixture struct {
	*correctedFixture
	clock time.Time
}

type roundFinding struct {
	kind, ocr, pdf string
}

func roundTexts() []string {
	return []string{"Article 7 section x", "Article 7 section xx", "Article 7 section xxx"}
}

func newRoundFixture(t *testing.T) *roundFixture {
	t.Helper()
	base := newCorrectionFixture(t, roundTexts(), []int{1})
	return &roundFixture{correctedFixture: &correctedFixture{correctionFixture: base}, clock: base.sourceAt}
}

func (f *roundFixture) tick() time.Time {
	f.clock = f.clock.Add(time.Minute)
	return f.clock
}

func roundResult(pages []agentBatchPage, findings map[int]roundFinding) string {
	coverage := make([]string, len(pages))
	var items []string
	for i, page := range pages {
		finding, ok := findings[page.PhysicalPage]
		missing, structure := ok && finding.kind == "missing_text", "not_applicable"
		if missing {
			structure = "no"
		}
		coverage[i] = `{"page":` + strconv.Itoa(i+1) + `,"readable":true,"missing_text":` + strconv.FormatBool(missing) + `}`
		if ok {
			items = append(items, `{"page":`+strconv.Itoa(i+1)+`,"kind":"`+finding.kind+`","ocr":"`+finding.ocr+`","pdf":"`+finding.pdf+`","note":"synthetic","affects_structure":"`+structure+`"}`)
		}
	}
	return `{"wrong_document":false,"coverage":[` + strings.Join(coverage, ",") + `],"findings":[` + strings.Join(items, ",") + `]}`
}

func (f *roundFixture) checkDigest(t *testing.T, record ledgerRecord) string {
	t.Helper()
	path, err := agentBundlePath(f.l, record)
	if err != nil {
		t.Fatal(err)
	}
	check, err := readBundleDirectory(path, "check")
	if err != nil {
		t.Fatal(err)
	}
	return hashLine(check.Manifest)
}

func (f *roundFixture) visionCheck(t *testing.T, findings map[int]roundFinding) string {
	t.Helper()
	run, _, err := exportAgentLocked(context.Background(), f.l, f.reg, f.code, f.version, f.opts.ReadPDF, f.opts.Count, f.opts.Layout, f.opts.Renderer, f.tick())
	if err != nil {
		t.Fatal(err)
	}
	parsed, _ := f.checkBatches(t, run)
	replies := make([][]byte, len(parsed.Batches))
	for i, batch := range parsed.Batches {
		replies[i] = []byte(roundResult(batch.Pages, findings))
	}
	f.writeCheck(t, run, "round-vision", replies, f.tick())
	result, err := f.importCheck(run, f.tick())
	if err != nil {
		t.Fatal(err)
	}
	return f.checkDigest(t, *agentCompletion(f.l, result.Key))
}

func (f *roundFixture) exportRound(t *testing.T, source string) (string, error) {
	t.Helper()
	run, _, err := exportCorrectionLocked(context.Background(), f.l, f.reg, f.code, f.version, f.request(t, "correction", source), f.opts, f.tick())
	return run, err
}

func (f *roundFixture) answerRound(t *testing.T, run string, at time.Time, only ...string) {
	t.Helper()
	parsed, _ := f.batches(t, run)
	replies := make([][]byte, len(parsed.Batches))
	receipts := make([]correctionReceipt, len(parsed.Batches))
	for i := range parsed.Batches {
		var edits []string
		for _, finding := range f.findings(t, run, i+1) {
			if len(only) > 0 && !slices.Contains(only, finding.PDF) {
				continue
			}
			edits = append(edits, `{"page":`+strconv.Itoa(finding.Page)+`,"finding_sha256":"`+finding.FindingSHA256+`","before":"`+finding.OCR+`","after":"`+finding.PDF+`","anchor_side":"none","anchor":""}`)
		}
		replies[i] = f.reply(t, run, run, "correction", i+1, strings.Join(edits, ","))
		receipts[i] = correctionReceipt{"sol-model", at}
	}
	f.write(t, run, replies, receipts)
}

func (f *roundFixture) correct(t *testing.T, source string, only ...string) (ledgerRecord, string) {
	t.Helper()
	run, err := f.exportRound(t, source)
	if err != nil {
		t.Fatal(err)
	}
	return f.commitRound(t, run, only...)
}

func (f *roundFixture) commitRound(t *testing.T, run string, only ...string) (ledgerRecord, string) {
	t.Helper()
	f.answerRound(t, run, f.tick(), only...)
	if _, err := f.importAt(run, f.tick()); err != nil {
		t.Fatal(err)
	}
	records := f.correctionRecords()
	record, manifest, _ := f.correctionReading(t, records[len(records)-1])
	if record.AgentRunID != run {
		t.Fatal("missing round correction record")
	}
	return record, manifest
}

func (f *roundFixture) exportRecheck(t *testing.T, manifest string) string {
	t.Helper()
	run, _, err := exportCorrectedCheckLocked(context.Background(), f.l, f.reg, f.code, f.version, f.request(t, "corrected_check", manifest), f.opts, f.tick())
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func (f *roundFixture) answerRecheck(t *testing.T, run string, findings map[int]roundFinding) (ledgerRecord, string) {
	t.Helper()
	return f.answerRecheckAs(t, run, "sol-model", findings)
}

func (f *roundFixture) answerRecheckAs(t *testing.T, run, model string, findings map[int]roundFinding) (ledgerRecord, string) {
	t.Helper()
	parsed, _ := f.checkBatches(t, run)
	replies := make([][]byte, len(parsed.Batches))
	for i, batch := range parsed.Batches {
		replies[i] = f.envelope(t, run, run, "corrected_check", i+1, roundResult(batch.Pages, findings))
	}
	f.writeCheck(t, run, model, replies, f.tick())
	result, err := f.importCheck(run, f.tick())
	if err != nil {
		t.Fatal(err)
	}
	record := *agentCompletion(f.l, result.Key)
	return record, f.checkDigest(t, record)
}

func (f *roundFixture) recheck(t *testing.T, manifest string, findings map[int]roundFinding) (ledgerRecord, string) {
	t.Helper()
	return f.answerRecheck(t, f.exportRecheck(t, manifest), findings)
}

type roundChain struct {
	first        ledgerRecord
	firstReading string
	firstCheck   ledgerRecord
	firstDigest  string
}

func (f *roundFixture) firstRound(t *testing.T) roundChain {
	t.Helper()
	source := f.visionCheck(t, map[int]roundFinding{1: {"article_label", "Article 7", "Article 7a"}})
	run, err := f.exportRound(t, source)
	if err != nil {
		t.Fatal(err)
	}
	return f.completeFirstRound(t, run)
}

func (f *roundFixture) completeFirstRound(t *testing.T, run string) roundChain {
	t.Helper()
	var c roundChain
	c.first, c.firstReading = f.commitRound(t, run)
	c.firstCheck, c.firstDigest = f.recheck(t, c.firstReading, firstRecheckFindings())
	return c
}

func firstRecheckFindings() map[int]roundFinding {
	return map[int]roundFinding{1: {"article_label", "section", "Section"}, 2: {"date", "7", "8"}}
}

func framedInputDigest(jpegs [][]byte, texts []string) string {
	h := sha256.New()
	write := func(size int) {
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(size))
		h.Write(b[:])
	}
	write(len(texts))
	for i, text := range texts {
		write(len(jpegs[i]))
		h.Write(jpegs[i])
		write(len(text))
		h.Write([]byte(text))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func pageTexts(pages []bundlePage) []string {
	texts := make([]string, len(pages))
	for i, page := range pages {
		texts[i] = page.Text
	}
	return texts
}
