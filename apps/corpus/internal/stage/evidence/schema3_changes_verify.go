package evidence

import (
	"bufio"
	"fmt"
	"io"
	"os"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/internal/corpusdb"
	"danny.vn/trachuan/internal/releasechanges"
)

func inspectSchema3Changes(env stage.Env, run stage.Run, r io.Reader, bindings identityBindings, previous releasechange.VerifiedPredecessor) (*corpusdb.ProjectionResult, error) {
	var projection *corpusdb.ProjectionResult
	err := withSchema3PrivateFile(env, "evidence-changes-", func(staged *os.File) error {
		copied, err := io.Copy(staged, io.LimitReader(r, (1<<30)+1))
		if err != nil {
			return fmt.Errorf("stage changes: %w", err)
		}
		if copied > 1<<30 {
			return fmt.Errorf("changes exceed proof size limit")
		}
		if _, err = staged.Seek(0, io.SeekStart); err != nil {
			return err
		}
		scanner := bufio.NewScanner(staged)
		scanner.Buffer(make([]byte, 4096), lineLimit+1)
		line := 0
		for scanner.Scan() {
			line++
			if len(scanner.Bytes()) > lineLimit {
				return fmt.Errorf("changes line exceeds limit")
			}
			if err = releasechange.PreflightOptInProofJSON(scanner.Bytes()); err != nil {
				return fmt.Errorf("invalid changes line %d: %w", line, err)
			}
			if line == 1 {
				var got changesHeader
				if err = strictDecode(scanner.Bytes(), &got); err != nil {
					return fmt.Errorf("decode changes header: %w", err)
				}
				want := changesHeader{Schema: summarySchema, Bindings: changesBindings{IdentityBindings: bindings, PredecessorRel: previous.Rel, PredecessorIdentitySHA256: prefixedOrNone(previous.IdentitySHA256)}, Baseline: !previous.HasEvidence}
				if got != want {
					return fmt.Errorf("changes header differs from run")
				}
			}
		}
		if err = scanner.Err(); err != nil {
			return fmt.Errorf("read changes lines: %w", err)
		}
		if line == 0 {
			return fmt.Errorf("changes header is missing")
		}
		if _, err = staged.Seek(0, io.SeekStart); err != nil {
			return err
		}
		header, err := build.ProjectionHeader(run)
		if err != nil {
			return fmt.Errorf("projection header: %w", err)
		}
		hasher, err := releasechanges.NewHasher(header)
		if err != nil {
			return fmt.Errorf("projection hasher: %w", err)
		}
		if err = releasechange.ProjectStream(staged, hasher.Add); err != nil {
			return fmt.Errorf("project changes: %w", err)
		}
		projection = &corpusdb.ProjectionResult{Header: header, Digest: hasher.Sum(), Counts: hasher.Counts()}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return projection, nil
}
