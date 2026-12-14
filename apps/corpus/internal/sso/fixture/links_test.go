package fixture

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

func TestCandidates_ExtraProvenance(t *testing.T) {
	links := make(map[string]bool)
	body := []byte(`<a href="/Act/A">root</a><a href="https://sso.agc.gov.sg/Act/B">absolute</a><a href="../Act/C">relative</a><a href="/Act/../Act/D">traversal</a><a href="//sso.agc.gov.sg/Act/E">authority</a><a href="/Act/%41">encoded</a>`)
	collectLinks(links, "https://sso.agc.gov.sg/Act/PSA2019", "text/html", body)
	if len(links) != 2 || !links["https://sso.agc.gov.sg/Act/A"] || !links["https://sso.agc.gov.sg/Act/B"] {
		t.Fatalf("links %v", links)
	}
	links = make(map[string]bool)
	collectLinks(links, "https://sso.agc.gov.sg/", "application/xhtml+xml", body)
	if len(links) != 0 {
		t.Fatalf("XHTML links admitted: %v", links)
	}
}

func TestCandidates_ResumeEarlierVerified(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "sso-v1")
	if mkdirErr := os.Mkdir(root, 0700); mkdirErr != nil {
		t.Fatal(mkdirErr)
	}
	objects, err := sgcache.Open(root, "fixtures", "test")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(base, "manifest"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	extra := []string{"https://sso.agc.gov.sg/Act/Approved", "https://sso.agc.gov.sg/Act/Future"}
	urls := append(Candidates(), extra...)
	for _, tc := range []struct {
		n                    int
		outcome, media, link string
	}{
		{1, "missing", "text/html", "/Act/Missing"}, {2, "recorded", "application/xhtml+xml", "/Act/XHTML"}, {11, "recorded", "text/html", "/Act/Approved"}, {25, "recorded", "text/html", "/Act/Future"},
	} {
		ref, err := objects.Put(context.Background(), []byte(`Singapore Statutes Online <a href="`+tc.link+`">link</a>`))
		if err != nil {
			t.Fatal(err)
		}
		route, err := transport.Route(urls[tc.n-1])
		if err != nil {
			t.Fatal(err)
		}
		line := manifestLine{Fixture: tc.n, URL: urls[tc.n-1], Route: route, Status: 200, Outcome: tc.outcome, SHA256: ref.SHA256, Size: ref.Size, Headers: map[string]string{"content-type": tc.media}, MediaType: tc.media, PauseReasons: []string{}}
		if tc.n == 11 || tc.n == 25 {
			line.Attempt = fmt.Sprintf("test-f%02d-r0", tc.n)
			line.StartedAt = "2026-01-01T00:00:00Z"
			line.Sent = true
		}
		if err := writeManifest(f, line); err != nil {
			t.Fatal(err)
		}
	}
	cfg := Config{Resume: true, Extra: extra, Recorded: map[int]Progress{1: {Done: true}, 2: {Done: true}, 11: {Done: true}, 25: {Done: true}}, Objects: objects, Manifest: f}
	links := make(map[string]bool)
	if err := recordedLinks(context.Background(), cfg, links); err != nil {
		t.Fatal(err)
	}
	if len(links) != 1 || !links["https://sso.agc.gov.sg/Act/Approved"] {
		t.Fatalf("links %v", links)
	}
}

func TestCapture_ResumedExtraRejectsTooManyLines(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "manifest"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	line := manyWAFActionsLine()
	line.WAFActions = []string{}
	for range manifestLineCount + 1 {
		if err = writeManifest(f, line); err != nil {
			t.Fatal(err)
		}
	}
	cfg := Config{Resume: true, Extra: []string{"https://sso.agc.gov.sg/Act/A"}, Recorded: map[int]Progress{1: {Done: true}}, Objects: wiringObjects{fakeObjects: &fakeObjects{}}, Manifest: f}
	if err = recordedLinks(context.Background(), cfg, map[string]bool{}); err == nil {
		t.Fatal("accepted too many manifest lines")
	}
}

func TestCapture_ResumedExtraLargeManifestLine(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "sso-v1")
	if err = os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	objects, err := sgcache.Open(root, "fixtures", "test")
	if err != nil {
		t.Fatal(err)
	}
	ref, err := objects.Put(context.Background(), []byte(`Singapore Statutes Online <a href="/Act/A">link</a>`))
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(base, "manifest"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	line := manifestLine{Fixture: 2, URL: Candidates()[1], Attempt: "test-f02-r0", Route: ledger.RouteHome, StartedAt: "2026-01-01T00:00:00Z", Sent: true, Status: 200, Outcome: "recorded", SHA256: ref.SHA256, Size: ref.Size, Headers: map[string]string{"content-type": "text/html"}, MediaType: "text/html", PauseReasons: []string{}}
	if err = writeManifest(f, line); err != nil {
		t.Fatal(err)
	}
	if err = writeManifest(f, manyWAFActionsLine()); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Resume: true, Extra: []string{"https://sso.agc.gov.sg/Act/A"}, Recorded: map[int]Progress{2: {Done: true, Attempts: 1}}, Objects: objects, Manifest: f}
	links := map[string]bool{}
	if err = recordedLinks(context.Background(), cfg, links); err != nil || !links[cfg.Extra[0]] {
		t.Fatalf("links %v error %v", links, err)
	}
}

func TestCapture_ResumedExtraLink(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "sso-v1")
	if err = os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	objects, err := sgcache.Open(root, "fixtures", "test")
	if err != nil {
		t.Fatal(err)
	}
	ref, err := objects.Put(context.Background(), []byte(`Singapore Statutes Online <a href="/Act/A">link</a>`))
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, "manifest"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	for n := 1; n <= 23; n++ {
		route, routeErr := transport.Route(Candidates()[n-1])
		if routeErr != nil {
			t.Fatal(routeErr)
		}
		line := manifestLine{Fixture: n, URL: Candidates()[n-1], Attempt: fmt.Sprintf("test-f%02d-r0", n), Route: route, StartedAt: "2026-01-01T00:00:00Z", Sent: true, Status: 404, Outcome: "missing", SHA256: ref.SHA256, Size: ref.Size, Headers: map[string]string{"content-type": "text/html"}, MediaType: "text/html", PauseReasons: []string{}}
		if n == 2 {
			line.Outcome = "recorded"
			line.Status = 200
			line.Route = ledger.RouteHome
			line.SHA256 = ref.SHA256
			line.Size = ref.Size
			line.Headers = map[string]string{"content-type": "text/html"}
		}
		if err = writeManifest(f, line); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	recorded, err := ReadManifest(f)
	if err != nil {
		t.Fatal(err)
	}
	cfg, fetch, _, _, _, _ := configForTest()
	cfg.Resume = true
	cfg.Recorded = recorded
	cfg.Objects = objects
	cfg.Manifest = f
	cfg.Extra = []string{"https://sso.agc.gov.sg/Act/A"}
	fetch.responses = []transport.Response{{Sent: true, Status: 403}}
	result, err := Capture(context.Background(), cfg)
	if err != nil || result.Stopped != "denied" || fetch.calls != 1 {
		t.Fatalf("result %+v error %v calls %d", result, err, fetch.calls)
	}
}
