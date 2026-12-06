package fetch

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
)

type componentContextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r *componentContextReader) Read(data []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.reader.Read(data)
	if cancel := r.ctx.Err(); cancel != nil {
		return n, cancel
	}
	return n, err
}

func verifyOversizeTranscription(member json.RawMessage, selection verifiedComponentSelection, document *Document, dir, manifest string) error {
	return verifyOversizeTranscriptionContext(context.Background(), member, selection, document, dir, manifest)
}

func verifyOversizeTranscriptionContext(ctx context.Context, member json.RawMessage, selection verifiedComponentSelection, document *Document, dir, manifest string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	entry, err := bodyObject(member, "role", "source_name", "fields", "content_sha256")
	if err != nil {
		return err
	}
	var role, name string
	if bodyRequired(entry, "role", &role) != nil || role != "transcription" || bodyRequired(entry, "source_name", &name) != nil || name != selection.FileName || string(entry["content_sha256"]) != "null" {
		return fmt.Errorf("invalid unread transcription")
	}
	fields, err := bodyObject(entry["fields"], "Name", "SHA256", "Size")
	if err != nil {
		return err
	}
	var fileName, digest string
	var declared int64
	if bodyRequired(fields, "Name", &fileName) != nil || fileName != name || bodyRequired(fields, "SHA256", &digest) != nil || digest != selection.FileSHA256 || bodyRequired(fields, "Size", &declared) != nil || declared < 0 {
		return fmt.Errorf("invalid transcription identity")
	}
	found := false
	for _, file := range document.Files {
		if file.Name == name && file.SHA256 == digest && file.Size == declared {
			found = true
		}
	}
	if !found {
		return fmt.Errorf("transcription record mismatch")
	}
	var actual int64
	listed, verified, err := artifact.StreamVerifiedMemberExtent(ctx, dir, filepath.Join("files", digest), manifest, ComponentFetchManifestLimit, func(reader io.Reader) error {
		var readErr error
		actual, readErr = io.Copy(io.Discard, &componentContextReader{ctx: ctx, reader: reader})
		return readErr
	})
	if err != nil {
		return fmt.Errorf("verify transcription: %w", err)
	}
	if !listed || verified != digest || (actual <= 50_000_000 && declared <= 50_000_000) {
		return fmt.Errorf("transcription is not verified oversized")
	}
	return ctx.Err()
}
