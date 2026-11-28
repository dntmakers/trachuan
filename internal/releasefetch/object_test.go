package releasefetch

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func TestObjectClient_RejectsUnsafeETagBeforeGet(t *testing.T) {
	for _, tag := range []string{"file:///private/data", `W/"weak"`, "unquoted"} {
		t.Run(tag, func(t *testing.T) {
			raw, err := json.Marshal(map[string]any{"ContentLength": 4, "ETag": tag})
			if err != nil {
				t.Fatal(err)
			}
			run := func(_ context.Context, _ string, args []string, _ []string, out io.Writer) error {
				if len(args) == 1 {
					_, _ = io.WriteString(out, "aws-cli/2.40.0 test\n")
				} else {
					_, _ = out.Write(raw)
				}
				return nil
			}
			called := false
			client := objectClient{aws: transport{path: "/tool", kind: "aws", check: func(string) error { return nil }, run: run}, get: func(context.Context, transport, []string, io.Writer, int64, string) ([]byte, error) {
				called = true
				return nil, nil
			}}
			if err = client.fetch(context.Background(), "key", 4, strings.Repeat("a", 64), &bytes.Buffer{}); err == nil || called {
				t.Fatal("unsafe ETag reached GET")
			}
		})
	}
}

func TestObjectMetadata_RejectsUnsafeETags(t *testing.T) {
	for _, tag := range []string{"file:///private/data", "W/\"abc\"", "unquoted", "\"bad\nvalue\"", "\"bad\x7fvalue\"", "\"bad\"value\"", "\"" + strings.Repeat("a", 1023) + "\""} {
		head, err := json.Marshal(map[string]any{"ContentLength": 4, "ETag": tag})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = parseHead(head, 4); err == nil {
			t.Fatalf("accepted unsafe ETag %q", tag)
		}
	}
	for _, tag := range []string{`""`, `"abc"`, `"file:///private/data"`, `"!#~"`} {
		head, err := json.Marshal(map[string]any{"ContentLength": 4, "ETag": tag})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = parseHead(head, 4); err != nil {
			t.Fatalf("rejected valid ETag %q: %v", tag, err)
		}
	}
}

func TestObjectClient_StopsBeforeGetOnHeadMismatch(t *testing.T) {
	run := func(_ context.Context, _ string, args []string, _ []string, out io.Writer) error {
		if len(args) == 1 {
			_, _ = io.WriteString(out, "aws-cli/2.40.0 test\n")
		} else {
			_, _ = io.WriteString(out, `{"ContentLength":5,"ETag":"etag"}`)
		}
		return nil
	}
	called := false
	client := objectClient{aws: transport{path: "/tool", kind: "aws", check: func(string) error { return nil }, run: run}, get: func(context.Context, transport, []string, io.Writer, int64, string) ([]byte, error) {
		called = true
		return nil, nil
	}}
	if err := client.fetch(context.Background(), "key", 4, strings.Repeat("a", 64), &bytes.Buffer{}); err == nil || called {
		t.Fatal("HEAD mismatch reached GET")
	}
}

func TestObjectClient_BindsRangeAndETag(t *testing.T) {
	run := func(_ context.Context, _ string, args []string, _ []string, out io.Writer) error {
		if len(args) == 1 {
			_, _ = io.WriteString(out, "aws-cli/2.40.0 test\n")
		} else {
			_, _ = io.WriteString(out, `{"ContentLength":4,"ETag":"\"etag\""}`)
		}
		return nil
	}
	getCalled := false
	client := objectClient{aws: transport{path: "/tool", kind: "aws", check: func(string) error { return nil }, run: run}, bucket: "bucket", endpoint: "https://example.invalid", get: func(_ context.Context, _ transport, args []string, out io.Writer, size int64, digest string) ([]byte, error) {
		getCalled = true
		text := strings.Join(args, " ")
		if !strings.Contains(text, `--range bytes=0-3 --if-match "etag"`) || size != 4 {
			t.Fatal("incorrect conditional range")
		}
		_, _ = io.WriteString(out, "dump")
		return []byte(`{"ContentRange":"bytes 0-3/4","ETag":"\"etag\""}`), nil
	}}
	var dst bytes.Buffer
	if err := client.fetch(context.Background(), "vn/20990101/corpus.dump", 4, strings.Repeat("a", 64), &dst); err != nil || !getCalled {
		t.Fatalf("get failed: %v", err)
	}
}

func TestObjectMetadata_EnforcesHeadAndRange(t *testing.T) {
	head := []byte(`{"ContentLength":4,"ETag":"\"abc\""}`)
	etag, err := parseHead(head, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err = checkResponse([]byte(`{"ContentRange":"bytes 0-3/4","ETag":"\"abc\""}`), 4, etag); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`{"ContentLength":5,"ETag":"\"abc\""}`, `{"ContentLength":4}`, `{"ContentLength":4,"ETag":""}`} {
		if _, err = parseHead([]byte(bad), 4); err == nil {
			t.Fatal("accepted invalid HEAD")
		}
	}
	for _, bad := range []string{`{"ContentRange":"bytes 0-3/5","ETag":"\"abc\""}`, `{"ContentRange":"bytes 0-3/4","ETag":"\"changed\""}`, `{}`} {
		if checkResponse([]byte(bad), 4, etag) == nil {
			t.Fatal("accepted invalid range response")
		}
	}
}
