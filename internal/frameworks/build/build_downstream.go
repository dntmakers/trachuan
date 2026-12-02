package build

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"

	"danny.vn/trachuan/internal/frameworks/downstream"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/releaseverify"
	"github.com/jackc/pgx/v5"
)

const (
	downstreamIdentityOutput = "identity.jsonl"
	downstreamChangesOutput  = "changes.jsonl"
)

type buildDownstreamPrevious struct {
	Rel            string `json:"rel"`
	ManifestSHA256 string `json:"manifest_sha256"`
	IdentitySHA256 string `json:"identity_sha256"`
}

type buildDownstream struct {
	Version        int                      `json:"version"`
	IdentitySHA256 string                   `json:"identity_sha256"`
	ChangesSHA256  string                   `json:"changes_sha256"`
	Previous       *buildDownstreamPrevious `json:"previous"`
}

type downstreamProjector func(context.Context, *pgx.Conn, string) (downstream.Identity, error)

func resolveDownstreamProjector(project downstreamProjector) downstreamProjector {
	if project != nil {
		return project
	}
	return projectLoadedDatabase
}

func projectLoadedDatabase(ctx context.Context, conn *pgx.Conn, rel string) (downstream.Identity, error) {
	if conn == nil {
		return downstream.Identity{}, fmt.Errorf("database connection unavailable")
	}
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return downstream.Identity{}, hide("begin downstream projection", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	id, err := downstream.Project(ctx, tx, rel)
	if err != nil {
		return downstream.Identity{}, hide("project downstream identity", err)
	}
	if err = tx.Commit(ctx); err != nil {
		return downstream.Identity{}, hide("finish downstream projection", err)
	}
	return id, nil
}

func readFrozenPredecessor(frozen *snapshotParseInputs) (*downstream.Identity, *buildDownstreamPrevious, error) {
	identityBytes, err := frozen.read(previousIdentityInput, true)
	if err != nil {
		return nil, nil, err
	}
	manifestBytes, err := frozen.read(previousManifestInput, true)
	if err != nil {
		return nil, nil, err
	}
	if (identityBytes == nil) != (manifestBytes == nil) {
		return nil, nil, fmt.Errorf("incomplete frozen predecessor inputs")
	}
	if frozen.manifest.Recipe.Version == 4 {
		present := identityBytes != nil
		for _, key := range predecessorInputs() {
			if (frozen.manifest.Inputs[key] != nil) != present {
				return nil, nil, fmt.Errorf("incomplete frozen predecessor inputs")
			}
		}
	}
	if identityBytes == nil {
		return nil, nil, nil
	}
	previous, err := downstream.ReadIdentity(bytes.NewReader(identityBytes))
	if err != nil {
		return nil, nil, hide("read frozen previous identity", err)
	}
	if !releaseverify.ValidFrameworksRelease(previous.Header.Rel) {
		return nil, nil, fmt.Errorf("invalid frozen previous release")
	}
	binding := &buildDownstreamPrevious{
		Rel:            previous.Header.Rel,
		ManifestSHA256: digest(manifestBytes),
		IdentitySHA256: digest(identityBytes),
	}
	return &previous, binding, nil
}

func writeBuildDownstream(dir string, stage *stagedOutputs, previous *downstream.Identity, binding *buildDownstreamPrevious, current downstream.Identity) (*buildDownstream, error) {
	changes, err := downstream.Compare(previous, current)
	if err != nil {
		return nil, hide("compare downstream identity", err)
	}
	if binding == nil {
		if changes.Header.Previous != nil || !changes.Header.Baseline {
			return nil, fmt.Errorf("downstream previous binding mismatch")
		}
	} else {
		if changes.Header.Previous == nil || changes.Header.Baseline ||
			changes.Header.Previous.Rel != binding.Rel ||
			changes.Header.Previous.IdentitySHA256 != binding.IdentitySHA256 {
			return nil, fmt.Errorf("downstream previous binding mismatch")
		}
	}
	var idBuf bytes.Buffer
	if err = downstream.WriteIdentity(&idBuf, current); err != nil {
		return nil, hide("encode downstream identity", err)
	}
	var chBuf bytes.Buffer
	if err = downstream.WriteChanges(&chBuf, changes); err != nil {
		return nil, hide("encode downstream changes", err)
	}
	idBytes := idBuf.Bytes()
	chBytes := chBuf.Bytes()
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
	if _, err := steprecipe.CanonicalJSON(data); err != nil {
		return buildManifest{}, hide("decode build manifest", err)
	}
	if !isJSONObject(data) {
		return buildManifest{}, fmt.Errorf("invalid build manifest")
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil || root == nil {
		return buildManifest{}, fmt.Errorf("invalid build manifest")
	}
	for key := range root {
		switch key {
		case "dump", "recipe", "retrieval_recipe", "calibration_sha256", "case_counts", "downstream":
		default:
			return buildManifest{}, fmt.Errorf("invalid build manifest")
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
	var m buildManifest
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&m); err != nil {
		return buildManifest{}, hide("decode build manifest", err)
	}
	if _, err = dec.Token(); err != io.EOF {
		return buildManifest{}, fmt.Errorf("invalid build manifest")
	}
	m.Downstream = down
	return m, nil
}

func decodeBuildDownstream(raw json.RawMessage) (*buildDownstream, error) {
	if !isJSONObject(raw) {
		return nil, fmt.Errorf("invalid build downstream")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || len(fields) != 4 {
		return nil, fmt.Errorf("invalid build downstream")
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
		return nil, fmt.Errorf("invalid build downstream previous")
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
	if !isJSONObject(trimmed) {
		return nil, fmt.Errorf("invalid build downstream previous")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &fields); err != nil || len(fields) != 3 {
		return nil, fmt.Errorf("invalid build downstream previous")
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
