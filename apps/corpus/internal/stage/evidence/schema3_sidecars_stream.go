package evidence

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
)

type schema3BoundedWriter struct {
	writer         io.Writer
	written, limit int64
}

func (w *schema3BoundedWriter) Write(data []byte) (int, error) {
	if int64(len(data)) > w.limit-w.written {
		return 0, fmt.Errorf("evidence sidecar exceeds size limit")
	}
	n, err := w.writer.Write(data)
	w.written += int64(n)
	return n, err
}

func withSchema3CurrentIdentity(ctx context.Context, env stage.Env, run stage.Run, authorities schema3Authorities, m members, src summarySource, consume func(io.ReaderAt, int64) error) error {
	return withSchema3PrivateFile(env, "evidence-current-", func(file *os.File) error {
		bindings := identityBindings{Rel: run.Rel, DumpSHA256: authorities.Bindings.DumpSHA256, BuildArtifactSHA256: authorities.Bindings.BuildArtifactSHA256, ReportSHA256: authorities.Bindings.ReportSHA256}
		writer := &schema3BoundedWriter{writer: file, limit: releasechange.IdentitySizeLimit}
		if err := writeIdentity(ctx, writer, src, m, bindings); err != nil {
			return fmt.Errorf("write current identity: %w", err)
		}
		if err := file.Sync(); err != nil {
			return fmt.Errorf("sync current identity: %w", err)
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return fmt.Errorf("seek current identity: %w", err)
		}
		checked, err := releasechange.ValidateIdentityStream(file)
		if err != nil {
			return fmt.Errorf("validate current identity: %w", err)
		}
		if checked.Header().Bindings != bindings || checked.Bytes() != writer.written {
			return fmt.Errorf("current identity binding or size differs")
		}
		return consume(file, checked.Bytes())
	})
}

func writeSchema3Sidecars(ctx context.Context, env stage.Env, run stage.Run, dir string, authorities schema3Authorities, previous *releasechange.VerifiedPredecessor, m members, src summarySource) error {
	return withSchema3PredecessorIdentity(ctx, env, run, previous, func(prior io.ReaderAt, priorSize int64) error {
		return withSchema3CurrentIdentity(ctx, env, run, authorities, m, src, func(current io.ReaderAt, currentSize int64) error {
			if err := writeFile(filepath.Join(dir, identityFile), func(w io.Writer) error {
				_, copyErr := io.Copy(w, io.NewSectionReader(current, 0, currentSize))
				return copyErr
			}); err != nil {
				return err
			}
			identity := identityBindings{Rel: run.Rel, DumpSHA256: authorities.Bindings.DumpSHA256, BuildArtifactSHA256: authorities.Bindings.BuildArtifactSHA256, ReportSHA256: authorities.Bindings.ReportSHA256}
			bindings := changesBindings{IdentityBindings: identity, PredecessorRel: previous.Rel, PredecessorIdentitySHA256: prefixedOrNone(previous.IdentitySHA256)}
			return writeFile(filepath.Join(dir, changesFile), func(w io.Writer) error {
				bounded := &schema3BoundedWriter{writer: w, limit: 1 << 30}
				return releasechange.WriteChanges(bounded, releasechange.ChangeInputs{CurrentReader: current, CurrentSize: currentSize, PredecessorReader: prior, PredecessorSize: priorSize, Members: m, Bindings: bindings, CheckCurrentBindings: true})
			})
		})
	})
}
