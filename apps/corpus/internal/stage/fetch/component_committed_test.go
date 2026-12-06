package fetch

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

type committedFixture struct {
	runID  int64
	key    string
	values []any
}

func (f committedFixture) QueryRow(_ context.Context, _ string, args ...any) pgx.Row {
	if args[0] != f.runID || args[1] != f.key {
		return committedRow{err: errors.New("item missing")}
	}
	return committedRow{values: f.values}
}

type committedRow struct {
	values []any
	err    error
}

func (r committedRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	for i := range dest {
		*(dest[i].(*string)) = r.values[i].(string)
	}
	return nil
}

func TestCommittedExtractAuthority(t *testing.T) {
	hash := strings.Repeat("a", 64)
	values := []any{"done", "extract", "vn:vbpl:1", hash, hash, "extract", "vn:vbpl:1", hash, hash, "extract/path", hash}
	for _, tc := range []struct {
		name   string
		run    int64
		key    string
		mutate func([]any)
		valid  bool
	}{
		{"valid", 1, "vn:vbpl:1", nil, true},
		{"cross run", 2, "vn:vbpl:1", nil, false},
		{"missing key", 1, "vn:vbpl:2", nil, false},
		{"pending", 1, "vn:vbpl:1", func(v []any) { v[0] = "pending" }, false},
		{"artifact key", 1, "vn:vbpl:1", func(v []any) { v[6] = "vn:vbpl:2" }, false},
		{"artifact input", 1, "vn:vbpl:1", func(v []any) { v[7] = strings.Repeat("b", 64) }, false},
		{"artifact recipe", 1, "vn:vbpl:1", func(v []any) { v[8] = strings.Repeat("b", 64) }, false},
		{"artifact hash", 1, "vn:vbpl:1", func(v []any) { v[10] = strings.Repeat("b", 64) }, false},
		{"missing artifact", 1, "vn:vbpl:1", func(v []any) { v[5] = "" }, false},
		{"wrong artifact stage", 1, "vn:vbpl:1", func(v []any) { v[5] = "fetch" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := append([]any(nil), values...)
			if tc.mutate != nil {
				tc.mutate(v)
			}
			_, err := committedExtractAuthority(context.Background(), committedFixture{1, "vn:vbpl:1", v}, tc.run, tc.key, hash, hash)
			if (err == nil) != tc.valid {
				t.Fatalf("err=%v", err)
			}
		})
	}
}
