package app

import (
	"bytes"
	"context"
	"strconv"
	"testing"

	"danny.vn/trachuan/internal/corpusdb/frameworks"
)

func TestFrameworksSchema_PrintsOnlyVersionedSQL(t *testing.T) {
	t.Setenv("SERVER_DATABASE_URL", "")
	var out bytes.Buffer
	for _, version := range frameworks.SupportedSchemaVersions() {
		out.Reset()
		if err := run(context.Background(), []string{"frameworks-schema", "--version", strconv.Itoa(version)}, &out, &out); err != nil {
			t.Fatal(err)
		}
		want, err := frameworks.ExecutableSQL(version)
		if err != nil || out.String() != want {
			t.Fatalf("output for version %d differs from executable SQL", version)
		}
	}
	for _, args := range [][]string{{}, {"--version", "0"}, {"--version", "3"}, {"--version", "x"}, {"--version", "1", "extra"}} {
		out.Reset()
		if err := run(context.Background(), append([]string{"frameworks-schema"}, args...), &out, &out); err == nil || out.Len() != 0 {
			t.Fatalf("accepted args %v", args)
		}
	}
}
