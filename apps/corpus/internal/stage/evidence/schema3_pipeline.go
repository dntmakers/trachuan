package evidence

import (
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
)

func schema3InputHash(authorities schema3Authorities, previous *releasechange.VerifiedPredecessor) (string, error) {
	if err := checkSchema3FindingPredecessor(previous, authorities.SelectedPredecessor); err != nil {
		return "", err
	}
	policy := authorities.Profile.GapPolicy
	if err := policy.ValidateOptedIn(); err != nil {
		return "", fmt.Errorf("invalid gap policy: %w", err)
	}
	migrations := make([]any, 0, len(policy.Migrations))
	for _, migration := range policy.Migrations {
		migrations = append(migrations, []any{migration.Name, migration.Kind, migration.Mode})
	}
	encoded, err := json.Marshal([]any{policy.RegistrySHA256, migrations})
	if err != nil {
		return "", err
	}
	input := stage.RecipeHash("evidence-gap-input", "1", authorities.Build.SHA256, authorities.Bindings.ReportSHA256, bareSHA256(authorities.Inventory), hashPrefix+bareSHA256(encoded), authorities.Profile.KnowledgeReportSHA256, authorities.Profile.KnowledgeSHA256, previous.Rel, previous.FindingsSHA256, previous.IdentitySHA256)
	proof := previous.Proof()
	return releasechange.PredecessorProofInputHash(input, proof.State, proof.ArtifactSHA256), nil
}
