package build

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/downstream"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/jackc/pgx/v5"
)

type DatabaseRequest struct {
	WorkDir, TempDir, Rel, RunID, DumpPath string
	DumpSHA256                             string
	Runtime                                map[string]string
}

type Database interface {
	Build(context.Context, DatabaseRequest, func(context.Context, *pgx.Conn) error) error
}

type Vector struct {
	Ordinal     int
	TokenCount  int
	InputSHA256 string
	Values      []float32
}

type buildManifest struct {
	Dump struct {
		SHA256 string `json:"sha256"`
		Size   int64  `json:"size"`
	} `json:"dump"`
	Recipe            recipe            `json:"recipe"`
	RetrievalRecipe   map[string]any    `json:"retrieval_recipe"`
	CalibrationSHA256 string            `json:"calibration_sha256,omitempty"`
	CaseCounts        []GoldenCaseCount `json:"case_counts"`
	Downstream        *buildDownstream  `json:"downstream"`
	ProofMode         *string           `json:"proof_mode,omitempty"`
}

const buildSchemaVersion = 2

func buildRecipe() recipe {
	return recipe{Name: "build", Version: 2, Parameters: databaseRecipe()}
}

func databaseRecipe() map[string]any {
	hash, _ := schema.SchemaSHA256(buildSchemaVersion, embedding.DocumentRecipe1().Dimensions)
	return map[string]any{
		"schema_version": buildSchemaVersion, "schema_sha256": hash,
		"dense_recipe": denseRecipe(), "lexical_recipe": lexical.Recipe1(),
		"gap_kinds": gapKinds(), "loader_version": 2,
		"source_provenance": "source-selection/2",
		"lexical_runtime":   lexicalRuntime(),
		"retrieval_recipe":  bootstrapRetrievalRecipe(), "calibration": "public-free-only-open/2",
		"query_recipe_hash": embedding.QueryRecipe1().Hash(),
	}
}

func denseRecipe() retrieval.DenseRecipe { return steprecipe.Dense() }

func buildStep(ctx context.Context, base, dir string, request DatabaseRequest, expected recipe, embedder Embedder, database Database, opener CalibrationOpener, frozen *snapshotParseInputs) error {
	if database == nil {
		return fmt.Errorf("database builder unavailable")
	}
	data, err := readDatabaseInputsContext(ctx, base, frozen, expected)
	if err != nil {
		return err
	}
	if err = writableRecipePair(data.steps); err != nil {
		return err
	}
	current, err := releaseBuildRecipe(base, frozen, expected.Version)
	if err != nil {
		return err
	}
	if !sameRecipe(current, expected) {
		return fmt.Errorf("inputs or recipe changed")
	}
	if expected.Version == 4 && data.caseHash == "" {
		return fmt.Errorf("retrieval 4 requires reviewed cases")
	}
	previousIdentity, previousBinding, err := readFrozenPredecessor(frozen)
	if err != nil {
		return err
	}
	stage := frozen.stage
	project := frozen.projectDownstream
	request.DumpPath = filepath.Join(dir, "frameworks.dump")
	request.Runtime = lexicalRuntime()
	if err = writeRows(dir, "cases.jsonl", data.cases, stage); err != nil {
		return err
	}
	calibrationHash, retrievalRecipe := "", data.retrievalDraft()
	var projected *downstream.Identity
	err = database.Build(ctx, request, func(ctx context.Context, conn *pgx.Conn) error {
		if loadErr := loadDatabase(ctx, conn, base, request.Rel, data, embedder); loadErr != nil {
			return loadErr
		}
		var calibrationErr error
		calibrationHash, retrievalRecipe, calibrationErr = calibrateBuild(ctx, conn, dir, data, opener, stage)
		if calibrationErr != nil {
			return calibrationErr
		}
		id, projectErr := resolveDownstreamProjector(project)(ctx, conn, request.Rel, data.parserTable)
		if projectErr != nil {
			return projectErr
		}
		projected = &id
		return nil
	})
	if err != nil {
		return hide("build database", err)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if projected == nil {
		if project == nil {
			return fmt.Errorf("downstream identity was not projected")
		}
		id, projectErr := project(ctx, nil, request.Rel, data.parserTable)
		if projectErr != nil {
			return hide("project downstream identity", projectErr)
		}
		projected = &id
	}

	info, statErr := os.Lstat(request.DumpPath)
	if statErr != nil {
		return hide("inspect database dump", statErr)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return fmt.Errorf("invalid database dump")
	}
	if err = os.Chmod(request.DumpPath, 0600); err != nil {
		return hide("protect database dump", err)
	}
	dumpHash, dumpSize, readErr := hashStagedOutput(request.DumpPath)
	if readErr != nil {
		return readErr
	}
	if dumpSize == 0 {
		return fmt.Errorf("invalid database dump")
	}
	if err = stage.recordHash(dir, "frameworks.dump", dumpHash); err != nil {
		return err
	}
	if data.caseHash != "" && calibrationHash == "" {
		return fmt.Errorf("reviewed cases were not calibrated")
	}
	down, err := writeBuildDownstream(dir, stage, previousIdentity, previousBinding, *projected)
	if err != nil {
		return err
	}
	m := buildManifest{Recipe: expected, RetrievalRecipe: retrievalRecipe, CalibrationSHA256: calibrationHash, CaseCounts: CountGoldenCases(data.cases), Downstream: down}
	proofMode, err := buildMode(frozen, expected.Version)
	if err != nil {
		return err
	}
	if proofMode {
		value := proofModeName
		m.ProofMode = &value
	}
	m.Dump.SHA256, m.Dump.Size = dumpHash, dumpSize
	if syncErr := syncDump(request.DumpPath); syncErr != nil {
		return syncErr
	}
	if err = writeJSON(dir, "build.json", m, stage); err != nil {
		return err
	}

	return nil
}

func sameRecipe(a, b recipe) bool {
	left, leftErr := json.Marshal(a)
	right, rightErr := json.Marshal(b)
	return leftErr == nil && rightErr == nil && equalJSON(left, right)
}

func syncDump(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return hide("open database dump", err)
	}
	defer func() { _ = f.Close() }()
	if err = f.Sync(); err != nil {
		return hide("sync database dump", err)
	}
	if err = f.Close(); err != nil {
		return hide("close database dump", err)
	}
	return nil
}

type validatedBuild struct {
	public, entitled *CalibrationRecord
	manifest         buildManifest
	raw              []byte
	identityBytes    []byte
	changesBytes     []byte
}

func validateBuild(base string, frozen *snapshotParseInputs, expected recipe) error {
	_, err := validatedBuildManifest(base, frozen, expected)
	return err
}

func readBoundBuild(base string, frozen *snapshotParseInputs) (buildManifest, []byte, error) {
	data, err := frozen.artifactState().read(base, "build", "build.json")
	if err != nil {
		return buildManifest{}, nil, err
	}
	m, err := decodeBuildManifest(data)
	if err != nil {
		return buildManifest{}, nil, err
	}
	proof, err := buildMode(frozen, m.Recipe.Version)
	if err != nil || proof != (m.ProofMode != nil) {
		return buildManifest{}, nil, fmt.Errorf("build run mode mismatch")
	}
	return m, data, nil
}

func validatedBuildManifest(base string, frozen *snapshotParseInputs, expected recipe) (validatedBuild, error) {
	state := frozen.artifactState()
	m, data, err := readBoundBuild(base, frozen)
	if err != nil {
		return validatedBuild{}, err
	}
	hash, err := state.hash(base, "build", "frameworks.dump")
	if err != nil {
		return validatedBuild{}, err
	}
	size, err := state.artifactSize(base, "build", "frameworks.dump")
	if err != nil {
		return validatedBuild{}, err
	}
	identityRaw, err := state.read(base, "build", downstreamIdentityOutput)
	if err != nil {
		return validatedBuild{}, err
	}
	changesRaw, err := state.read(base, "build", downstreamChangesOutput)
	if err != nil {
		return validatedBuild{}, err
	}
	identityHash := digest(identityRaw)
	changesHash := digest(changesRaw)
	if !sameRecipe(expected, m.Recipe) || m.Dump.Size != size || size == 0 || m.Dump.SHA256 != hash ||
		m.Downstream.IdentitySHA256 != identityHash || m.Downstream.ChangesSHA256 != changesHash {
		return validatedBuild{}, fmt.Errorf("build manifest mismatch")
	}
	var calibration []byte
	if m.CalibrationSHA256 != "" {
		calibration, err = state.read(base, "build", "calibration.json")
		if err != nil {
			return validatedBuild{}, err
		}
	}
	public, entitled, err := readCalibration(calibration, m, frozen.outputs["trachuan/golden.csv"])
	if err != nil {
		return validatedBuild{}, err
	}
	if public != nil {
		if err = validateCalibrationCases(base, frozen, public, m); err != nil {
			return validatedBuild{}, err
		}
	}
	return validatedBuild{
		manifest:      m,
		public:        public,
		entitled:      entitled,
		raw:           data,
		identityBytes: identityRaw,
		changesBytes:  changesRaw,
	}, nil
}
