//go:build frameworksproof

package cli

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/proofdb"
	lawbuild "danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/proof"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

var _ proof.RunDatabase = (*proofDatabase)(nil)

const proofDatabaseRelease = "20990101"

func proofOfflineDatabase(t *testing.T) *proofDatabase {
	t.Helper()
	work := proofTestRoot(t)
	return newProofDatabase(nil, work, lawbuild.Config{PgDump: "/invented/pg_dump", PgRestore: "/invented/pg_restore", TempDir: work}, parse.Default(), nil)
}

func writeProofDump(t *testing.T, work string, data []byte) (string, proof.Member) {
	t.Helper()
	path := filepath.Join(work, proofDatabaseRelease, "build", "frameworks.dump")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	require.NoError(t, os.WriteFile(path, data, 0600))
	return path, proof.Member{Size: int64(len(data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
}

func TestProofDatabase_UnknownConnectionIsBinding(t *testing.T) {
	database := proofOfflineDatabase(t)
	engine, closeEngine, err := database.OpenCalibration(t.Context(), new(pgx.Conn))
	require.Nil(t, engine)
	require.Nil(t, closeEngine)
	require.Equal(t, proof.CodeBinding, proof.Code(err))
}

func TestProofDatabase_OpenCalibrationRecordsItsFailure(t *testing.T) {
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	for name, ctx := range map[string]context.Context{"live": t.Context(), "cancelled": cancelled} {
		t.Run(name, func(t *testing.T) {
			database, conn := proofOfflineDatabase(t), new(pgx.Conn)
			failures := newProofFailures(ctx, proof.CodeBuild)
			database.connections[conn] = proofConnection{resources: &proofdb.Resources{}, failures: failures}
			engine, closeEngine, err := database.OpenCalibration(ctx, conn)
			require.Nil(t, engine)
			require.Nil(t, closeEngine)
			require.Equal(t, proof.CodeCleanup, proof.Code(err))
			require.Equal(t, proof.CodeCleanup, proof.Code(failures.settle(nil)))
		})
	}
}

func TestProofDatabase_RefusesUnboundRequests(t *testing.T) {
	load := func(context.Context, *pgx.Conn) error { t.Error("callback ran"); return nil }
	use := func(context.Context, proof.RestoredDatabase) error { t.Error("callback ran"); return nil }
	lexical := map[string]string{"go": "invented", "golang.org/x/text": "invented"}
	for _, tc := range []struct {
		name string
		call func(*proofDatabase, build.DatabaseRequest) error
		want string
	}{
		{"build work", func(d *proofDatabase, r build.DatabaseRequest) error {
			r.WorkDir = "/invented"
			return d.Build(t.Context(), r, load)
		}, proof.CodeBinding},
		{"build without load", func(d *proofDatabase, r build.DatabaseRequest) error { return d.Build(t.Context(), r, nil) }, proof.CodeBinding},
		{"build without lexical runtime", func(d *proofDatabase, r build.DatabaseRequest) error {
			r.Runtime = map[string]string{"go": "invented"}
			return d.Build(t.Context(), r, load)
		}, proof.CodeRuntime},
		{"build without dump tool", func(d *proofDatabase, r build.DatabaseRequest) error {
			d.cfg.PgDump = ""
			return d.Build(t.Context(), r, load)
		}, proof.CodeRuntime},
		{"evaluate work", func(d *proofDatabase, r build.DatabaseRequest) error {
			r.WorkDir = "/invented"
			_, err := d.Evaluate(t.Context(), build.EvaluationRequest{DatabaseRequest: r})
			return err
		}, proof.CodeBinding},
		{"evaluate dump path", func(d *proofDatabase, r build.DatabaseRequest) error {
			r.DumpPath = "/invented/frameworks.dump"
			_, err := d.Evaluate(t.Context(), build.EvaluationRequest{DatabaseRequest: r})
			return err
		}, proof.CodeBinding},
		{"restore release", func(d *proofDatabase, _ build.DatabaseRequest) error {
			return d.Restore(t.Context(), "../invented", proof.Member{}, use)
		}, proof.CodeBinding},
		{"restore without use", func(d *proofDatabase, _ build.DatabaseRequest) error {
			return d.Restore(t.Context(), proofDatabaseRelease, proof.Member{}, nil)
		}, proof.CodeBinding},
		{"cancelled build", func(d *proofDatabase, r build.DatabaseRequest) error {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			return d.Build(ctx, r, load)
		}, proof.CodeCancelled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			database := proofOfflineDatabase(t)
			req := build.DatabaseRequest{WorkDir: database.work, Rel: proofDatabaseRelease, RunID: "0123456789abcdef0123456789abcdef", DumpPath: database.dumpPath(proofDatabaseRelease), Runtime: lexical}
			require.Equal(t, tc.want, proof.Code(tc.call(database, req)))
		})
	}
}

func TestProofDatabase_ChecksDumpBeforeRestore(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("private filesystem ACL checks require Darwin")
	}
	for _, tc := range []struct {
		name   string
		change func(*testing.T, string, *proof.Member)
		want   string
	}{
		{"same size content", func(t *testing.T, path string, _ *proof.Member) {
			require.NoError(t, os.WriteFile(path, []byte("changed!"), 0600))
		}, proof.CodeRestore},
		{"size", func(_ *testing.T, _ string, dump *proof.Member) { dump.Size++ }, proof.CodeRestore},
		{"missing", func(t *testing.T, path string, _ *proof.Member) { require.NoError(t, os.Remove(path)) }, proof.CodeRestore},
		{"mode", func(t *testing.T, path string, _ *proof.Member) { require.NoError(t, os.Chmod(path, 0644)) }, proof.CodeUnsafePath},
		{"second link", func(t *testing.T, path string, _ *proof.Member) { require.NoError(t, os.Link(path, path+".alias")) }, proof.CodeUnsafePath},
	} {
		t.Run(tc.name, func(t *testing.T) {
			database := proofOfflineDatabase(t)
			path, dump := writeProofDump(t, database.work, []byte("invented"))
			require.NoError(t, database.checkDump(t.Context(), proofDatabaseRelease, dump))
			tc.change(t, path, &dump)
			err := database.Restore(t.Context(), proofDatabaseRelease, dump, func(context.Context, proof.RestoredDatabase) error { t.Error("callback ran"); return nil })
			require.Equal(t, tc.want, proof.Code(err))
			if tc.name != "size" {
				_, err = database.Evaluate(t.Context(), build.EvaluationRequest{DatabaseRequest: build.DatabaseRequest{WorkDir: database.work, Rel: proofDatabaseRelease, DumpPath: path, DumpSHA256: dump.SHA256}})
				require.Equal(t, tc.want, proof.Code(err))
			}
		})
	}
}
