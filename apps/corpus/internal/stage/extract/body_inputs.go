package extract

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"danny.vn/trachuan/internal/releasechanges"
)

type bodyInputMember struct {
	Role          string         `json:"role"`
	SourceName    string         `json:"source_name"`
	Fields        map[string]any `json:"fields"`
	ContentSHA256 *string        `json:"content_sha256"`
}

type bodyInputDigest struct {
	SHA256 string `json:"sha256"`
}

type bodyInputOCR struct {
	Engine      string `json:"engine"`
	TextSHA256  string `json:"text_sha256"`
	CheckSHA256 string `json:"check_sha256"`
}

type bodyInputs struct {
	Members    []bodyInputMember `json:"members"`
	Candidates []bodyInputMember `json:"candidates"`
	OCR        *bodyInputOCR     `json:"ocr"`
	Waiver     *bodyInputDigest  `json:"waiver"`
	Mismatch   *bodyInputDigest  `json:"mismatch"`
}

func canonicalBodyObject(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("encode body object: %w", err)
	}
	return releasechanges.CanonicalPayload(data)
}

func bodyObjectDigest(value any) (*bodyInputDigest, error) {
	encoded, err := canonicalBodyObject(value)
	if err != nil {
		return nil, err
	}
	return &bodyInputDigest{SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(encoded)))}, nil
}

func bodyMismatchDigest(key, reason string) (*bodyInputDigest, error) {
	return bodyObjectDigest(map[string]string{"key": key, "reason": reason})
}

func bodyInputsForSelection(key string, selected selection, verified map[string]string, waiver *Waiver) (bodyInputs, error) {
	out := bodyInputs{Members: []bodyInputMember{}, Candidates: []bodyInputMember{}}
	trace := selected.bodyTrace
	for _, name := range trace.metadata {
		if !validSelectionHash(verified[name]) {
			return out, fmt.Errorf("unverified metadata %q", name)
		}
		out.Members = append(out.Members, bodyInputMember{Role: "metadata", SourceName: name, Fields: trace.metadataFields})
	}
	if trace.tree {
		digest := verified["tree.json"]
		if !validSelectionHash(digest) {
			return out, fmt.Errorf("unverified tree")
		}
		out.Members = append(out.Members, bodyInputMember{Role: "tree", SourceName: "tree.json", Fields: map[string]any{}, ContentSHA256: &digest})
	}
	for _, file := range trace.transcriptions {
		fields := map[string]any{"Name": file.Name, "SHA256": file.SHA256, "Size": file.Size}
		entry := bodyInputMember{Role: "transcription", SourceName: file.Name, Fields: fields}
		out.Candidates = append(out.Candidates, entry)
		if slices.Contains(trace.textRead, file) {
			if verified["files/"+file.SHA256] != file.SHA256 || !validSelectionHash(file.SHA256) {
				return out, fmt.Errorf("unverified transcription %q", file.Name)
			}
			digest := file.SHA256
			entry.ContentSHA256 = &digest
		}
		out.Members = append(out.Members, entry)
	}
	pdfFound := false
	for _, file := range trace.pdfs {
		entry := bodyInputMember{Role: "pdf", SourceName: file.Name, Fields: map[string]any{"Name": file.Name, "SHA256": file.SHA256}}
		out.Candidates = append(out.Candidates, entry)
		if selected.entry != nil && selected.hash == file.SHA256 && selected.name == file.Name {
			if verified["files/"+file.SHA256] != file.SHA256 || !validSelectionHash(file.SHA256) {
				return out, fmt.Errorf("unverified PDF %q", file.Name)
			}
			digest := file.SHA256
			entry.ContentSHA256 = &digest
			out.Members = append(out.Members, entry)
			pdfFound = true
		}
	}
	for _, file := range trace.unsupported {
		out.Candidates = append(out.Candidates, bodyInputMember{Role: "unsupported", SourceName: file.Name, Fields: map[string]any{"Name": file.Name}})
	}
	if selected.entry != nil {
		if !pdfFound || selected.entry.Check == nil || !validSelectionHash(selected.entry.Text.TextSha256) || !validSelectionHash(selected.entry.Check.ResultSha256) || selected.entry.Text.EngineID == "" {
			return out, fmt.Errorf("invalid OCR identity")
		}
		out.OCR = &bodyInputOCR{Engine: selected.entry.Text.EngineID, TextSHA256: selected.entry.Text.TextSha256, CheckSHA256: selected.entry.Check.ResultSha256}
	}
	var err error
	if waiver != nil {
		if waiver.Key != key {
			return out, fmt.Errorf("waiver key mismatch")
		}
		out.Waiver, err = bodyObjectDigest(waiver)
		if err != nil {
			return out, err
		}
	}
	if reason := manualMismatches()[key]; reason != "" {
		out.Mismatch, err = bodyMismatchDigest(key, reason)
		if err != nil {
			return out, err
		}
	}
	for _, entries := range [][]bodyInputMember{out.Members, out.Candidates} {
		slices.SortFunc(entries, func(a, b bodyInputMember) int {
			roles := map[string]int{"metadata": 0, "tree": 1, "transcription": 2, "pdf": 3, "unsupported": 4}
			if roles[a.Role] != roles[b.Role] {
				return roles[a.Role] - roles[b.Role]
			}
			return strings.Compare(a.SourceName, b.SourceName)
		})
		for i := 1; i < len(entries); i++ {
			if entries[i].Role == entries[i-1].Role && entries[i].SourceName == entries[i-1].SourceName {
				return out, fmt.Errorf("duplicate body input %s %q", entries[i].Role, entries[i].SourceName)
			}
		}
	}
	if err = validateBodyInputs(out); err != nil {
		return out, err
	}
	return out, nil
}
