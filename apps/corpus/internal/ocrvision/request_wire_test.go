package ocrvision

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/oauth2"
)

func TestRequestWire_Golden(t *testing.T) {
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		headers := r.Header.Clone()
		headers.Del("Authorization")
		want := http.Header{"Content-Type": {"application/json"}, "X-Goog-User-Project": {"private-project"}}
		if !reflect.DeepEqual(headers, want) {
			t.Fatalf("unexpected non-secret headers: %v", headers)
		}
		if r.Method != "POST" || r.URL.String() != "https://vision.googleapis.com/v1/images:annotate" {
			t.Fatal("unexpected Vision request metadata")
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != "dd4ba5333f1ab8273c6eaadf6663559ae66b5d2e0df91b4ee8972a469677f0e1" {
			t.Fatal("Vision request bytes changed")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"responses":[{}]}`)), Header: http.Header{}, Request: r}, nil
	})
	c := NewClient(Config{Project: "private-project", TokenSource: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "synthetic"}), HTTP: &http.Client{Transport: transport}, Wait: func(context.Context) error { return nil }})
	if _, err := c.recognize(context.Background(), []byte("invented page"), newBudget(1)); err != nil {
		t.Fatal(err)
	}
}
