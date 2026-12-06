//go:build integration

package extract

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/docx"
	"danny.vn/trachuan/apps/corpus/internal/ocrstore"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

func componentLimitFixture(t *testing.T, tree string, html []byte, declared int, ocrText ...[]byte) (*Stage, stage.Env, stage.Run, stage.Item) {
	t.Helper()
	ctx := context.Background()
	db, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	var runID int64
	if err = db.QueryRow(ctx, `INSERT INTO run(country,rel,state,snapshot) VALUES ('vn','20990107','running','{}') RETURNING id`).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	artifacts := artifact.Store{Root: componentTestDir(t)}
	art, err := artifacts.PublishContent(ctx, "fetch", strings.Repeat("a", 64), func(dir string) error {
		files := "[]"
		if len(ocrText) > 0 {
			pdf := []byte("synthetic pdf")
			hash := fmt.Sprintf("%x", sha256.Sum256(pdf))
			if e := os.Mkdir(filepath.Join(dir, "files"), 0700); e != nil {
				return e
			}
			if e := os.WriteFile(filepath.Join(dir, "files", hash), pdf, 0600); e != nil {
				return e
			}
			files = fmt.Sprintf(`[{"name":"source.pdf","sha256":"%s","size":%d}]`, hash, len(pdf))
		}
		if html != nil {
			hash := fmt.Sprintf("%x", sha256.Sum256(html))
			if e := os.Mkdir(filepath.Join(dir, "files"), 0700); e != nil {
				return e
			}
			if e := os.WriteFile(filepath.Join(dir, "files", hash), html, 0600); e != nil {
				return e
			}
			files = fmt.Sprintf(`[{"name":"1_content.html","sha256":"%s","size":%d}]`, hash, declared)
		}
		for name, data := range map[string]string{"tree.json": tree, "detail.json": `{"data":{"id":"1"}}`, "files.json": files} {
			if e := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	if err = db.QueryRow(ctx, `INSERT INTO artifact(stage,item_key,input_hash,recipe_hash,path,sha256) VALUES ('fetch','vn:vbpl:1',$1,$2,$3,$4) RETURNING id`, art.InputHash, strings.Repeat("a", 64), art.Path, art.SHA256).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,artifact_id,input_hash,recipe_hash) VALUES ($1,'fetch','vn:vbpl:1','done',0,$2,$3,$4)`, runID, id, art.InputHash, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	s := New()
	if len(ocrText) > 0 {
		ocr := ocrstore.Open(componentTestDir(t), db)
		pdf := fmt.Sprintf("%x", sha256.Sum256([]byte("synthetic pdf")))
		if _, err = ocr.Put(ctx, pdf, "vision-ocr/builtin-latest", "banhmi", pgtype.Int4{}, ocrText[0]); err != nil {
			t.Fatal(err)
		}
		entries, lookupErr := ocr.Lookup(ctx, []string{pdf}, []string{"vision-ocr/builtin-latest"}, "")
		if lookupErr != nil {
			t.Fatal(lookupErr)
		}
		check := []byte(`{"same_document":true,"pages":1,"pdf_pages":1,"items":[],"verdict":"clean"}`)
		var flagged int32
		if len(ocrText) > 1 {
			check = []byte(`{"same_document":true,"pages":1,"pdf_pages":1,"items":[{"kind":"article_label","page":1,"ocr":"1","pdf":"2","note":"synthetic"}],"verdict":"flagged"}`)
			flagged = 1
		}
		if _, err = ocr.PutCheck(ctx, entries[pdf].Text, "checker", check, flagged, true); err != nil {
			t.Fatal(err)
		}
		s.WithOCR(ocr, nil, "checker")
		if len(ocrText) > 1 {
			checked, lookupErr := ocr.Lookup(ctx, []string{pdf}, []string{"vision-ocr/builtin-latest"}, "checker")
			if lookupErr != nil || checked[pdf].Check == nil {
				t.Fatalf("lookup check: %v", lookupErr)
			}
			s.WithWaivers(Waivers{entries: []Waiver{{Key: "vn:vbpl:1", PDFSHA256: pdf, CheckSHA256: checked[pdf].Check.ResultSha256, Reason: "synthetic", Reviewed: "2099-01-01", Items: []WaiverItem{{Page: 1, Kind: "article_label", OCR: "1", PDF: "2", Reading: "1"}}}}})
		}
	}
	snapshot := stage.Snapshot{ExtractRecordContract: stage.ExtractRecordComponentsV2, DOCXAppendices: &stage.DOCXAppendixDeclaration{RegistryYAML: "[]", RegistrySHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("[]"))), BodyRecipeSHA256: s.BodyRecipeHashV2(), ParserRecipeSHA256: docx.ParserRecipeSHA256}}
	snapshot.Recipes = map[string]string{"extract": s.Recipe(snapshot), "fetch": strings.Repeat("a", 64)}
	entries := []membership.Entry{{DocumentKey: "vn:vbpl:1", Source: "vbpl", SourceID: "1", Class: "primary", Disposition: "active"}}
	setComponentTestAuthority(t, db, runID, &snapshot, entries, entries)
	run := stage.Run{ID: runID, Snapshot: snapshot}
	env := stage.Env{DB: db, Artifacts: artifacts}
	planComponentTestRun(t, env, s, run)
	items, err := s.Plan(ctx, env, run)
	if err != nil || len(items) != 1 {
		t.Fatalf("plan=%+v err=%v", items, err)
	}
	return s, env, run, items[0]
}

type countingComponentOCR struct {
	ocrReader
	reads int
}

func (r *countingComponentOCR) ReadText(text store.OcrText) ([]byte, error) {
	r.reads++
	return r.ocrReader.ReadText(text)
}

func TestComponentProcess_EmptyCheckedOCRAndAdoption(t *testing.T) {
	ctx := context.Background()
	s, env, run, item := componentLimitFixture(t, `{"success":true,"data":[]}`, nil, 0, []byte("synthetic empty"))
	reader := &countingComponentOCR{ocrReader: s.ocr}
	s.ocr = reader
	out, err := s.Process(ctx, env, run, item)
	if err != nil || out.Artifact == nil {
		t.Fatalf("process=%+v err=%v", out, err)
	}
	if reader.reads != 1 {
		t.Fatalf("process OCR reads=%d", reader.reads)
	}
	reader.reads = 0
	if err = s.VerifyReuse(ctx, env, run, item, *out.Artifact); err != nil {
		t.Fatalf("reuse: %v", err)
	}
	if reader.reads != 1 {
		t.Fatalf("reuse OCR reads=%d", reader.reads)
	}
	reader.reads = 0
	again, err := s.Process(ctx, env, run, item)
	if err != nil || again.Artifact == nil || !again.Artifact.Adopted {
		t.Fatalf("adoption=%+v err=%v", again, err)
	}
	if reader.reads != 1 {
		t.Fatalf("adoption OCR reads=%d", reader.reads)
	}
}

func TestComponentProcess_EmptyWaivedOCR(t *testing.T) {
	ctx := context.Background()
	s, env, run, item := componentLimitFixture(t, `{"success":true,"data":[]}`, nil, 0, []byte("synthetic empty"), []byte("waived"))
	reader := &countingComponentOCR{ocrReader: s.ocr}
	s.ocr = reader
	out, err := s.Process(ctx, env, run, item)
	if err != nil || out.Artifact == nil || reader.reads != 1 {
		t.Fatalf("process=%+v reads=%d err=%v", out, reader.reads, err)
	}
	reader.reads = 0
	if err = s.VerifyReuse(ctx, env, run, item, *out.Artifact); err != nil || reader.reads != 1 {
		t.Fatalf("reuse reads=%d err=%v", reader.reads, err)
	}
}

func TestComponentProcess_ForgedEmptyHTML(t *testing.T) {
	html := []byte("<p>Điều 1. Nội dung</p><p>" + strings.Repeat("nội dung ", 60) + "</p>")
	s, env, run, item := componentLimitFixture(t, `{"success":true,"data":[]}`, html, len(html))
	checkForgedEmpty(t, s, env, run, item, "html_transcription")
}

func TestComponentProcess_ForgedEmptyOCR(t *testing.T) {
	text := []byte("Điều 1. Nội dung\n" + strings.Repeat("nội dung ", 80))
	s, env, run, item := componentLimitFixture(t, `{"success":true,"data":[]}`, nil, 0, text)
	checkForgedEmpty(t, s, env, run, item, "ocr")
}

func checkForgedEmpty(t *testing.T, s *Stage, env stage.Env, run stage.Run, item stage.Item, source string) {
	t.Helper()
	ctx := context.Background()
	placeholder := artifact.Result{Path: filepath.Join("extract", item.InputHash+"-"+s.Recipe(run.Snapshot)), InputHash: item.InputHash}
	request, _, err := s.prepareComponentAdmissionResolved(ctx, env, run, item, placeholder, nil)
	if err != nil {
		t.Fatal(err)
	}
	members, err := verifiedComponentFetchMembers(ctx, request.FetchDir, request.FetchSHA256, run.Snapshot.ExtractRecordContract)
	if err != nil {
		t.Fatal(err)
	}
	selected, nodes, ocrData, err := s.resolveFrozenV1(ctx, env, run, stage.Item{Key: item.Key, InputHash: request.Selection.InputHash}, store.GetExtractInputRow{Path: request.FetchDir, Sha256: request.FetchSHA256}, members)
	if err != nil || selected.source != source {
		t.Fatalf("selection=%s err=%v", selected.source, err)
	}
	if source == "ocr" {
		selected.ocrParsed = false
		ocrData = []byte("synthetic empty")
	} else {
		selected.data = []byte(strings.Repeat("<div>", 65) + strings.Repeat("x", 300))
	}
	forged, err := s.materializeComponentBody(ctx, item.Key, selected, nodes, ocrData, members)
	if err != nil || forged.emptyProof == nil {
		t.Fatalf("forge=%+v err=%v", forged, err)
	}
	encoded, err := s.serializePresentComponents(ctx, run.Snapshot, forged.body, forged.text, request.FetchDir, request.FetchSHA256)
	if err != nil {
		t.Fatal(err)
	}
	art, err := env.Artifacts.Publish(ctx, "extract", item.InputHash, s.Recipe(run.Snapshot), func(dir string) error {
		for name, data := range map[string][]byte{"text.json": encoded.Text, "body.json": encoded.Body, "provisions.json": encoded.Provisions, "report.json": encoded.Report} {
			if writeErr := os.WriteFile(filepath.Join(dir, name), data, 0600); writeErr != nil {
				return writeErr
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.VerifyReuse(ctx, env, run, item, art); err == nil || !strings.Contains(err.Error(), "falsely claims empty") {
		t.Fatalf("forged empty reuse: %v", err)
	}
	if out, processErr := s.Process(ctx, env, run, item); processErr == nil || out.Artifact != nil {
		t.Fatalf("adopted forged empty winner: %+v err=%v", out, processErr)
	}
}

func TestComponentProcess_TreeTooLarge(t *testing.T) {
	tree := `{"success":true,"data":[` + strings.Repeat(`{"children":[`, 33) + strings.Repeat(`]}`, 33) + `]}`
	s, env, run, item := componentLimitFixture(t, tree, nil, 0)
	out, err := s.Process(context.Background(), env, run, item)
	if err != nil || out.State != "gap" || out.Artifact != nil || len(out.Gaps) != 1 || out.Gaps[0].Kind != "tree_too_large" {
		t.Fatalf("output=%+v err=%v", out, err)
	}
}

func TestComponentProcess_HTMLSizeStraddles(t *testing.T) {
	for _, tc := range []struct {
		name     string
		html     []byte
		declared int
	}{
		{"declared over", []byte(strings.Repeat("x", 300)), 50000001},
		{"actual over", []byte(strings.Repeat("x", 50000001)), 300},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, env, run, item := componentLimitFixture(t, `{"success":true,"data":[]}`, tc.html, tc.declared)
			out, err := s.Process(context.Background(), env, run, item)
			if err != nil || out.Artifact == nil {
				t.Fatalf("output=%+v err=%v", out, err)
			}
			if err = s.VerifyReuse(context.Background(), env, run, item, *out.Artifact); err != nil {
				t.Fatal(err)
			}
			resolution, err := s.Resolve(context.Background(), env, run, item, *out.Artifact)
			if err != nil || !hasGap(resolution.Gaps, "text_limit", "file exceeds 50000000 bytes") {
				t.Fatalf("resolution=%+v err=%v", resolution, err)
			}
		})
	}
}
