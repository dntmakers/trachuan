package lawreview

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/pgrestore"
	"github.com/jackc/pgx/v5"
)

func TestRestoreDump_RejectsRowSecurityTOC(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dump")
	if err := os.WriteFile(path, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, "restore-called")
	script := filepath.Join(dir, "pg_restore")
	body := fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = -l ]; then printf '1; 0 0 EXTENSION - vector\\n2; 0 0 EXTENSION - ltree\\n3; 0 0 ROW SECURITY public document builder\\n'; else touch %q; fi\n", marker)
	if err := os.WriteFile(script, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.ParseConfig("postgres://builder@127.0.0.1/postgres?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	err = restoreDump(context.Background(), Config{BuilderURL: conn.ConnString(), PgRestore: script}, conn, "127.0.0.1", "lawreview_test", path, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", 3, map[string]string{"vector": "1", "ltree": "1"}, nil)
	if err == nil || !strings.Contains(err.Error(), "unsafe dump TOC object") {
		t.Fatalf("ROW SECURITY not refused: %v", err)
	}
	if _, err = os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("restore invoked: %v", err)
	}
}

func TestRestoreDump_RejectsCopyChangeDuringRestore(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dump")
	if err := os.WriteFile(path, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "pg_restore")
	body := "#!/bin/sh\nif [ \"$1\" = -l ]; then printf '1; 0 0 EXTENSION - vector\\n2; 0 0 EXTENSION - ltree\\n'; else for last do :; done; printf x >> \"$last\"; fi\n"
	if err := os.WriteFile(script, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.ParseConfig("postgres://builder@127.0.0.1/postgres?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	err = restoreDump(context.Background(), Config{BuilderURL: conn.ConnString(), PgRestore: script}, conn, "127.0.0.1", "lawreview_test", path, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", 3, map[string]string{"vector": "1", "ltree": "1"}, nil)
	if err == nil || !strings.Contains(err.Error(), "verify dump after restore") {
		t.Fatalf("dump mutation during restore: %v", err)
	}
}

func TestRestoreDump_RejectsCopyChangeAfterListing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dump")
	if err := os.WriteFile(path, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, "restore-called")
	script := filepath.Join(dir, "pg_restore")
	body := fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = -l ]; then printf x >> \"$2\"; else touch %q; fi\n", marker)
	if err := os.WriteFile(script, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	connection, err := pgx.ParseConfig("postgres://builder@127.0.0.1/postgres?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	err = restoreDump(context.Background(), Config{BuilderURL: connection.ConnString(), PgRestore: script}, connection, "127.0.0.1", "lawreview_test", path, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", 3, map[string]string{"vector": "1", "ltree": "1"}, nil)
	if err == nil || !strings.Contains(err.Error(), "verify dump after listing") {
		t.Fatalf("modified private dump: %v", err)
	}
	if _, err = os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("restore command was invoked: %v", err)
	}
}

func TestRestoreDump_UsesPrivateCopyForBothCommands(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	if err := os.WriteFile(source, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	path, clean, err := pgrestore.CopyVerified(source, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", 3)
	if err != nil {
		t.Fatal(err)
	}
	defer clean()
	seen := filepath.Join(dir, "seen")
	script := filepath.Join(dir, "pg_restore")
	body := fmt.Sprintf("#!/bin/sh\n[ \"$PGHOSTADDR\" = 127.0.0.1 ] || exit 1\nif [ \"$1\" = -l ]; then\n printf '%%s' \"$2\" > %q\n printf '1; 0 0 EXTENSION - vector\\n2; 0 0 EXTENSION - ltree\\n'\n printf bad > %q\nelse\n for last do :; done\n [ \"$last\" = \"$(cat %q)\" ] || exit 1\n [ \"$(cat \"$last\")\" = abc ] || exit 1\nfi\n", seen, source, seen)
	if err = os.WriteFile(script, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	connection, err := pgx.ParseConfig("postgres://builder@127.0.0.1/postgres?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	if err = restoreDump(context.Background(), Config{BuilderURL: connection.ConnString(), PgRestore: script}, connection, "127.0.0.1", "lawreview_test", path, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", 3, map[string]string{"vector": "1", "ltree": "1"}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreDump_SetsChildTMPDIRFromConfig(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	parentTmp := filepath.Join(base, "parent-tmp")
	childTmp := filepath.Join(base, "child-tmp")
	for _, dir := range []string{parentTmp, childTmp} {
		if err = os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMPDIR", parentTmp)

	path := filepath.Join(base, "dump")
	if err = os.WriteFile(path, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	listSeen := filepath.Join(base, "list-tmpdir")
	restoreSeen := filepath.Join(base, "restore-tmpdir")
	script := filepath.Join(base, "pg_restore")
	body := fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = -l ]; then\n printf '%%s' \"$TMPDIR\" > %q\n printf '1; 0 0 EXTENSION - vector\\n2; 0 0 EXTENSION - ltree\\n'\nelse\n cat >/dev/null\n printf '%%s' \"$TMPDIR\" > %q\nfi\n", listSeen, restoreSeen)
	if err = os.WriteFile(script, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.ParseConfig("postgres://builder@127.0.0.1/postgres?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{BuilderURL: conn.ConnString(), PgRestore: script, TempDir: childTmp}
	if err = restoreDump(context.Background(), cfg, conn, "127.0.0.1", "lawreview_test", path, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", 3, map[string]string{"vector": "1", "ltree": "1"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{listSeen, restoreSeen} {
		got, readErr := os.ReadFile(file)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if string(got) != childTmp {
			t.Fatalf("%s = %q, want %q", filepath.Base(file), string(got), childTmp)
		}
	}
	if got := os.Getenv("TMPDIR"); got != parentTmp {
		t.Fatalf("parent TMPDIR changed: got %q, want %q", got, parentTmp)
	}
}
