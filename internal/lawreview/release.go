package lawreview

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"danny.vn/trachuan/internal/knowledge"
	"danny.vn/trachuan/internal/pgrestore"
)

type Recipes struct {
	Dense, Chunk, Lexical, Retrieval json.RawMessage
}

type Release struct {
	Country, Rel, ManifestSHA256, DumpObject, DumpPath, DumpSHA256 string
	SchemaVersion                                                  int
	DumpSize                                                       int64
	Extensions                                                     map[string]string
	Recipes                                                        Recipes
}

type Config struct {
	BuilderURL, BuilderRole, Template, PgRestore string
}

func NewConfig(builderURL, template, pgRestore string) Config {
	return Config{BuilderURL: builderURL, BuilderRole: "corpus_builder", Template: template, PgRestore: pgRestore}
}

func Freeze(ctx context.Context, release Release, links []knowledge.ControlLawLink, cfg Config) (map[string]Document, error) {
	if release.SchemaVersion != 9 {
		return nil, fmt.Errorf("unsupported law schema version %d", release.SchemaVersion)
	}
	validHash := regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString
	if release.Country == "" || release.Rel == "" || !validHash(release.ManifestSHA256) || !validHash(release.DumpSHA256) || release.DumpSize < 0 || release.DumpObject == "" || cfg.BuilderURL == "" || cfg.BuilderRole == "" || cfg.Template == "" || cfg.PgRestore == "" {
		return nil, fmt.Errorf("invalid verified release record or restore configuration")
	}
	if len(release.Extensions) != 2 || release.Extensions["vector"] == "" || release.Extensions["ltree"] == "" {
		return nil, fmt.Errorf("invalid verified extension versions")
	}
	for _, raw := range []json.RawMessage{release.Recipes.Dense, release.Recipes.Chunk, release.Recipes.Lexical, release.Recipes.Retrieval} {
		var object map[string]json.RawMessage
		if err := json.Unmarshal(raw, &object); err != nil || len(object) == 0 {
			return nil, fmt.Errorf("invalid verified release recipes")
		}
	}
	for _, link := range links {
		if !strings.HasPrefix(link.TargetKey, release.Country+":") {
			return nil, fmt.Errorf("target country does not match release")
		}
	}
	path, cleanup, err := pgrestore.CopyVerified(release.DumpPath, release.DumpSHA256, release.DumpSize)
	if err != nil {
		return nil, fmt.Errorf("copy law dump: %w", err)
	}
	defer cleanup()
	return restoreSnapshot(ctx, cfg, path, release, links)
}
