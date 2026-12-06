package evidence

import (
	"context"
	"fmt"
	"io"
	"os"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
)

func withSchema3PredecessorIdentity(ctx context.Context, env stage.Env, run stage.Run, previous *releasechange.VerifiedPredecessor, consume func(io.ReaderAt, int64) error) error {
	if previous == nil || !previous.Verified() || previous.State != "signed" || consume == nil {
		return fmt.Errorf("verified signed predecessor is required")
	}
	loaded, err := releasechange.LoadVerifiedPredecessor(ctx, env.Artifacts, run)
	if err != nil {
		return fmt.Errorf("reload committed predecessor: %w", err)
	}
	if !loaded.Verified() || loaded.State != "signed" || loaded.Proof() != previous.Proof() {
		return fmt.Errorf("committed predecessor proof differs")
	}
	return withPinnedSchema3Identity(ctx, env, run, loaded, consume)
}

func withPinnedSchema3Identity(ctx context.Context, env stage.Env, run stage.Run, previous releasechange.VerifiedPredecessor, consume func(io.ReaderAt, int64) error) (err error) {
	if !previous.Verified() || previous.State != "signed" || consume == nil || run.Snapshot.PredecessorProof == nil || previous.Proof() != *run.Snapshot.PredecessorProof {
		return fmt.Errorf("committed signed predecessor proof is required")
	}
	if err = releasechange.CheckSnapshotProofConsistency(run.Country, run.Rel, run.Snapshot); err != nil {
		return err
	}
	if !previous.HasEvidence {
		return consume(nil, 0)
	}
	if previous.Manifest == nil {
		return fmt.Errorf("signed predecessor manifest is unavailable")
	}
	return withSchema3PrivateFile(env, "evidence-predecessor-", func(file *os.File) error {
		proof := previous.Proof()
		capsuleDir := env.Artifacts.Abs(run.Snapshot.PreviousReport.Path)
		var provisional releasechange.ValidatedIdentity
		listed, digest, streamErr := artifact.StreamVerifiedMemberBounded(ctx, capsuleDir, releasechange.PredecessorIdentityFile, proof.ArtifactSHA256, 1024, releasechange.IdentitySizeLimit, func(r io.Reader) error {
			var validationErr error
			provisional, validationErr = releasechange.ValidateIdentityStream(io.TeeReader(r, file))
			return validationErr
		})
		if streamErr != nil {
			return fmt.Errorf("verify signed predecessor identity: %w", streamErr)
		}
		if !listed || digest != proof.IdentitySHA256 || !provisional.Validated() || provisional.SHA256() != proof.IdentitySHA256 {
			return fmt.Errorf("promised predecessor identity is missing or mismatched")
		}
		if bindErr := releasechange.CheckIdentityBindings(provisional, *previous.Manifest); bindErr != nil {
			return bindErr
		}
		if syncErr := file.Sync(); syncErr != nil {
			return fmt.Errorf("sync predecessor staging file: %w", syncErr)
		}
		info, statErr := file.Stat()
		if statErr != nil {
			return fmt.Errorf("stat staged predecessor identity: %w", statErr)
		}
		if info.Size() != provisional.Bytes() {
			return fmt.Errorf("staged predecessor identity size differs")
		}
		return consume(file, info.Size())
	})
}
