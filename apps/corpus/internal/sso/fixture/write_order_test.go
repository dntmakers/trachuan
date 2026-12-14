package fixture

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

type orderStore struct {
	*fakeLedger
	steps   *[]string
	failure error
}

func (s orderStore) Finish(ctx context.Context, id string, c ledger.Completion) error {
	*s.steps = append(*s.steps, "finish")
	if err := s.fakeLedger.Finish(ctx, id, c); err != nil {
		return err
	}
	return s.failure
}

type orderObjects struct {
	*fakeObjects
	steps *[]string
}

func (o orderObjects) Put(ctx context.Context, body []byte) (sgcache.Ref, error) {
	*o.steps = append(*o.steps, "object")
	return o.fakeObjects.Put(ctx, body)
}

type orderManifest struct {
	steps             *[]string
	writeErr, syncErr error
}

func (w orderManifest) Write(data []byte) (int, error) {
	*w.steps = append(*w.steps, "write")
	if w.writeErr != nil {
		return 0, w.writeErr
	}
	return len(data), nil
}
func (w orderManifest) Sync() error { *w.steps = append(*w.steps, "sync"); return w.syncErr }

func TestCapture_WriteOrder(t *testing.T) {
	for _, kind := range []string{"success", "object failure", "ledger failure", "write failure", "sync failure"} {
		t.Run(kind, func(t *testing.T) {
			cfg, fetch, store, gate, objects, _ := configForTest()
			var steps []string
			cfg.Store = orderStore{fakeLedger: store, steps: &steps}
			cfg.Objects = orderObjects{fakeObjects: objects, steps: &steps}
			cfg.Manifest = orderManifest{steps: &steps}
			failure := errors.New("injected failure")
			switch kind {
			case "object failure":
				objects.failure = failure
			case "ledger failure":
				cfg.Store = orderStore{fakeLedger: store, steps: &steps, failure: failure}
			case "write failure":
				cfg.Manifest = orderManifest{steps: &steps, writeErr: failure}
			case "sync failure":
				cfg.Manifest = orderManifest{steps: &steps, syncErr: failure}
			}
			fetch.responses = []transport.Response{{Sent: true, Status: 200, Header: map[string][]string{"Content-Type": {"text/plain"}}, Body: []byte("valid")}}
			_, repeat, _, err := runAttempt(context.Background(), cfg, 1, Candidates()[0], ledger.RouteRobots, 0, nil)
			if repeat || ((kind == "success") != (err == nil)) || (kind != "success" && !errors.Is(err, failure)) {
				t.Fatalf("repeat=%v err=%v", repeat, err)
			}
			want := []string{"object", "finish", "write", "sync"}
			if kind == "ledger failure" {
				want = []string{"object", "finish"}
			}
			if kind == "write failure" {
				want = []string{"object", "finish", "write"}
			}
			if !reflect.DeepEqual(steps, want) {
				t.Fatalf("order %v", steps)
			}
			if kind != "success" && gate.pauses == 0 {
				t.Fatal("failure did not pause admission")
			}
			if len(store.completions) != 1 {
				t.Fatalf("completions %d", len(store.completions))
			}
			if kind == "object failure" && (store.completions[0].Outcome != ledger.OutcomeFailure || !store.completions[0].Paused || gate.pauses == 0) {
				t.Fatalf("completion %+v pauses=%d", store.completions[0], gate.pauses)
			}
		})
	}
	for _, kind := range []string{"object", "ledger", "write", "sync"} {
		t.Run("stop-after-"+kind, func(t *testing.T) {
			cfg, fetch, store, gate, objects, _ := configForTest()
			var steps []string
			failure := errors.New("injected failure")
			cfg.Objects = orderObjects{fakeObjects: objects, steps: &steps}
			cfg.Store = orderStore{fakeLedger: store, steps: &steps}
			cfg.Manifest = orderManifest{steps: &steps}
			switch kind {
			case "object":
				objects.failure = failure
			case "ledger":
				cfg.Store = orderStore{fakeLedger: store, steps: &steps, failure: failure}
			case "write":
				cfg.Manifest = orderManifest{steps: &steps, writeErr: failure}
			case "sync":
				cfg.Manifest = orderManifest{steps: &steps, syncErr: failure}
			}
			fetch.responses = []transport.Response{{Sent: true, Status: 200, Header: map[string][]string{"Content-Type": {"text/plain"}}, Body: []byte("valid")}, {Sent: true, Status: 403}}
			_, err := Capture(context.Background(), cfg)
			if !errors.Is(err, failure) || fetch.calls != 1 || gate.pauses == 0 {
				t.Fatalf("error %v calls %d pauses %d", err, fetch.calls, gate.pauses)
			}
		})
	}
}
