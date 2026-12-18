package build

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/downstream"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/releaseverify"
	"github.com/jackc/pgx/v5"
)

const (
	downstreamIdentityOutput = "identity.jsonl"
	downstreamChangesOutput  = "changes.jsonl"
)

type DownstreamPrevious struct {
	Rel            string `json:"rel"`
	ManifestSHA256 string `json:"manifest_sha256"`
	IdentitySHA256 string `json:"identity_sha256"`
}

type buildDownstreamPrevious = DownstreamPrevious

type buildDownstream struct {
	Version        int                      `json:"version"`
	IdentitySHA256 string                   `json:"identity_sha256"`
	ChangesSHA256  string                   `json:"changes_sha256"`
	Previous       *buildDownstreamPrevious `json:"previous"`
}

type downstreamProjector func(context.Context, *pgx.Conn, string, parse.Table) (downstream.Identity, error)

func resolveDownstreamProjector(project downstreamProjector) downstreamProjector {
	if project != nil {
		return project
	}
	return projectLoadedDatabase
}

func projectLoadedDatabase(ctx context.Context, conn *pgx.Conn, rel string, table parse.Table) (downstream.Identity, error) {
	if conn == nil {
		return downstream.Identity{}, fmt.Errorf("database connection unavailable")
	}
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return downstream.Identity{}, hide("begin downstream projection", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	id, err := downstream.ProjectWithTable(ctx, tx, rel, table)
	if err != nil {
		return downstream.Identity{}, hide("project downstream identity", err)
	}
	if err = tx.Commit(ctx); err != nil {
		return downstream.Identity{}, hide("finish downstream projection", err)
	}
	return id, nil
}

func readFrozenPredecessor(frozen *snapshotParseInputs) (*downstream.Identity, *buildDownstreamPrevious, error) {
	if frozen == nil {
		return nil, nil, fmt.Errorf("snapshot inputs missing")
	}
	if frozen.manifest.Recipe.Version != 4 {
		if frozen.manifest.Inputs[previousReportInput] != nil {
			return nil, nil, fmt.Errorf("legacy snapshot predecessor lacks frozen identity")
		}
		return nil, nil, nil
	}
	bound := 0
	for _, key := range predecessorInputs() {
		value, ok := frozen.manifest.Inputs[key]
		if !ok {
			return nil, nil, fmt.Errorf("incomplete frozen predecessor inputs")
		}
		if value != nil {
			bound++
		}
	}
	if bound == 0 {
		return nil, nil, nil
	}
	if bound != len(predecessorInputs()) {
		return nil, nil, fmt.Errorf("incomplete frozen predecessor inputs")
	}
	identityBytes, err := frozen.read(previousIdentityInput, false)
	if err != nil {
		return nil, nil, err
	}
	manifestBytes, err := frozen.read(previousManifestInput, false)
	if err != nil {
		return nil, nil, err
	}
	if identityBytes == nil || manifestBytes == nil {
		return nil, nil, fmt.Errorf("frozen predecessor input missing")
	}
	previous, err := downstream.ReadIdentity(bytes.NewReader(identityBytes))
	if err != nil {
		return nil, nil, hide("read frozen previous identity", err)
	}
	binding := &buildDownstreamPrevious{
		Rel:            previous.Header.Rel,
		ManifestSHA256: digest(manifestBytes),
		IdentitySHA256: digest(identityBytes),
	}
	return &previous, binding, nil
}

func checkDownstreamBinding(changes downstream.Changes, binding *buildDownstreamPrevious) error {
	if binding == nil {
		if changes.Header.Previous != nil || !changes.Header.Baseline {
			return staticEvaluationError("downstream bootstrap binding mismatch")
		}
		return nil
	}
	if changes.Header.Previous == nil || changes.Header.Baseline {
		return staticEvaluationError("downstream previous binding missing from changes")
	}
	if changes.Header.Previous.Rel != binding.Rel {
		return staticEvaluationError("downstream previous release mismatch")
	}
	if !isLowerHex64(binding.ManifestSHA256) {
		return staticEvaluationError("invalid downstream previous manifest digest")
	}
	if changes.Header.Previous.IdentitySHA256 != binding.IdentitySHA256 {
		return staticEvaluationError("downstream previous identity digest mismatch")
	}
	return nil
}

func encodeDownstreamFiles(previous *downstream.Identity, binding *buildDownstreamPrevious, current downstream.Identity) ([]byte, []byte, error) {
	changes, err := downstream.Compare(previous, current)
	if err != nil {
		return nil, nil, hide("compare downstream identity", err)
	}
	if err = checkDownstreamBinding(changes, binding); err != nil {
		return nil, nil, err
	}
	var idBuf bytes.Buffer
	if err = downstream.WriteIdentity(&idBuf, current); err != nil {
		return nil, nil, hide("encode downstream identity", err)
	}
	var chBuf bytes.Buffer
	if err = downstream.WriteChanges(&chBuf, changes); err != nil {
		return nil, nil, hide("encode downstream changes", err)
	}
	return idBuf.Bytes(), chBuf.Bytes(), nil
}

func writeBuildDownstream(dir string, stage *stagedOutputs, previous *downstream.Identity, binding *buildDownstreamPrevious, current downstream.Identity) (*buildDownstream, error) {
	idBytes, chBytes, err := encodeDownstreamFiles(previous, binding, current)
	if err != nil {
		return nil, err
	}
	if err = writeFile(dir, downstreamIdentityOutput, idBytes, stage); err != nil {
		return nil, err
	}
	if err = writeFile(dir, downstreamChangesOutput, chBytes, stage); err != nil {
		return nil, err
	}
	return &buildDownstream{
		Version:        downstream.FormatVersion,
		IdentitySHA256: digest(idBytes),
		ChangesSHA256:  digest(chBytes),
		Previous:       binding,
	}, nil
}

func decodeBuildManifest(data []byte) (buildManifest, error) {
	if _, err := exactjson.CanonicalJSON(data); err != nil {
		return buildManifest{}, hide("decode build manifest", err)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil || root == nil {
		return buildManifest{}, fmt.Errorf("build manifest must be JSON object")
	}
	for key := range root {
		switch key {
		case "dump", "recipe", "retrieval_recipe", "calibration_sha256", "case_counts", "downstream", "proof_mode":
		default:
			return buildManifest{}, fmt.Errorf("unknown build manifest key")
		}
	}
	if raw, present := root["proof_mode"]; present {
		value, valid := decodeJSONString(raw)
		if !valid || value != proofModeName {
			return buildManifest{}, fmt.Errorf("invalid proof mode")
		}
	}
	rawDownstream, ok := root["downstream"]
	if !ok {
		return buildManifest{}, fmt.Errorf("build manifest downstream missing")
	}
	down, err := decodeBuildDownstream(rawDownstream)
	if err != nil {
		return buildManifest{}, err
	}
	if !validBuildVersions(root) {
		return buildManifest{}, fmt.Errorf("build manifest mismatch")
	}
	var m buildManifest
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	if err = dec.Decode(&m); err != nil {
		return buildManifest{}, hide("decode build manifest", err)
	}
	m.Downstream = down
	return m, nil
}

func decodeBuildDownstream(raw json.RawMessage) (*buildDownstream, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, fmt.Errorf("build downstream must be JSON object")
	}
	for key := range fields {
		switch key {
		case "version", "identity_sha256", "changes_sha256", "previous":
		default:
			return nil, fmt.Errorf("unknown build downstream key")
		}
	}
	version, ok := decodePositiveInt(fields["version"])
	if !ok || version != downstream.FormatVersion {
		return nil, fmt.Errorf("invalid build downstream version")
	}
	identitySHA, ok := decodeJSONString(fields["identity_sha256"])
	if !ok || !isLowerHex64(identitySHA) {
		return nil, fmt.Errorf("invalid build downstream identity digest")
	}
	changesSHA, ok := decodeJSONString(fields["changes_sha256"])
	if !ok || !isLowerHex64(changesSHA) {
		return nil, fmt.Errorf("invalid build downstream changes digest")
	}
	rawPrevious, ok := fields["previous"]
	if !ok {
		return nil, fmt.Errorf("build downstream previous missing")
	}
	previous, err := decodeBuildDownstreamPrevious(rawPrevious)
	if err != nil {
		return nil, err
	}
	return &buildDownstream{
		Version:        version,
		IdentitySHA256: identitySHA,
		ChangesSHA256:  changesSHA,
		Previous:       previous,
	}, nil
}

func decodeBuildDownstreamPrevious(raw json.RawMessage) (*buildDownstreamPrevious, error) {
	trimmed := bytes.TrimSpace(raw)
	if bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &fields); err != nil || fields == nil {
		return nil, fmt.Errorf("build downstream previous must be JSON object")
	}
	for key := range fields {
		switch key {
		case "rel", "manifest_sha256", "identity_sha256":
		default:
			return nil, fmt.Errorf("unknown build downstream previous key")
		}
	}
	rel, ok := decodeJSONString(fields["rel"])
	if !ok || !releaseverify.ValidFrameworksRelease(rel) {
		return nil, fmt.Errorf("invalid build downstream previous release")
	}
	manifestSHA, ok := decodeJSONString(fields["manifest_sha256"])
	if !ok || !isLowerHex64(manifestSHA) {
		return nil, fmt.Errorf("invalid build downstream previous manifest digest")
	}
	identitySHA, ok := decodeJSONString(fields["identity_sha256"])
	if !ok || !isLowerHex64(identitySHA) {
		return nil, fmt.Errorf("invalid build downstream previous identity digest")
	}
	return &buildDownstreamPrevious{
		Rel:            rel,
		ManifestSHA256: manifestSHA,
		IdentitySHA256: identitySHA,
	}, nil
}
