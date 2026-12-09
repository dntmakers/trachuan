//go:build integration

package cli

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/ocrstore"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	fakeBatchID       = "msgbatch_synthetic"
	checkAnswer       = `{"same_document":true,"pages":1,"items":[]}`
	defaultChecker    = "claude-sonnet-5-5/medium/ocr-check-2"
	invocationLockKey = int64(-8039503068947233327)
)

type fakeProvider struct {
	mu        sync.Mutex
	server    *httptest.Server
	calls     []string
	hook      func(string) error
	failures  []error
	ended     bool
	customIDs []string
	listed    time.Time
}

func newFakeProvider(t *testing.T) *fakeProvider {
	t.Helper()
	f := &fakeProvider{}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	t.Setenv("ANTHROPIC_API_KEY", "fake-key-never-sent")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "")
	t.Setenv("ANTHROPIC_CUSTOM_HEADERS", "")
	t.Setenv("ANTHROPIC_BASE_URL", f.server.URL)
	return f
}

func (f *fakeProvider) setHook(hook func(string) error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hook = hook
}

func (f *fakeProvider) set(ended bool, customIDs []string, listed time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ended, f.customIDs, f.listed = ended, customIDs, listed
}

func (f *fakeProvider) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeProvider) hookErrors() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return errors.Join(f.failures...)
}

func (f *fakeProvider) serve(w http.ResponseWriter, r *http.Request) {
	call := r.Method + " " + r.URL.Path
	body, readErr := io.ReadAll(r.Body)
	f.mu.Lock()
	f.calls = append(f.calls, call)
	hook := f.hook
	f.mu.Unlock()
	if hook != nil {
		if err := hook(call); err != nil {
			f.mu.Lock()
			f.failures = append(f.failures, fmt.Errorf("%s: %w", call, err))
			f.mu.Unlock()
		}
	}
	w.Header().Set("Request-Id", "req_synthetic")
	f.mu.Lock()
	ended, ids, listed := f.ended, append([]string(nil), f.customIDs...), f.listed
	f.mu.Unlock()
	switch call {
	case "POST /v1/messages/count_tokens":
		writeProviderJSON(w, `{"input_tokens":100}`)
	case "POST /v1/messages":
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, answerStream())
	case "POST /v1/messages/batches":
		var request struct {
			Requests []struct {
				CustomID string `json:"custom_id"`
			} `json:"requests"`
		}
		if readErr != nil || json.Unmarshal(body, &request) != nil {
			http.Error(w, "unreadable batch request", http.StatusBadRequest)
			return
		}
		ids = nil
		for _, item := range request.Requests {
			ids = append(ids, item.CustomID)
		}
		f.mu.Lock()
		f.customIDs = ids
		f.mu.Unlock()
		writeProviderJSON(w, providerBatch("in_progress", "2099-01-01T00:00:00Z"))
	case "GET /v1/messages/batches/" + fakeBatchID:
		status := "in_progress"
		if ended {
			status = "ended"
		}
		writeProviderJSON(w, providerBatch(status, "2099-01-01T00:00:00Z"))
	case "GET /v1/messages/batches/" + fakeBatchID + "/results":
		w.Header().Set("Content-Type", "application/x-jsonl")
		for _, id := range ids {
			_, _ = fmt.Fprintf(w, `{"custom_id":%q,"result":{"type":"succeeded","message":{"id":"msg_synthetic","type":"message","role":"assistant","model":"claude-sonnet-5-5","content":[{"type":"text","text":%q}],"stop_reason":"end_turn","stop_sequence":null,"usage":{"input_tokens":100,"output_tokens":50}}}}`+"\n", id, checkAnswer)
		}
	case "GET /v1/messages/batches":
		writeProviderJSON(w, fmt.Sprintf(`{"data":[%s],"has_more":false,"first_id":%q,"last_id":%q}`, providerBatch("ended", listed.UTC().Format(time.RFC3339Nano)), fakeBatchID, fakeBatchID))
	default:
		http.Error(w, "unexpected synthetic provider call", http.StatusNotFound)
	}
}

func writeProviderJSON(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, body)
}

func providerBatch(status, created string) string {
	return fmt.Sprintf(`{"id":%q,"type":"message_batch","processing_status":%q,"created_at":%q}`, fakeBatchID, status, created)
}

func answerStream() string {
	text, _ := json.Marshal(checkAnswer)
	return strings.Join([]string{
		`event: message_start`,
		`data: {"type":"message_start","message":{"id":"msg_synthetic","type":"message","role":"assistant","model":"claude-sonnet-5-5","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":100,"output_tokens":0}}}`,
		``,
		`event: content_block_start`,
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		``,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":` + string(text) + `}}`,
		``,
		`event: content_block_stop`,
		`data: {"type":"content_block_stop","index":0}`,
		``,
		`event: message_delta`,
		`data: {"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":50}}`,
		``,
		`event: message_stop`,
		`data: {"type":"message_stop"}`,
		``, ``,
	}, "\n")
}

type checkFixture struct {
	pool     *pgxpool.Pool
	store    string
	entry    store.OcrText
	provider *fakeProvider
}

func newCheckFixture(t *testing.T) checkFixture {
	t.Helper()
	ctx := context.Background()
	env, hashes := visionRunFixture(t)
	source := ocrstore.Open(env.root, env.db)
	if _, err := source.Put(ctx, hashes[0], "vision-ocr/builtin-latest", "banhmi", pgtype.Int4{Int32: 1, Valid: true}, []byte("public OCR text")); err != nil {
		t.Fatal(err)
	}
	entry, err := store.New(env.db).GetOCRText(ctx, store.GetOCRTextParams{PdfSha256: hashes[0], EngineID: "vision-ocr/builtin-latest"})
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	for key, dir := range map[string]string{"CORPUS_SUBMISSIONS_DIR": "submissions", "CORPUS_CHECKPOINT_DIR": "checkpoints"} {
		path := filepath.Join(base, dir)
		if err = os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv(key, path)
	}
	t.Setenv("CORPUS_DATABASE_URL", env.db.Config().ConnString())
	t.Setenv("CORPUS_ARTIFACTS", env.artifacts.Root)
	t.Setenv("CORPUS_OCR_STORE", env.root)
	return checkFixture{pool: env.db, store: env.root, entry: entry, provider: newFakeProvider(t)}
}

func (f checkFixture) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (f checkFixture) captures(t *testing.T) map[string][]byte {
	t.Helper()
	dir := filepath.Join(f.store, "ocr-check-batch-responses")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, entry := range entries {
		data, readErr := os.ReadFile(filepath.Join(dir, entry.Name()))
		if readErr != nil {
			t.Fatal(readErr)
		}
		files[entry.Name()] = data
	}
	return files
}

func invocationLockTaken(ctx context.Context, pool *pgxpool.Pool) (bool, error) {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Release()
	var free bool
	if err = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, invocationLockKey).Scan(&free); err != nil || !free {
		return !free, err
	}
	_, err = conn.Exec(ctx, `SELECT pg_advisory_unlock($1)`, invocationLockKey)
	return false, err
}

func invocationLockPID(ctx context.Context, pool *pgxpool.Pool) (int32, error) {
	var key [8]byte
	signed := invocationLockKey
	binary.BigEndian.PutUint64(key[:], uint64(signed))
	var pid int32
	err := pool.QueryRow(ctx, `SELECT pid FROM pg_catalog.pg_locks WHERE locktype = 'advisory' AND granted AND database = (SELECT oid FROM pg_catalog.pg_database WHERE datname = current_database()) AND classid::bigint = $1 AND objid::bigint = $2 AND objsubid = 1`, int64(binary.BigEndian.Uint32(key[:4])), int64(binary.BigEndian.Uint32(key[4:]))).Scan(&pid)
	return pid, err
}
