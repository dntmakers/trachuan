package evidence

import (
	"context"
	"fmt"
	"io"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/internal/corpusdb"
)

const schema3EvidenceManifestLimit = int64(3*(64+2+1) + len(findingsFile) + len(identityFile) + len(changesFile))

func schema3MemberLimits() map[string]int64 {
	return map[string]int64{findingsFile: 16 << 20, identityFile: releasechange.IdentitySizeLimit, changesFile: 1 << 30}
}

type schema3SidecarProof struct {
	IdentitySHA256 string
	ChangesSHA256  string
	Projection     *corpusdb.ProjectionResult
}

func consumeSchema3Artifact(ctx context.Context, env stage.Env, run stage.Run, dir, manifestHash string, authorities schema3Authorities, previous *releasechange.VerifiedPredecessor, verifyFinal bool, afterMember func(string) error) ([]byte, schema3SidecarProof, error) {
	if previous == nil || !previous.Verified() || previous.State != "signed" || authorities.Country != run.Country || authorities.Rel != run.Rel {
		return nil, schema3SidecarProof{}, fmt.Errorf("verified signed predecessor and run authorities are required")
	}
	loaded, err := releasechange.LoadVerifiedPredecessor(ctx, env.Artifacts, run)
	if err != nil {
		return nil, schema3SidecarProof{}, fmt.Errorf("reload predecessor: %w", err)
	}
	if !loaded.Verified() || loaded.Proof() != previous.Proof() || loaded.Rel != authorities.SelectedPredecessor {
		return nil, schema3SidecarProof{}, fmt.Errorf("predecessor differs from committed proof")
	}
	wantIdentity := identityBindings{Rel: run.Rel, DumpSHA256: authorities.Bindings.DumpSHA256, BuildArtifactSHA256: authorities.Bindings.BuildArtifactSHA256, ReportSHA256: authorities.Bindings.ReportSHA256}
	var findings []byte
	var provisional schema3SidecarProof
	var identity releasechange.ValidatedIdentity
	verify := artifact.VerifyArtifactBoundedStream
	if verifyFinal {
		verify = artifact.VerifyArtifactBoundedStreamFinal
	}
	err = verify(ctx, dir, manifestHash, schema3EvidenceManifestLimit, schema3MemberLimits(), func(name, digest string, r io.Reader) error {
		switch name {
		case findingsFile:
			var readErr error
			findings, readErr = io.ReadAll(io.LimitReader(r, (16<<20)+1))
			if readErr != nil {
				return readErr
			}
			if len(findings) > 16<<20 {
				return fmt.Errorf("findings exceed proof size limit")
			}
		case identityFile:
			var readErr error
			identity, readErr = releasechange.ValidateIdentityStream(r)
			if readErr != nil {
				return readErr
			}
			if !identity.Validated() || identity.SHA256() != digest || identity.Header().Schema != summarySchema || identity.Header().Bindings != wantIdentity {
				return fmt.Errorf("current identity binding or digest differs")
			}
			provisional.IdentitySHA256 = digest
		case changesFile:
			var readErr error
			provisional.Projection, readErr = inspectSchema3Changes(env, run, r, wantIdentity, loaded)
			if readErr != nil {
				return readErr
			}
			provisional.ChangesSHA256 = digest
		default:
			return fmt.Errorf("unexpected evidence member")
		}
		if afterMember != nil {
			return afterMember(name)
		}
		return nil
	})
	if err != nil {
		return nil, schema3SidecarProof{}, fmt.Errorf("verify evidence artifact: %w", err)
	}
	if findings == nil || provisional.IdentitySHA256 == "" || provisional.ChangesSHA256 == "" || provisional.Projection == nil {
		return nil, schema3SidecarProof{}, fmt.Errorf("evidence artifact member missing")
	}
	if authorities.BuildRecord.SchemaVersion >= 9 {
		if err = build.CompareProjection(authorities.BuildRecord, provisional.Projection.Header, *provisional.Projection); err != nil {
			return nil, schema3SidecarProof{}, fmt.Errorf("changes projection differs from build: %w", err)
		}
	}
	return findings, provisional, nil
}

func verifySchema3SidecarStreams(ctx context.Context, env stage.Env, run stage.Run, dir, manifestHash string, authorities schema3Authorities, previous *releasechange.VerifiedPredecessor) (schema3SidecarProof, error) {
	_, proof, err := consumeSchema3Artifact(ctx, env, run, dir, manifestHash, authorities, previous, false, nil)
	return proof, err
}
