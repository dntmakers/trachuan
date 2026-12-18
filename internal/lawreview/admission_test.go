package lawreview

import (
	"context"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/builderurl"
	"github.com/jackc/pgx/v5"
)

func canonicalFixture(t *testing.T, raw string) string {
	t.Helper()
	canonical, err := builderurl.Canonical(raw)
	if err != nil {
		t.Fatal(err)
	}
	return canonical
}

func TestLocalBuilderConfig_AcceptsUnixSocket(t *testing.T) {
	endpoint, err := localBuilderConfig(context.Background(), canonicalFixture(t, "postgres://corpus_builder:secret@/postgres?host=/var/run/postgresql&port=5432&sslmode=disable"))
	if err != nil {
		t.Fatal(err)
	}
	if endpoint.config.Host != "/var/run/postgresql" || endpoint.originalHost != "/var/run/postgresql" {
		t.Fatalf("socket not pinned: %+v", endpoint)
	}
}

func TestLocalBuilderConfig_PinsResolvedLoopback(t *testing.T) {
	endpoint, err := localBuilderConfig(context.Background(), canonicalFixture(t, "postgres://corpus_builder:secret@localhost:5432/postgres?sslmode=disable"))
	if err != nil {
		t.Fatal(err)
	}
	if endpoint.config.RuntimeParams["search_path"] != "pg_catalog" {
		t.Fatalf("search_path not pinned: %q", endpoint.config.RuntimeParams["search_path"])
	}
	if endpoint.config.Host != "127.0.0.1" && endpoint.config.Host != "::1" {
		t.Fatalf("un-pinned host %q", endpoint.config.Host)
	}
	if endpoint.originalHost != "localhost" {
		t.Fatalf("original host %q", endpoint.originalHost)
	}
	for _, fallback := range endpoint.config.Fallbacks {
		if fallback.Host != endpoint.config.Host {
			t.Fatalf("unpinned fallback %q", fallback.Host)
		}
	}
}

func TestLocalBuilderConfig_RejectsRemoteCandidates(t *testing.T) {
	for _, raw := range []string{
		canonicalFixture(t, "postgres://corpus_builder:secret@192.0.2.25:5432/postgres?sslmode=disable"),
		"postgres://corpus_builder@127.0.0.1,192.0.2.25/postgres?sslmode=disable",
	} {
		if _, err := pgx.ParseConfig(raw); err != nil {
			t.Fatalf("test URL rejected by pgx: %v", err)
		}
		if _, err := localBuilderConfig(context.Background(), raw); err == nil {
			t.Errorf("remote candidate accepted: %s", raw)
		}
	}
}

func TestNewConfig_UsesProductionBuilderRole(t *testing.T) {
	if got := NewConfig("url", "template", "restore"); got.BuilderRole != "corpus_builder" {
		t.Fatalf("builder role = %q", got.BuilderRole)
	}
}

func TestBuilderRole_RejectsIncorrectAttributes(t *testing.T) {
	good := builderRole{session: "corpus_builder", current: "corpus_builder", login: true, createdb: true}
	if !good.valid("corpus_builder") {
		t.Fatal("valid role rejected")
	}
	for _, role := range []builderRole{
		{session: "other", current: "corpus_builder", login: true, createdb: true},
		{session: "corpus_builder", current: "other", login: true, createdb: true},
		{session: "corpus_builder", current: "corpus_builder", createdb: true},
		{session: "corpus_builder", current: "corpus_builder", login: true},
		{session: "corpus_builder", current: "corpus_builder", login: true, createdb: true, superuser: true},
		{session: "corpus_builder", current: "corpus_builder", login: true, createdb: true, createrole: true},
	} {
		if role.valid("corpus_builder") {
			t.Errorf("invalid role accepted: %+v", role)
		}
	}
}

func TestFreeze_RejectsInadmissibleRecipeBeforeIO(t *testing.T) {
	valid := []byte(`{"value":1}`)
	bad := []byte(`{"value":1.` + strings.Repeat("0", 400) + `}`)
	r := Release{Country: "vn", Rel: "20990101", ManifestSHA256: strings.Repeat("a", 64), DumpSHA256: strings.Repeat("b", 64), DumpPath: "/not-present", DumpSize: 1, SchemaVersion: 9, DumpObject: "vn/20990101/corpus.dump", Extensions: map[string]string{"vector": "1", "ltree": "1"}, Recipes: Recipes{Dense: bad, Chunk: valid, Lexical: valid, Retrieval: valid}}
	_, err := Freeze(context.Background(), r, nil, Config{BuilderURL: "postgres://invalid", BuilderRole: "builder", Template: "template", PgRestore: "invalid"})
	if err == nil || !strings.Contains(err.Error(), "invalid verified release recipes") {
		t.Fatalf("inexact recipe was not rejected before IO: %v", err)
	}
}

func TestFreeze_RejectsSchemaEightBeforeIO(t *testing.T) {
	r := Release{Country: "vn", Rel: "20990101", ManifestSHA256: strings.Repeat("a", 64), DumpSHA256: strings.Repeat("b", 64), DumpPath: "/not-present", DumpSize: 1, SchemaVersion: 8, DumpObject: "vn/20990101/corpus.dump", Extensions: map[string]string{"vector": "1", "ltree": "1"}}
	_, err := Freeze(context.Background(), r, nil, Config{BuilderURL: "postgres://invalid", Template: "template", PgRestore: "invalid"})
	if err == nil || !strings.Contains(err.Error(), "schema") {
		t.Fatalf("schema 8 not rejected first: %v", err)
	}
}
