package ocrvision

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"testing"
)

func TestRequestWire_Golden(t *testing.T) {
	c := fakeClient(t, func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		headers := r.Header.Clone()
		headers.Del("Authorization")
		want := http.Header{"Accept-Encoding": {"gzip"}, "Content-Length": {"172"}, "Content-Type": {"application/json"}, "User-Agent": {"Go-http-client/1.1"}, "X-Goog-User-Project": {"private-project"}}
		if !reflect.DeepEqual(headers, want) {
			t.Fatalf("unexpected non-secret headers: %v", headers)
		}
		if r.Method != "POST" || r.URL.Path != "/v1/images:annotate" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("X-Goog-User-Project") != "private-project" {
			t.Fatal("unexpected Vision request metadata")
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != "dd4ba5333f1ab8273c6eaadf6663559ae66b5d2e0df91b4ee8972a469677f0e1" {
			t.Fatal("Vision request bytes changed")
		}
		_, _ = fmt.Fprint(w, `{"responses":[{}]}`)
	})
	if _, err := c.recognize(context.Background(), []byte("invented page"), newBudget(1)); err != nil {
		t.Fatal(err)
	}
}
