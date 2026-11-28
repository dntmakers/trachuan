package fetch

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/filecache"
	"danny.vn/trachuan/apps/corpus/internal/sourcegate"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/vbpl"
	"danny.vn/trachuan/internal/testwait"
	"golang.org/x/time/rate"
)

func testClient(base string) *vbpl.Client {
	return vbpl.NewWithBase(base, "test", vbpl.WithTestHTTP(), vbpl.WithLimits(float64(rate.Inf), 8), vbpl.WithBackoffs(time.Millisecond, time.Millisecond, time.Millisecond))
}

type fixtureServer struct {
	files            []map[string]any
	bodies           map[string]string
	missing          bool
	oversized        bool
	treeBody         string
	detailID         string
	detailBody       string
	barrier          int32
	arrived          atomic.Int32
	released         chan struct{}
	timedOut         atomic.Bool
	treeStatus       int
	detailStatus     int
	diagramStatus    int
	filesStatus      int
	downloadStarted  chan struct{}
	downloadRelease  chan struct{}
	downloadStatus   int
	downloadStatuses map[string]int
	downloads        atomic.Int32
	requests         atomic.Int32
}

func setup(t *testing.T, f *fixtureServer) (*Stage, stage.Env) {
	t.Helper()
	var guard context.Context
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/attachment/") {
			f.requests.Add(1)
		}
		if f.oversized {
			_, _ = w.Write(make([]byte, 20_000_001))
			return
		}
		if f.barrier > 0 && !strings.HasPrefix(r.URL.Path, "/attachment/") {
			if f.arrived.Add(1) == f.barrier {
				close(f.released)
			}
			select {
			case <-f.released:
			case <-guard.Done():
				f.timedOut.Store(true)
			}
		}
		switch {
		case r.URL.Path == "/doc/66518":
			if f.detailStatus != 0 {
				w.WriteHeader(f.detailStatus)
				return
			}
			if f.missing {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if f.detailBody != "" {
				_, _ = w.Write([]byte(f.detailBody))
				return
			}
			if f.detailID != "" {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]string{"id": f.detailID}})
				return
			}
			fixture(t, w, "detail-66518.json")
		case strings.Contains(r.URL.Path, "/tree/"):
			if f.treeStatus != 0 {
				w.WriteHeader(f.treeStatus)
				return
			}
			if f.treeBody != "" {
				_, _ = w.Write([]byte(f.treeBody))
			} else {
				fixture(t, w, "tree-66518.json")
			}
		case strings.HasSuffix(r.URL.Path, "/diagram"):
			if f.diagramStatus != 0 {
				w.WriteHeader(f.diagramStatus)
				return
			}
			fixture(t, w, "diagram-66518.json")
		case strings.HasSuffix(r.URL.Path, "/files"):
			if f.filesStatus != 0 {
				w.WriteHeader(f.filesStatus)
				return
			}
			for _, entry := range f.files {
				if _, listed := entry["size"]; !listed {
					size := int64(-1)
					path, _ := entry["fullPath"].(string)
					if body, ok := f.bodies[path]; ok {
						size = int64(len(body))
					}
					entry["size"] = size
				}
				if entry["presignedUrl"] != "" {
					entry["presignedUrl"] = "http://" + r.Host + "/attachment/" + entry["fullPath"].(string)
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": f.files})
		case strings.HasPrefix(r.URL.Path, "/attachment/"):
			if r.Header.Get("Range") == "bytes=0-0" {
				body, ok := f.bodies[strings.TrimPrefix(r.URL.Path, "/attachment/")]
				if !ok {
					w.WriteHeader(404)
					return
				}
				w.Header().Set("ETag", fmt.Sprintf(`"%x"`, md5.Sum([]byte(body))))
				w.WriteHeader(206)
				if len(body) > 0 {
					_, _ = w.Write([]byte(body[:1]))
				}
				return
			}
			f.downloads.Add(1)
			if f.downloadStarted != nil {
				f.downloadStarted <- struct{}{}
				<-f.downloadRelease
			}
			if f.downloadStatus != 0 {
				w.WriteHeader(f.downloadStatus)
				return
			}
			if status := f.downloadStatuses[strings.TrimPrefix(r.URL.Path, "/attachment/")]; status != 0 {
				w.WriteHeader(status)
				return
			}
			body, ok := f.bodies[strings.TrimPrefix(r.URL.Path, "/attachment/")]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write([]byte(body))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	guard = testwait.Context(t, context.Background())
	return New(testClient(server.URL)), stage.Env{Artifacts: artifact.Store{Root: t.TempDir()}}
}

func TestFetch_DetailFailureSkipsRemainingReads(t *testing.T) {
	f := &fixtureServer{missing: true}
	s, env := setup(t, f)
	out := process(t, s, env)
	if out.State != "gap" || f.requests.Load() != 2 {
		t.Fatalf("state %q, gateway calls %d; want gap and two calls", out.State, f.requests.Load())
	}
}
func fixture(t *testing.T, w http.ResponseWriter, name string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "vbpl", "testdata", name))
	if err != nil {
		t.Error(err)
		return
	}
	_, _ = w.Write(b)
}
func entry(name, path string) map[string]any {
	return map[string]any{"fileName": name, "fullPath": path, "presignedUrl": "https://example.test/attachment/" + path}
}
func process(t *testing.T, s *Stage, env stage.Env) stage.Output {
	t.Helper()
	out, err := s.Process(context.Background(), env, stage.Run{Country: "vn"}, stage.Item{Key: "vn:vbpl:66518"})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func TestFetch_SameContentSameHash(t *testing.T) {
	f := &fixtureServer{files: []map[string]any{entry("a", "a")}, bodies: map[string]string{"a": "one"}}
	s, e := setup(t, f)
	a, b := process(t, s, e), process(t, s, e)
	if a.Artifact.SHA256 != b.Artifact.SHA256 {
		t.Fatal("hash changed")
	}
}
func TestFetch_ChangedFileChangesHash(t *testing.T) {
	f := &fixtureServer{files: []map[string]any{entry("a", "a")}, bodies: map[string]string{"a": "one"}}
	s, e := setup(t, f)
	a := process(t, s, e)
	f.bodies["a"] = "two"
	b := process(t, s, e)
	if a.Artifact.SHA256 == b.Artifact.SHA256 {
		t.Fatal("hash unchanged")
	}
}
func TestFetch_RetryAfterRenameWithChangedContent(t *testing.T) {
	f := &fixtureServer{files: []map[string]any{entry("a", "a")}, bodies: map[string]string{"a": "one"}}
	s, e := setup(t, f)
	a := process(t, s, e)
	f.bodies["a"] = "two"
	b := process(t, s, e)
	if a.Artifact.Path == b.Artifact.Path {
		t.Fatal("same path")
	}
	for _, p := range []string{a.Artifact.Path, b.Artifact.Path} {
		if _, err := artifact.Verify(e.Artifacts.Abs(p)); err != nil {
			t.Fatal(err)
		}
	}
}
func TestFetch_MissingAttachmentIsGap(t *testing.T) {
	f := &fixtureServer{files: []map[string]any{entry("a", "a")}, bodies: map[string]string{}}
	s, e := setup(t, f)
	out := process(t, s, e)
	res, err := s.Resolve(context.Background(), e, stage.Run{}, stage.Item{Key: "vn:vbpl:66518"}, *out.Artifact)
	if err != nil || len(res.Gaps) != 1 || res.Gaps[0] != (stage.Gap{Kind: "missing_attachment", Detail: "a"}) {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestFetch_AttachmentWithoutURLIsMissingNotFailure(t *testing.T) {
	const name = "983 + 984 original.pdf"
	f := &fixtureServer{files: []map[string]any{{"fileName": name, "fullPath": name, "presignedUrl": ""}}}
	s, env := setup(t, f)
	out := process(t, s, env)
	if out.State != "done" || out.Artifact == nil {
		t.Fatalf("output = %+v", out)
	}
	data, err := os.ReadFile(filepath.Join(env.Artifacts.Abs(out.Artifact.Path), "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"missing":["983 + 984 original.pdf"],"too_large":[]}` {
		t.Fatalf("report = %s", data)
	}
	res, err := s.Resolve(context.Background(), env, stage.Run{}, stage.Item{Key: "vn:vbpl:66518"}, *out.Artifact)
	if err != nil || len(res.Gaps) != 1 || res.Gaps[0] != (stage.Gap{Kind: "missing_attachment", Detail: name}) {
		t.Fatalf("resolution = %+v, error = %v", res, err)
	}
}
func TestFetch_FileOverLimitIsGap(t *testing.T) {
	f := &fixtureServer{files: []map[string]any{entry("a", "a")}, bodies: map[string]string{"a": "long"}}
	s, e := setup(t, f)
	s.WithFileLimit(2)
	out := process(t, s, e)
	res, err := s.Resolve(context.Background(), e, stage.Run{}, stage.Item{Key: "vn:vbpl:66518"}, *out.Artifact)
	if err != nil || len(res.Gaps) != 1 || res.Gaps[0].Kind != "file_too_large" {
		t.Fatalf("%+v %v", res, err)
	}
}
func TestFetch_DetailNotFoundIsGap(t *testing.T) {
	s, e := setup(t, &fixtureServer{missing: true})
	out := process(t, s, e)
	if out.Artifact != nil || out.State != "gap" || len(out.Gaps) != 1 || out.Gaps[0] != (stage.Gap{Kind: "not_found", Detail: "66518"}) {
		t.Fatalf("%+v", out)
	}
}

func TestFetch_GatewayStatus(t *testing.T) {
	tests := []struct {
		name      string
		fixture   *fixtureServer
		retryable bool
	}{
		{name: "detail 500", fixture: &fixtureServer{detailStatus: 500}},
		{name: "tree 500", fixture: &fixtureServer{treeStatus: 500}},
		{name: "diagram 500", fixture: &fixtureServer{diagramStatus: 500}},
		{name: "files 500", fixture: &fixtureServer{filesStatus: 500}},
		{name: "detail 429", fixture: &fixtureServer{detailStatus: 429}, retryable: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, env := setup(t, tt.fixture)
			out, err := s.Process(context.Background(), env, stage.Run{}, stage.Item{Key: "vn:vbpl:66518"})
			var retry *stage.RetryableError
			if tt.retryable {
				if !errors.As(err, &retry) || retry.GapKind != "source_unavailable" || retry.Cause.Cause != stage.CauseHTTP429 {
					t.Fatalf("output = %+v, error = %v", out, err)
				}
				return
			}
			if err != nil || out.State != "gap" || len(out.Gaps) != 1 {
				t.Fatalf("output = %+v, error = %v", out, err)
			}
			g := out.Gaps[0]
			if g.Kind != "source_unavailable" || g.Source != "vbpl" || g.Origin != stage.OriginGateway || g.Cause != stage.CauseHTTP5xx || g.HTTPStatus == nil || *g.HTTPStatus != 500 || g.Detail == "" {
				t.Fatalf("output = %+v, error = %v", out, err)
			}
		})
	}
}

func TestFetch_TimeoutIsRetryable(t *testing.T) {
	s, env := setup(t, &fixtureServer{})
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second)) //nolint:forbidigo // deadline behavior under test
	defer cancel()
	out, err := s.Process(ctx, env, stage.Run{}, stage.Item{Key: "vn:vbpl:66518"})
	var retry *stage.RetryableError
	if !errors.As(err, &retry) || retry.GapKind != "" || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("output = %+v, error = %v", out, err)
	}
}
func TestFetch_ResponseOverLimitIsGap(t *testing.T) {
	s, e := setup(t, &fixtureServer{oversized: true})
	out := process(t, s, e)
	if out.Artifact != nil || out.State != "gap" || len(out.Gaps) != 1 || out.Gaps[0].Kind != "response_too_large" {
		t.Fatalf("%+v", out)
	}
}
func TestFetch_HostileFileNames(t *testing.T) {
	f := &fixtureServer{files: []map[string]any{entry("../../x", "a"), entry("same", "b"), entry("same", "c"), entry("é", "d"), entry("e\u0301", "e")}, bodies: map[string]string{"a": "a", "b": "b", "c": "c", "d": "d", "e": "e"}}
	s, e := setup(t, f)
	out := process(t, s, e)
	b, err := os.ReadFile(filepath.Join(e.Artifacts.Abs(out.Artifact.Path), "files.json"))
	if err != nil {
		t.Fatal(err)
	}
	var files []file
	if err = json.Unmarshal(b, &files); err != nil || len(files) != 5 {
		t.Fatalf("%s %v", b, err)
	}
	for _, item := range files {
		if _, err = os.Stat(filepath.Join(e.Artifacts.Abs(out.Artifact.Path), "files", item.SHA256)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = artifact.Verify(e.Artifacts.Abs(out.Artifact.Path)); err != nil {
		t.Fatal(err)
	}
}

func cacheFixture(t *testing.T, contents string) *filecache.Cache {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "files"), 0700); err != nil {
		t.Fatal(err)
	}
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte("one")))
	index := fmt.Sprintf("vbpl_id\tname\tsize\tsha256\tformat\tcollected_at\n66518\ta\t3\t%s\ttxt\t2026-04-15T00:00:00Z\n", hash)
	if err := os.WriteFile(filepath.Join(dir, "index.tsv"), []byte(index), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "files", hash+".txt"), []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := filecache.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
func TestFetch_UsesVerifiedCacheHit(t *testing.T) {
	e := entry("a", "a")
	e["size"] = 3
	e["updatedAt"] = "2026-04-14 14:41:19"
	f := &fixtureServer{files: []map[string]any{e}, bodies: map[string]string{"a": "one"}}
	s, env := setup(t, f)
	gateway := process(t, s, env)
	f.downloads.Store(0)
	s.WithCache(cacheFixture(t, "one"))
	cached := process(t, s, env)
	if f.downloads.Load() != 0 {
		t.Fatal("cache hit downloaded attachment")
	}
	if cached.Artifact.SHA256 != gateway.Artifact.SHA256 {
		t.Fatal("cache changed bundle hash")
	}
}
func TestFetch_EmptyURLIsMissingWithCacheHit(t *testing.T) {
	e := entry("a", "a")
	e["presignedUrl"] = ""
	e["size"] = 3
	e["updatedAt"] = "2026-04-14 14:41:19"
	s, env := setup(t, &fixtureServer{files: []map[string]any{e}})
	s.WithCache(cacheFixture(t, "one"))
	out := process(t, s, env)
	res, err := s.Resolve(context.Background(), env, stage.Run{}, stage.Item{Key: "vn:vbpl:66518"}, *out.Artifact)
	if err != nil || len(res.Gaps) != 1 || res.Gaps[0] != (stage.Gap{Kind: "missing_attachment", Detail: "a"}) {
		t.Fatalf("resolution = %+v, error = %v", res, err)
	}
}
func TestFetch_CacheChecksumMismatchDownloads(t *testing.T) {
	e := entry("a", "a")
	e["size"] = 3
	e["updatedAt"] = "2026-04-14 14:41:19"
	f := &fixtureServer{files: []map[string]any{e}, bodies: map[string]string{"a": "one"}}
	s, env := setup(t, f)
	s.WithCache(cacheFixture(t, "bad"))
	out := process(t, s, env)
	if f.downloads.Load() != 1 || out.State != "done" {
		t.Fatalf("downloads = %d, state = %s", f.downloads.Load(), out.State)
	}
}

func TestFetch_DoesNotDecodeTree(t *testing.T) {
	s, env := setup(t, &fixtureServer{treeBody: `{"unexpected":1}`})
	out := process(t, s, env)
	if out.State != "done" || out.Artifact == nil {
		t.Fatalf("output = %+v", out)
	}
	data, err := os.ReadFile(filepath.Join(env.Artifacts.Abs(out.Artifact.Path), "tree.json"))
	if err != nil || string(data) != `{"unexpected":1}` {
		t.Fatalf("tree = %q, error = %v", data, err)
	}
}

func TestFetch_NonJSONTreeIsGap(t *testing.T) {
	s, env := setup(t, &fixtureServer{treeBody: "not valid JSON"})
	out, err := s.Process(context.Background(), env, stage.Run{Country: "vn"}, stage.Item{Key: "vn:vbpl:66518"})
	if err != nil || out.State != "gap" || len(out.Gaps) != 1 || out.Gaps[0].Cause != stage.CauseNonJSON200 {
		t.Fatalf("%+v %v", out, err)
	}
}

func TestFetch_Gateway5xxCarriesCause(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) }))
	defer server.Close()
	s := New(testClient(server.URL))
	out, err := s.Process(context.Background(), stage.Env{}, stage.Run{Country: "vn"}, stage.Item{Key: "vn:vbpl:66518"})
	if err != nil || out.Artifact != nil || out.State != "gap" || len(out.Gaps) != 1 {
		t.Fatalf("output = %+v, error = %#v", out, err)
	}
	g := out.Gaps[0]
	if g.Kind != "source_unavailable" || g.Source != "vbpl" || g.Origin != stage.OriginGateway || g.Cause != stage.CauseHTTP5xx || g.Endpoint != "doc/detail" || g.HTTPStatus == nil || *g.HTTPStatus != 500 {
		t.Fatalf("output = %+v, error = %#v", out, err)
	}
}

func TestFetch_APIErrorMappings(t *testing.T) {
	for _, tc := range []struct {
		name      string
		err       error
		origin    stage.Origin
		cause     stage.Cause
		endpoint  string
		status    int32
		hasStatus bool
	}{

		{"status 429", &vbpl.StatusError{Code: 429, Endpoint: "doc/files"}, stage.OriginGateway, stage.CauseHTTP429, "doc/files", 429, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := apiError(tc.err, "1", true)
			var retry *stage.RetryableError
			if !errors.As(err, &retry) || retry.GapKind != "source_unavailable" || retry.Cause.Source != "vbpl" || retry.Cause.Origin != tc.origin || retry.Cause.Cause != tc.cause || retry.Cause.Endpoint != tc.endpoint || (retry.Cause.HTTPStatus != nil) != tc.hasStatus || (tc.hasStatus && *retry.Cause.HTTPStatus != tc.status) {
				t.Fatalf("retry = %+v, error = %v", retry, err)
			}
		})
	}
	out, err := apiError(&vbpl.StatusError{Code: 503, Endpoint: "doc/detail"}, "1", true)
	if err != nil || out.State != "gap" || len(out.Gaps) != 1 || out.Gaps[0].Cause != stage.CauseHTTP5xx || out.Gaps[0].Endpoint != "doc/detail" || out.Gaps[0].HTTPStatus == nil || *out.Gaps[0].HTTPStatus != 503 {
		t.Fatalf("status 503 output = %+v, error = %v", out, err)
	}
	_, err = apiError(fmt.Errorf("pause: %w", sourcegate.ErrSourcePaused), "1", true)
	var retry *stage.RetryableError
	if !errors.As(err, &retry) || !errors.Is(err, sourcegate.ErrSourcePaused) || retry.GapKind != "" {
		t.Fatalf("paused error = %v", err)
	}
}

func TestFetch_DetailIDMismatchIsGap(t *testing.T) {
	s, env := setup(t, &fixtureServer{detailID: "other"})
	out := process(t, s, env)
	if out.Artifact != nil || out.State != "gap" || len(out.Gaps) != 1 || out.Gaps[0].Kind != "detail_id_mismatch" || !strings.Contains(out.Gaps[0].Detail, "66518") || !strings.Contains(out.Gaps[0].Detail, "other") {
		t.Fatalf("output = %+v", out)
	}
}

func TestFetch_TransientDownloadErrorIsMissing(t *testing.T) {
	s, env := setup(t, &fixtureServer{files: []map[string]any{entry("a", "a")}, downloadStatus: 500})
	out := process(t, s, env)
	res, err := s.Resolve(context.Background(), env, stage.Run{}, stage.Item{Key: "vn:vbpl:66518"}, *out.Artifact)
	if err != nil || len(res.Gaps) != 1 || res.Gaps[0] != (stage.Gap{Kind: "missing_attachment", Detail: "a"}) {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestFetch_ParallelRequestsPreserveBundle(t *testing.T) {
	f := &fixtureServer{files: []map[string]any{entry("b", "b"), entry("a", "a")}, bodies: map[string]string{"a": "one", "b": "two"}}
	s, env := setup(t, f)
	ctx := context.Background()
	detail, _, err := s.client.Detail(ctx, "66518")
	if err != nil {
		t.Fatal(err)
	}
	detail, err = removeViewCount(detail)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := s.client.RawTree(ctx, "66518")
	if err != nil {
		t.Fatal(err)
	}
	diagram, err := s.client.Diagram(ctx, "66518")
	if err != nil {
		t.Fatal(err)
	}
	files, err := s.client.Files(ctx, "66518")
	if err != nil {
		t.Fatal(err)
	}
	before, err := env.Artifacts.PublishContent(ctx, s.Name(), s.Recipe(stage.Snapshot{}), func(dir string) error { return s.writeBundle(ctx, dir, "66518", detail, tree, diagram, files) })
	if err != nil {
		t.Fatal(err)
	}
	f.released = make(chan struct{})
	f.barrier = 2
	after := process(t, s, env)
	if f.timedOut.Load() {
		t.Error("the initial gateway calls did not run concurrently")
	}
	if before.SHA256 != after.Artifact.SHA256 {
		t.Errorf("bundle changed: %s != %s", before.SHA256, after.Artifact.SHA256)
	}
	bundle := env.Artifacts.Abs(after.Artifact.Path)
	one := fmt.Sprintf("%x", sha256.Sum256([]byte("one")))
	two := fmt.Sprintf("%x", sha256.Sum256([]byte("two")))
	want := map[string]string{
		"files.json":   fmt.Sprintf(`[{"name":"a","sha256":"%s","size":3},{"name":"b","sha256":"%s","size":3}]`, one, two),
		"report.json":  `{"missing":[],"too_large":[]}`,
		"files/" + one: "one", "files/" + two: "two",
	}
	for _, name := range []string{"detail", "tree", "diagram"} {
		data, readErr := os.ReadFile(filepath.Join("..", "..", "vbpl", "testdata", name+"-66518.json"))
		if readErr != nil {
			t.Fatal(readErr)
		}
		if name == "detail" {
			data = detail
		}
		want[name+".json"] = string(data)
	}
	for name, expected := range want {
		data, readErr := os.ReadFile(filepath.Join(bundle, name))
		if readErr != nil || string(data) != expected {
			t.Errorf("bundle file %s differs, error = %v", name, readErr)
		}
	}
}

func TestFetch_DiagramErrorSkipsTree(t *testing.T) {
	f := &fixtureServer{treeStatus: http.StatusNotFound, diagramStatus: http.StatusInternalServerError}
	s, env := setup(t, f)
	out, err := s.Process(context.Background(), env, stage.Run{}, stage.Item{Key: "vn:vbpl:66518"})
	if err != nil || out.State != "gap" || len(out.Gaps) != 1 || out.Gaps[0].Kind != "source_unavailable" {
		t.Fatalf("output = %+v, error = %v", out, err)
	}
}

func TestFetch_AttachmentsDownloadConcurrently(t *testing.T) {
	f := &fixtureServer{files: []map[string]any{entry("a", "a"), entry("b", "b")}, bodies: map[string]string{"a": "one", "b": "two"}, downloadStarted: make(chan struct{}, 2), downloadRelease: make(chan struct{})}
	s, env := setup(t, f)
	done := make(chan error, 1)
	go func() {
		_, err := s.Process(context.Background(), env, stage.Run{}, stage.Item{Key: "vn:vbpl:66518"})
		done <- err
	}()
	var release sync.Once
	stop := func() { release.Do(func() { close(f.downloadRelease) }) }
	defer stop()
	guard := testwait.Context(t, context.Background())
	for i := 0; i < 2; i++ {
		select {
		case <-f.downloadStarted:
		case err := <-done:
			t.Fatalf("fetch ended before both downloads started: %v", err)
		case <-guard.Done():
			t.Fatal("both downloads did not start")
		}
	}
	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-guard.Done():
		t.Fatal("fetch did not finish")
	}
}
