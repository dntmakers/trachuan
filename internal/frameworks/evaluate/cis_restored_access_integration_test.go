//go:build integration

package evaluate

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func cisPGClient(program, variable string) string {
	if configured := os.Getenv(variable); configured != "" {
		return configured
	}
	return program
}

func cisPGCommand(ctx context.Context, program string, config *pgx.ConnConfig, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, program, append([]string{"-w"}, args...)...)
	cmd.Env = append(os.Environ(), "PGPASSWORD="+config.Password, "PGOPTIONS=", "PGCONNECT_TIMEOUT=5")
	return cmd
}

func TestCISPGClient_ConnectionEnvironment(t *testing.T) {
	t.Setenv("PGPASSWORD", "inherited-wrong")
	t.Setenv("PGOPTIONS", "inherited-wrong")
	t.Setenv("PGCONNECT_TIMEOUT", "99")
	for _, tc := range []struct{ program, password, name string }{
		{"pg_dump", "invented-dump-password", "dump"},
		{"pg_restore", "invented-restore-password", "restore"},
		{"pg_dump", "", "dump-empty"},
		{"pg_restore", "", "restore-empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := &pgx.ConnConfig{}
			config.Password = tc.password
			cmd := cisPGCommand(t.Context(), tc.program, config, "--invented")
			child := cmd.Environ()
			require.True(t, slices.Contains(child, "PGPASSWORD="+config.Password), "child password differs from connection")
			require.True(t, slices.Contains(child, "PGOPTIONS="), "child options are not cleared")
			require.True(t, slices.Contains(child, "PGCONNECT_TIMEOUT=5"), "child timeout is not set")
			require.True(t, slices.Contains(cmd.Args, "-w"), "child can prompt for a password")
			if config.Password != "" {
				require.False(t, strings.Contains(strings.Join(cmd.Args, " "), config.Password), "password is present in child arguments")
			}
		})
	}
}

func TestCISBenchmark_RestoredAccessAndEdges(t *testing.T) {
	ctx := context.Background()
	body := strings.Repeat("Invented procedure text. ", 3000)
	makeFixture := func() (*pgx.Conn, EvaluationRequest) {
		fixtureConn, fixtureReq := cisAccessFixture(t)
		_, err := fixtureConn.Exec(ctx, `UPDATE control_text SET body=$1 WHERE control_id=5`, body)
		require.NoError(t, err)
		return fixtureConn, fixtureReq
	}
	conn, req := makeFixture()
	req.Cases = append(req.Cases,
		GoldenCase{ID: "free", Question: "needle", Code: "fw-beta", Version: "1", Target: "fw:fw-beta:1#A", Access: "free", Adjudication: "accepted"},
		GoldenCase{ID: "negative", Question: "absent", Negative: true, Adjudication: "accepted"},
	)
	dump := filepath.Join(t.TempDir(), "invented.dump")
	config := conn.Config()
	dumpCmd := cisPGCommand(ctx, cisPGClient("pg_dump", "CORPUS_PG_DUMP"), config, "-h", config.Host, "-p", strconv.Itoa(int(config.Port)), "-U", config.User, "-Fc", "--no-owner", "--no-privileges", "--no-comments", "--file", dump, config.Database)
	require.NoError(t, dumpCmd.Run())
	restore := func(ctx context.Context, _ build.DatabaseRequest, _ string, _ bool, use func(context.Context, *pgx.Conn) error) error {
		restored, err := pgx.Connect(ctx, testpg.NewDatabase(t))
		if err != nil {
			return fmt.Errorf("connect restored fixture: %w", err)
		}
		defer func() { _ = restored.Close(context.Background()) }()
		config := restored.Config()
		cmd := cisPGCommand(ctx, cisPGClient("pg_restore", "CORPUS_PG_RESTORE"), config, "-h", config.Host, "-p", strconv.Itoa(int(config.Port)), "-U", config.User, "--no-owner", "--no-privileges", "-d", config.Database, dump)
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("restore invented fixture: %w", err)
		}
		return use(ctx, restored)
	}
	req.InspectRestored = func(ctx context.Context, restored *pgx.Conn) error {
		require.NotEqual(t, conn.Config().Database, restored.Config().Database)
		engine, closeEngine, err := fixtureOpener(ctx, restored, []byte(strings.Repeat("k", 32)))
		if err != nil {
			return err
		}
		defer closeEngine()
		assertCISBenchmarkSplitRead(t, ctx, engine, body)
		const handle = "fw:cisbenchgcpfoundation:v5.0.1#1.1"
		for _, lookup := range []struct{ query, expected string }{
			{"Invented Benchmark 1 . 1", handle},
			{"Invented Other Benchmark 1 . 1", "fw:cisbenchawsfoundations:v7.1.0#1.1"},
		} {
			response, searchErr := engine.Search(ctx, serve.Request{Query: lookup.query}, freeCaller())
			require.NoError(t, searchErr)
			require.Len(t, response.Hits, 1)
			require.Equal(t, lookup.expected, response.Hits[0].Handle)
			require.NotNil(t, response.Hits[0].Lookup)
			require.True(t, *response.Hits[0].Lookup)
		}
		wrong := serve.Request{Query: "Invented Benchmark 1 . 1", Filters: map[string][]string{"versions": {"fw:cisbenchawsfoundations:v7.1.0"}}}
		fallback, searchErr := engine.Search(ctx, wrong, freeCaller())
		require.NoError(t, searchErr)
		for _, hit := range fallback.Hits {
			require.NotEqual(t, handle, hit.Handle)
			require.Nil(t, hit.Lookup)
		}
		wrong.Filters["versions"] = []string{"fw:cisbenchgcpfoundation:v4.0.0"}
		_, searchErr = engine.Search(ctx, wrong, freeCaller())
		require.ErrorIs(t, searchErr, serve.ErrInvalidRequest)
		response, err := engine.Mappings(ctx, serve.MappingsRequest{Handle: handle}, freeCaller())
		require.NoError(t, err)
		require.Len(t, response.Edges, 1)
		require.Equal(t, "fw:cisbenchawsfoundations:v7.1.0#1.1", response.Edges[0].To.Handle)
		require.True(t, response.Edges[0].Resolved)
		require.Empty(t, response.Edges[0].Evidence)
		read, err := engine.Read(ctx, serve.ReadRequest{Items: []serve.ReadItem{{Handle: handle}}}, freeCaller())
		require.NoError(t, err)
		require.Len(t, read.Items, 1)
		require.Empty(t, read.Items[0].Error)
		require.True(t, read.Items[0].Units[0].Head.TextWithheld)
		require.Len(t, read.Items[0].Units, 2)
		require.Equal(t, response.Edges[0], *read.Items[0].Units[1].Edge)
		return nil
	}
	result, err := Restored(ctx, req, restore, fixtureOpener)
	require.NoError(t, err)
	require.True(t, result.Restored)
	require.True(t, result.Invariant.Pass, "%+v", result.Invariant.Callers)
	require.Equal(t, "evaluated", result.Invariant.MixedCoverage)
}
