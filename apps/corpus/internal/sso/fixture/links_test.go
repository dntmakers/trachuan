package fixture

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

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
	ref, err := objects.Put(context.Background(), []byte(`<a href="/Act/A">link</a>`))
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, "manifest"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	for n := 1; n <= 23; n++ {
		line := manifestLine{Fixture: n, URL: Candidates()[n-1], Outcome: "missing"}
		if n == 1 {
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
