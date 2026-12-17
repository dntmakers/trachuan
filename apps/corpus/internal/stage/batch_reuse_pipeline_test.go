package stage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/pgfake"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type reuseBatchProbe struct {
	Stage
	recipe              string
	verified, processed int
}

func (s *reuseBatchProbe) Recipe(Snapshot) string { return s.recipe }
func (s *reuseBatchProbe) VerifyReuse(context.Context, Env, Run, Item, artifact.Result) error {
	s.verified++
	return ErrSuperseded
}
func (s *reuseBatchProbe) Process(context.Context, Env, Run, Item) (Output, error) {
	s.processed++
	return Output{}, errors.New("unexpected fresh processing")
}

func TestReuseBatchFixture_Ping(t *testing.T) {
	if err := reuseBatchDB(t, "", "").Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func reuseBatchDB(t *testing.T, input, recipe string) *pgxpool.Pool {
	t.Helper()
	snapshot, err := json.Marshal(Snapshot{Recipes: map[string]string{"extract": recipe}})
	if err != nil {
		t.Fatal(err)
	}
	stamp := "2024-01-01 00:00:00+00"
	return pgfake.New(t, func(backend *pgproto3.Backend, query string) error {
		var values [][]byte
		var oids []uint32
		switch {
		case strings.HasPrefix(query, "-- name: GetBatchRun :one"):
			values = [][]byte{[]byte("1"), []byte("vn"), []byte("20990101"), []byte("1"), []byte("running"), nil, nil, nil, snapshot, nil, []byte(stamp), []byte(stamp), []byte("legacy/1")}
			oids = []uint32{pgtype.Int8OID, pgtype.TextOID, pgtype.TextOID, pgtype.Int4OID, pgtype.TextOID, pgtype.TextOID, pgtype.TextOID, pgtype.TextOID, pgtype.JSONBOID, pgtype.TextOID, pgtype.TimestamptzOID, pgtype.TimestamptzOID, pgtype.TextOID}
		case strings.HasPrefix(query, "-- name: ListPendingBatchItems :many"):
			values = [][]byte{[]byte("1"), []byte("extract"), []byte("vn:vbpl:1"), []byte(input), []byte(recipe), []byte("pending"), []byte("0"), []byte("1"), []byte("0"), nil, nil, []byte(stamp), nil, nil, nil}
			oids = []uint32{pgtype.Int8OID, pgtype.TextOID, pgtype.TextOID, pgtype.TextOID, pgtype.TextOID, pgtype.TextOID, pgtype.Int4OID, pgtype.Int4OID, pgtype.Int4OID, pgtype.Int8OID, pgtype.TextOID, pgtype.TimestamptzOID, pgtype.TextOID, pgtype.TextOID, pgtype.TextOID}
		case strings.HasPrefix(query, "-- name: GetBatchRunState :one"):
			values = [][]byte{[]byte("running")}
			oids = []uint32{pgtype.TextOID}
		default:
			return fmt.Errorf("unexpected batch query")
		}
		fields := make([]pgproto3.FieldDescription, len(values))
		for i, oid := range oids {
			fields[i] = pgproto3.FieldDescription{Name: []byte(fmt.Sprintf("col%d", i)), DataTypeOID: oid, DataTypeSize: -1, TypeModifier: -1}
		}
		backend.Send(&pgproto3.RowDescription{Fields: fields})
		backend.Send(&pgproto3.DataRow{Values: values})
		backend.Send(&pgproto3.CommandComplete{CommandTag: []byte("SELECT 1")})
		return nil
	})
}

func TestRunBatchChecksCachedArtifactAuthority(t *testing.T) {
	ctx := context.Background()
	store := artifact.Store{Root: t.TempDir()}
	input, recipe := strings.Repeat("a", 64), strings.Repeat("b", 64)
	if _, err := store.Publish(ctx, "extract", input, recipe, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	db := reuseBatchDB(t, input, recipe)
	probe := &reuseBatchProbe{recipe: recipe}
	_, err := RunBatch(ctx, Env{DB: db, Artifacts: store}, probe, BatchInput{RunID: 1, Generation: 1, Stage: "extract", Batch: 0}, 1, BatchConfig{HeartbeatEvery: time.Hour, MaxAttempts: 1}, func(...any) {})
	if !errors.Is(err, ErrSuperseded) || probe.verified != 1 || probe.processed != 0 {
		t.Fatalf("err=%v verified=%d processed=%d", err, probe.verified, probe.processed)
	}
}
