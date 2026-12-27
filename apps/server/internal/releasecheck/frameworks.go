package releasecheck

import (
	"context"
	"crypto/rand"
	"errors"
	"regexp"
	"slices"
	"strings"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/releaserow"
	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type FrameworksReport struct {
	SchemaVersions          []int  `json:"schema_versions"`
	RetrievalRecipeVersions []int  `json:"retrieval_recipe_versions"`
	LexicalRecipeVersions   []int  `json:"lexical_recipe_versions"`
	QueryRecipeHash         string `json:"query_recipe_hash"`
}

func DescribeFrameworks(ctx context.Context, client *embedding.Client) (FrameworksReport, error) {
	running, err := client.Recipe(ctx)
	if err != nil {
		return FrameworksReport{}, errors.New("read frameworks query recipe failed")
	}
	return FrameworksReport{schema.SupportedSchemaVersions(), serve.SupportedRetrievalRecipeVersions(), []int{lexical.Recipe1().Version}, running.RecipeHash}, nil
}

func ValidFrameworksDatabase(name string) bool {
	return regexp.MustCompile(`^frameworks_[0-9]{8}(_[0-9]{1,2})?$`).MatchString(name)
}

func validFrameworksIdentity(name, rel string, version int) bool {
	return ValidFrameworksDatabase(name) && name == "frameworks_"+rel && slices.Contains(schema.SupportedSchemaVersions(), version)
}

func frameworksDatabaseConfig(template, name string) (*pgxpool.Config, error) {
	if !ValidFrameworksDatabase(name) || strings.Count(template, "{database}") != 1 {
		return nil, errors.New("invalid frameworks database configuration")
	}
	cfg, err := pgxpool.ParseConfig(strings.Replace(template, "{database}", name, 1))
	if err != nil || cfg.ConnConfig.User != "corpus_reader" || cfg.ConnConfig.Database != name {
		return nil, errors.New("frameworks release-check requires corpus_reader and the target database")
	}
	cfg.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	cfg.MaxConns = 2
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error { return schema.CheckLogSettings(ctx, conn) }
	return cfg, nil
}

type FrameworksSmoke struct {
	Status              string `json:"status"`
	SearchHits          int    `json:"search_hits"`
	ReadItems           int    `json:"read_items"`
	MappingHandleChecks int    `json:"mapping_handle_checks"`
	MappingPairChecks   int    `json:"mapping_pair_checks"`
	EdgeKindsPresent    int    `json:"edge_kinds_present"`
}

func CheckFrameworks(ctx context.Context, template, name string, client *embedding.Client) (FrameworksSmoke, error) {
	cfg, err := frameworksDatabaseConfig(template, name)
	if err != nil {
		return FrameworksSmoke{}, frameworksCheckFailure("configuration", err)
	}
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return FrameworksSmoke{}, frameworksCheckFailure("create reader pool", err)
	}
	defer db.Close()
	return checkFrameworksDatabase(ctx, db, name, client, parse.Default())
}

func checkFrameworksDatabase(ctx context.Context, db *pgxpool.Pool, name string, client *embedding.Client, table parse.Table) (FrameworksSmoke, error) {
	return checkFrameworksDatabaseWith(ctx, db, name, client, defaultMappingPageSize, nil, table)
}

func checkFrameworksDatabaseWith(ctx context.Context, db *pgxpool.Pool, name string, client *embedding.Client, pageSize int, beforeStage func(stage, kind string), table parse.Table) (FrameworksSmoke, error) {
	conn, err := db.Acquire(ctx)
	if err != nil {
		return FrameworksSmoke{}, frameworksCheckFailure("connect reader", err)
	}
	err = schema.CheckLogSettings(ctx, conn)
	conn.Release()
	if err != nil {
		return FrameworksSmoke{}, frameworksCheckFailure("log settings", err)
	}
	row, rowErr := releaserow.Read(ctx, db, table, releaserow.Recipes)
	if errors.Is(rowErr, releaserow.ErrSchema) || errors.Is(rowErr, releaserow.ErrIdentity) || rowErr == nil && !validFrameworksIdentity(name, row.Rel, row.SchemaVersion) {
		return FrameworksSmoke{}, frameworksCheckFailure("release identity or schema", serve.ErrUnavailable)
	}
	if rowErr != nil {
		return FrameworksSmoke{}, frameworksCheckFailure("release row", rowErr)
	}
	key := make([]byte, 32)
	if _, err = rand.Read(key); err != nil {
		return FrameworksSmoke{}, frameworksCheckFailure("create smoke key", err)
	}
	registry, err := embedding.EmbeddedRegistry()
	if err != nil {
		return FrameworksSmoke{}, frameworksCheckFailure("load embedding registry", err)
	}
	query := registry.Service().Query
	engine, err := serve.Open(ctx, db, embedding.Query{Client: client, RecipeHash: query.Hash(), ExpectedRecipe: &query}, serve.Options{CursorKey: key, ParserTable: table, Pair: serve.PinService(registry)})
	if err != nil {
		return FrameworksSmoke{}, frameworksCheckFailure("open engine", err)
	}
	if "frameworks_"+engine.Release() != name || !engine.ReleaseRecipeReady() {
		return FrameworksSmoke{}, frameworksCheckFailure("engine release identity", serve.ErrUnavailable)
	}
	if err = checkFrameworksText(ctx, db, row.SchemaVersion, table); err != nil {
		return FrameworksSmoke{}, frameworksCheckFailure("text blocks", err)
	}
	if beforeStage != nil {
		beforeStage("integrity", "")
	}
	if err = checkFrameworksEdgeIntegrity(ctx, db); err != nil {
		return FrameworksSmoke{}, err
	}
	caller := serve.Caller{Readable: func(string, string) bool { return true }}
	search, err := engine.Search(ctx, serve.Request{Query: "control security", Limit: 1}, caller)
	if err != nil {
		return FrameworksSmoke{}, frameworksCheckFailure("search", err)
	}
	if len(search.Hits) != 1 {
		return FrameworksSmoke{}, frameworksCheckFailure("search hits", serve.ErrUnavailable)
	}
	read, err := engine.Read(ctx, serve.ReadRequest{Release: engine.Release(), Items: []serve.ReadItem{{Handle: search.Hits[0].Handle}}}, caller)
	if err != nil {
		return FrameworksSmoke{}, frameworksCheckFailure("read", err)
	}
	if len(read.Items) != 1 || read.Items[0].Error != "" || read.Items[0].NotRead != "" || len(read.Items[0].Units) == 0 {
		return FrameworksSmoke{}, frameworksCheckFailure("read result", serve.ErrUnavailable)
	}
	handleChecks, pairChecks, present, err := checkFrameworksMappings(ctx, db, engine, caller, search.Hits[0].Handle, pageSize, beforeStage)
	if err != nil {
		return FrameworksSmoke{}, err
	}
	return FrameworksSmoke{
		Status:              "ok",
		SearchHits:          len(search.Hits),
		ReadItems:           len(read.Items),
		MappingHandleChecks: handleChecks,
		MappingPairChecks:   pairChecks,
		EdgeKindsPresent:    present,
	}, nil
}
