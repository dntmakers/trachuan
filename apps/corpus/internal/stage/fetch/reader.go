package fetch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
)

type Document struct {
	Key, Number, Title, DocType, Issuer, IssueDate, EffFrom, EffTo string
	StatusCode, StatusName                                         string
	IsConsolidated                                                 bool
	SourceURL                                                      *string
	Files                                                          []DocumentFile
}

type DocumentFile struct {
	Name, SHA256 string
	Size         int64
}

func ReadDocument(dir, key string) (Document, error) {
	read := func(name string) ([]byte, error) { return os.ReadFile(filepath.Join(dir, name)) }
	return readDocument(key, read, func() (secondaryDocument, []secondaryFile, error) { return readSecondary(dir) })
}

const ComponentFetchManifestLimit int64 = 1 << 20

func ReadVerifiedDocument(ctx context.Context, dir, key, manifestHash, contract string) (Document, error) {
	manifestLimit := int64(-1)
	switch contract {
	case stage.ExtractRecordComponents:
	case stage.ExtractRecordComponentsV2:
		manifestLimit = ComponentFetchManifestLimit
	default:
		return Document{}, fmt.Errorf("invalid extract record contract")
	}
	return readVerifiedDocumentLimits(ctx, dir, key, manifestHash, manifestLimit, -1)
}

func readVerifiedDocumentLimits(ctx context.Context, dir, key, manifestHash string, manifestLimit, metadataLimit int64) (Document, error) {
	if ctx == nil {
		return Document{}, fmt.Errorf("missing context")
	}
	var incompatible []string
	if strings.HasPrefix(key, "vn:vbpl:") {
		incompatible = []string{"document.json", "metadata.json"}
	} else if strings.HasPrefix(key, "vn:chinhphu:") {
		incompatible = []string{"detail.json", "tree.json", "diagram.json"}
	}
	for _, name := range incompatible {
		if err := ctx.Err(); err != nil {
			return Document{}, err
		}
		listed, _, err := artifact.StreamVerifiedMemberExtent(ctx, dir, name, manifestHash, manifestLimit, func(io.Reader) error { return fmt.Errorf("mixed fetch formats") })
		if err != nil {
			return Document{}, fmt.Errorf("check fetch format: %w", err)
		}
		if listed {
			return Document{}, fmt.Errorf("mixed fetch formats")
		}
	}
	read := func(name string) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		listed, _, data, err := artifact.ReadVerifiedMemberBounded(ctx, dir, name, manifestHash, manifestLimit, metadataLimit)
		if err != nil {
			return nil, err
		}
		if !listed {
			return nil, fmt.Errorf("missing metadata: %s", name)
		}
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		return data, nil
	}
	verify := func(name, expected string, size int64) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		var count int64
		listed, digest, err := artifact.StreamVerifiedMemberExtent(ctx, dir, name, manifestHash, manifestLimit, func(r io.Reader) error {
			source := r
			if size >= 0 && size < int64(^uint64(0)>>1) {
				source = io.LimitReader(source, size+1)
			}
			var copyErr error
			count, copyErr = io.Copy(io.Discard, source)
			if copyErr == nil && size >= 0 && count != size {
				return fmt.Errorf("member size mismatch: %s", name)
			}
			return copyErr
		})
		if err != nil {
			return err
		}
		if !listed || digest != expected || (size >= 0 && count != size) {
			return fmt.Errorf("member digest or size mismatch: %s", name)
		}
		return ctx.Err()
	}
	doc, err := readDocument(key, read, func() (secondaryDocument, []secondaryFile, error) { return readSecondaryMembers(dir, read, verify) })
	if err != nil {
		return Document{}, err
	}
	if strings.HasPrefix(key, "vn:vbpl:") {
		for _, f := range doc.Files {
			if len(f.SHA256) != 64 || strings.Trim(f.SHA256, "0123456789abcdef") != "" {
				return Document{}, fmt.Errorf("invalid file descriptor")
			}
			if err = verify(filepath.Join("files", f.SHA256), f.SHA256, -1); err != nil {
				return Document{}, fmt.Errorf("verify file: %w", err)
			}
		}
	}
	return doc, nil
}

func readDocument(key string, read func(string) ([]byte, error), secondary func() (secondaryDocument, []secondaryFile, error)) (Document, error) {
	parts := strings.SplitN(key, ":", 3)
	if len(parts) != 3 || parts[0] != "vn" || parts[2] == "" {
		return Document{}, fmt.Errorf("invalid document key")
	}
	if parts[1] == "chinhphu" {
		d, files, err := secondary()
		if err != nil {
			return Document{}, fmt.Errorf("read secondary bundle: %w", err)
		}
		if d.Key != key {
			return Document{}, fmt.Errorf("fetch identity mismatch")
		}
		out := Document{Key: d.Key, Number: d.Number, Title: d.Title, DocType: d.DocType, Issuer: d.Issuer, IssueDate: d.IssueDate, EffFrom: d.EffFrom, EffTo: d.EffTo, StatusCode: d.StatusCode, StatusName: d.StatusName, IsConsolidated: d.IsConsolidated, SourceURL: d.SourceURL}
		for _, f := range files {
			out.Files = append(out.Files, DocumentFile{Name: f.Name, SHA256: f.SHA256, Size: f.Size})
		}
		return out, nil
	}
	if parts[1] != "vbpl" {
		return Document{}, fmt.Errorf("unsupported fetch source %q", parts[1])
	}
	var detail detailEnvelope
	var files []file
	for _, entry := range []struct {
		name string
		dst  any
	}{{"detail.json", &detail}, {"files.json", &files}} {
		data, err := read(entry.name)
		if err != nil {
			return Document{}, fmt.Errorf("read %s: %w", entry.name, err)
		}
		if err = json.Unmarshal(data, entry.dst); err != nil {
			return Document{}, fmt.Errorf("decode %s: %w", entry.name, err)
		}
	}
	d := detail.Data
	if "vn:vbpl:"+d.ID != key {
		return Document{}, fmt.Errorf("fetch identity mismatch")
	}
	out := Document{Key: key, Number: d.DocNum, Title: d.Title, DocType: d.DocType.Name, Issuer: d.AgencyName, IssueDate: d.IssueDate, EffFrom: d.EffFrom, EffTo: d.EffTo, StatusCode: d.EffStatus.Code, StatusName: d.EffStatus.Name, IsConsolidated: d.IsConsolidatedDocument}
	if url := vbplSourceURL(d.ID); url != "" {
		out.SourceURL = &url
	}
	for _, f := range files {
		out.Files = append(out.Files, DocumentFile(f))
	}
	return out, nil
}

func ExtractInputHash(fetchHash, source string, details ...string) string {
	if source == "source_tree" {
		return fetchHash
	}
	if source == "ocr" && len(details) == 2 {
		return stage.RecipeHash("extract-input", "1", fetchHash, source, details[0], details[1])
	}
	if source == "none" && len(details) == 1 {
		return stage.RecipeHash("extract-input", "1", fetchHash, source, "absent", details[0])
	}
	if source == "none" || source == "ocr" {
		return stage.RecipeHash("extract-input", "1", fetchHash, source, "absent")
	}
	return stage.RecipeHash("extract-input", "1", fetchHash, source)
}

func CheckExtractLineage(dir, fetchHash, inputHash string) error {
	data, err := os.ReadFile(filepath.Join(dir, "text.json"))
	if errors.Is(err, os.ErrNotExist) {
		if inputHash == fetchHash {
			return nil
		}
		return fmt.Errorf("artifact input hash mismatch")
	}
	if err != nil {
		return fmt.Errorf("read extract text record: %w", err)
	}
	var record struct {
		TextSource   string `json:"text_source"`
		TextSHA256   string `json:"text_sha256"`
		ResultSHA256 string `json:"result_sha256"`
		Gap          string `json:"gap"`
	}
	if err = json.Unmarshal(data, &record); err != nil {
		return fmt.Errorf("decode extract text record: %w", err)
	}
	switch record.TextSource {
	case "none", "html_transcription", "source_tree", "ocr":
	default:
		return fmt.Errorf("invalid text source %q", record.TextSource)
	}
	expected := ExtractInputHash(fetchHash, record.TextSource)
	if record.TextSource == "none" {
		switch record.Gap {
		case "needs_ocr", "text_source_ambiguous", "file_format_unsupported", "no_text_source", "ocr_rejected", "ocr_label_flagged", "text_number_mismatch":
		default:
			return fmt.Errorf("invalid absent text gap %q", record.Gap)
		}
		expected = ExtractInputHash(fetchHash, "none", record.Gap)
	}
	if record.TextSource == "ocr" {
		if len(record.TextSHA256) != 64 || len(record.ResultSHA256) != 64 || strings.Trim(record.TextSHA256+record.ResultSHA256, "0123456789abcdef") != "" {
			return fmt.Errorf("invalid OCR lineage hashes")
		}
		expected = ExtractInputHash(fetchHash, "ocr", record.TextSHA256, record.ResultSHA256)
	}
	if expected != inputHash {
		return fmt.Errorf("artifact input hash mismatch")
	}
	return nil
}
