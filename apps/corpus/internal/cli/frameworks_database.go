package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/netip"
	"path/filepath"
	"regexp"

	"danny.vn/trachuan/internal/builderurl"
	"danny.vn/trachuan/internal/frameworks/parse"

	lawbuild "danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/internal/frameworks/build"
	"github.com/jackc/pgx/v5"
)

type frameworkDatabase struct {
	cfg        lawbuild.Config
	table      parse.Table
	queryURL   string
	builderErr error
	dumpErr    error
	restoreErr error
}

func newFrameworkDatabaseWithConfig(table parse.Table, cfg build.Config) *frameworkDatabase {
	template := cfg.BuilderTemplate
	if template == "" {
		template = "corpus_template"
	}
	return &frameworkDatabase{
		table:      table,
		queryURL:   cfg.QueryEmbedderURL,
		builderErr: cfg.BuilderDatabaseErr,
		dumpErr:    cfg.PgDumpErr,
		restoreErr: cfg.PgRestoreErr,
		cfg: lawbuild.Config{
			BuilderURL: cfg.BuilderDatabaseURL,
			Template:   template,
			PgDump:     cfg.PgDumpPath,
			PgRestore:  cfg.PgRestorePath,
			TempDir:    cfg.TempDir,
		},
	}
}

type frameworkDatabaseMarker struct {
	WorkDir string `json:"work_dir"`
	Rel     string `json:"rel"`
	RunID   string `json:"run_id"`
}

func (m frameworkDatabaseMarker) owns(raw string) bool {
	var actual frameworkDatabaseMarker
	dec := json.NewDecoder(bytes.NewBufferString(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&actual) != nil {
		return false
	}
	var extra any
	return dec.Decode(&extra) == io.EOF && actual.WorkDir == m.WorkDir && actual.Rel == m.Rel && actual.RunID != ""
}

func (d *frameworkDatabase) Build(ctx context.Context, req build.DatabaseRequest, load func(context.Context, *pgx.Conn) error) error {
	if !regexp.MustCompile(`^[0-9]{8}(_[0-9]{1,2})?$`).MatchString(req.Rel) || req.WorkDir == "" || req.RunID == "" {
		return fmt.Errorf("invalid frameworks database identity")
	}
	if d.builderErr != nil {
		return d.builderErr
	}
	if d.cfg.BuilderURL == "" {
		return fmt.Errorf("CORPUS_BUILDER_DATABASE_URL is required")
	}
	if d.dumpErr != nil {
		return d.dumpErr
	}
	if d.cfg.PgDump == "" {
		return fmt.Errorf("pg_dump path is required")
	}
	if req.Runtime["go"] == "" || req.Runtime["golang.org/x/text"] == "" {
		return fmt.Errorf("missing lexical runtime provenance")
	}
	if err := localFrameworkDatabase(d.cfg.BuilderURL); err != nil {
		return err
	}
	cfg := d.cfg
	if req.TempDir != "" {
		cfg.TempDir = req.TempDir
	}
	if cfg.TempDir == "" {
		return fmt.Errorf("frameworks temporary directory is required")
	}
	name := "frameworks_" + req.Rel
	marker := frameworkDatabaseMarker{req.WorkDir, req.Rel, req.RunID}
	raw, err := json.Marshal(marker)
	if err != nil {
		return fmt.Errorf("encode database marker: %w", err)
	}
	return lawbuild.WithDatabase(ctx, cfg, name, string(raw), marker.owns, func(ctx context.Context, conn *pgx.Conn) error {
		if err := load(ctx, conn); err != nil {
			return err
		}
		if err := lawbuild.DumpDatabase(ctx, cfg, name, req.DumpPath); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return nil
	})
}

func localFrameworkDatabase(raw string) error {
	parts, err := builderurl.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid builder database URL")
	}
	host := parts.Host
	if host == "localhost" || filepath.IsAbs(host) {
		return nil
	}
	ip, parseErr := netip.ParseAddr(host)
	if parseErr != nil || !ip.IsLoopback() {
		return fmt.Errorf("builder database must use loopback or a local socket")
	}
	return nil
}
