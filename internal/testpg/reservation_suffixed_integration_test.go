//go:build integration

package testpg

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestReleaseSuffixed_StableAndDistinctConcurrent(t *testing.T) {
	first := ReleaseSuffixed(t)
	if !strings.Contains(first, "_") || ReleaseSuffixed(t) != first {
		t.Fatalf("unstable suffixed release %q", first)
	}
	conns := make([]*pgx.Conn, 2)
	for i := range conns {
		conns[i], _ = administrator(t)
	}
	names := make([]string, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i, conn := range conns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			names[i], _, errs[i] = acquireSuffixedReservation(context.Background(), conn, "same-seed")
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if names[0] == names[1] || !strings.Contains(names[0], "_") || !strings.Contains(names[1], "_") {
		t.Fatalf("reservations %v", names)
	}
}

func TestReleaseSuffixed_SkipsOccupiedCandidate(t *testing.T) {
	admin, _ := administrator(t)
	ctx := context.Background()
	seed := t.Name()
	var name, rel string
	t.Run("create", func(t *testing.T) {
		var err error
		rel, _, err = acquireSuffixedReservation(ctx, admin, seed)
		if err != nil {
			t.Fatal(err)
		}
		name = "corpus_vn_" + rel
		if _, err = admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
			t.Fatal(err)
		}
		marker := `{"run_key":"vn/` + rel + `"}`
		if _, err = admin.Exec(ctx, "COMMENT ON DATABASE "+pgx.Identifier{name}.Sanitize()+" IS '"+marker+"'"); err != nil {
			t.Fatal(err)
		}
	})
	t.Cleanup(func() { DropCorpusDatabase(t, admin, name, "vn/"+rel) })
	var released bool
	key := reservationKey(rel)
	if err := admin.QueryRow(ctx, `SELECT pg_advisory_unlock($1)`, key).Scan(&released); err != nil || !released {
		t.Fatalf("unlock=%v err=%v", released, err)
	}
	other, _ := administrator(t)
	got, _, err := acquireSuffixedReservation(ctx, other, seed)
	if err != nil || got == rel {
		t.Fatalf("occupied=%s got=%s err=%v", rel, got, err)
	}
}
