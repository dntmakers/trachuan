//go:build frameworksproof

package cli

import (
	"cmp"
	"context"
	"errors"
	"path/filepath"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/proofdb"
	lawbuild "danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/proof"
)

var (
	errProofBuilder = proof.WithCode(proof.CodeRuntime, errors.New("proof database builder unavailable"))
	errProofTemp    = proof.WithCode(proof.CodeUnsafePath, errors.New("temporary directory outside work directory"))
)

func proofBuilderConfig(cfg build.Config) (string, lawbuild.Config, error) {
	work, err := build.ProofWorkDir(cfg.WorkDir)
	if err != nil {
		return "", lawbuild.Config{}, err
	}
	if cfg.BuilderDatabaseErr != nil || cfg.BuilderDatabaseURL == "" {
		return "", lawbuild.Config{}, errProofBuilder
	}
	if cfg.PgDumpErr != nil || cfg.PgDumpPath == "" || cfg.PgRestoreErr != nil || cfg.PgRestorePath == "" {
		return "", lawbuild.Config{}, errProofTool
	}
	temp, err := build.CheckedDirectory(cmp.Or(cfg.TempDir, filepath.Join(work, "tmp")))
	if err != nil {
		return "", lawbuild.Config{}, err
	}
	if !strings.HasPrefix(temp, work+string(filepath.Separator)) {
		return "", lawbuild.Config{}, errProofTemp
	}
	return work, lawbuild.Config{
		BuilderURL: cfg.BuilderDatabaseURL, Template: cmp.Or(cfg.BuilderTemplate, "corpus_template"),
		PgDump: cfg.PgDumpPath, PgRestore: cfg.PgRestorePath, TempDir: temp,
	}, nil
}

func openProofRunServices(ctx context.Context, cfg build.Config, f *proof.Frozen) (*proof.RunServices, error) {
	queries, err := newFrameworkQueryEmbedderWithURL(cfg.QueryEmbedderURL)
	if err != nil {
		return nil, proof.WithCode(proof.CodeRuntime, err)
	}
	return proof.OpenRunServices(ctx, f, queries, proofDocumentEmbedder{newFrameworkEmbedderWithURL(cfg.EmbedderURL)})
}

func newProofRunDatabase(session *proofdb.Session, cfg build.Config, table parse.Table, services *proof.RunServices) (*proofDatabase, error) {
	work, builder, err := proofBuilderConfig(cfg)
	if err != nil {
		return nil, err
	}
	return newProofDatabase(session, work, builder, table, services.Queries()), nil
}
