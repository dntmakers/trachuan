package releasecheck

import (
	"context"
	"errors"
	"fmt"

	"danny.vn/trachuan/internal/corpusdb"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
)

const (
	supportedResponseVersion = 2
	maxRetrievalPolicies     = 8
)

type SupportedReport struct {
	Version           int                `json:"version"`
	SchemaVersions    []int              `json:"schema_versions"`
	DenseQueryHash    string             `json:"dense_query_hash"`
	RunningQuery      embedding.Report   `json:"running_query"`
	LexicalRecipes    []lexical.Recipe   `json:"lexical_recipes"`
	RetrievalRecipes  []retrieval.Recipe `json:"retrieval_recipes"`
	AuthSchemaVersion *int64             `json:"auth_schema_version,omitempty"`
	ChangesProjection *ProjectionReport  `json:"changes_projection,omitempty"`
}

func DescribeSupported(ctx context.Context, client *embedding.Client) (SupportedReport, error) {
	running, err := client.Recipe(ctx)
	if err != nil {
		return SupportedReport{}, fmt.Errorf("read running query recipe: %w", err)
	}
	return supportedReport(running)
}

func supportedReport(running embedding.Report) (SupportedReport, error) {
	response := supportedResponse()
	if err := advertised(response.lexical, response.retrieval); err != nil {
		return SupportedReport{}, err
	}
	return SupportedReport{Version: supportedResponseVersion, SchemaVersions: corpusdb.SupportedSchemaVersions(),
		DenseQueryHash: embedding.QueryRecipe1().Hash(), RunningQuery: running,
		LexicalRecipes: response.lexical, RetrievalRecipes: response.retrieval}, nil
}

func advertised(lexicalRecipes []lexical.Recipe, retrievalRecipes []retrieval.Recipe) error {
	if len(lexicalRecipes) == 0 || len(retrievalRecipes) == 0 || len(retrievalRecipes) > maxRetrievalPolicies {
		return errors.New("invalid advertised recipe set")
	}
	seen := make(map[string]bool, len(lexicalRecipes)+len(retrievalRecipes))
	for _, recipe := range lexicalRecipes {
		hash := "lexical:" + recipe.Hash()
		if !recipe.Supported() || seen[hash] {
			return errors.New("unsupported or duplicate advertised lexical recipe")
		}
		seen[hash] = true
	}
	for _, recipe := range retrievalRecipes {
		hash := "retrieval:" + recipe.Hash()
		if !recipe.Supported() || recipe.Abstention.Threshold != nil || recipe.Abstention.CalibrationSHA256 != "" || seen[hash] {
			return errors.New("unsupported, calibrated or duplicate advertised retrieval policy")
		}
		seen[hash] = true
	}
	return nil
}
