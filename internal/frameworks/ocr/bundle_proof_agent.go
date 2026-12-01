package ocr

import (
	"bytes"
	"errors"
	"io"
	"path/filepath"
	"strconv"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/releaseverify"
)

func proofAgentCheck(vision, check bundleContents, path, visionKey, checkKey string, terms map[string]registry.OCRTerms, prefix *verifiedPrefix, sealed *sealedFileReader, evidenceRoot string) (*boundCheck, error) {
	v, m := vision.Vision, check.Check
	vr, vd, err := encodeVisionRecipe()
	if err != nil || v.Recipe.SHA256 != vd || v.Recipe.Size != int64(len(vr)) {
		return nil, errors.New("invalid vision recipe binding")
	}
	recipe, digest, err := encodeAgentCheckerRecipe()
	if err != nil || m.Recipe.SHA256 != digest || m.Recipe.Size != int64(len(recipe)) || m.TermsID != agentTermsID {
		return nil, errors.New("invalid agent recipe binding")
	}
	vk, err := (visionBundleKey{Code: v.Code, Version: v.Version, PDF: v.PDFSHA256, Recipe: v.Recipe.SHA256, Terms: v.TermsSHA256}).digest()
	if err != nil || vk != visionKey || m.Code != v.Code || m.Version != v.Version || m.PDFSHA256 != v.PDFSHA256 || m.VisionManifestSHA256 != hashLine(vision.Manifest) {
		return nil, errors.New("agent Vision binding mismatch")
	}
	termDigest, ok := captureTerm(terms, m.TermsID, "coding-agents")
	if !ok || termDigest != m.TermsSHA256 {
		return nil, errors.New("invalid agent terms")
	}
	term := terms[m.TermsID]
	start, err := time.Parse("2006-01-02", term.ApprovedOn)
	if err != nil {
		return nil, err
	}
	end, err := time.Parse("2006-01-02", term.ReviewUntil)
	if err != nil {
		return nil, err
	}
	end = end.AddDate(0, 0, 1)
	if prefix == nil || prefix.reference != m.Ledger || prefix.kind != "check" || prefix.key != checkKey || len(prefix.records) == 0 {
		return nil, errors.New("invalid agent prefix")
	}
	record := prefix.records[len(prefix.records)-1]
	if record.Kind != "agent_check" || record.CheckKey != checkKey || record.TermsID != m.TermsID || record.TermsDigest != m.TermsSHA256 || record.Evidence != m.Evidence.SHA256 {
		return nil, errors.New("agent record mismatch")
	}
	for _, r := range prefix.records[:len(prefix.records)-1] {
		if r.Kind == "agent_check" && r.CheckKey == checkKey {
			return nil, errors.New("duplicate agent completion")
		}
	}
	dir, err := releaseverify.OpenPrivateDirectory(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	read := func(dirPath string, name string, ref fileReference, limit int64) ([]byte, error) {
		d, e := releaseverify.OpenPrivateDirectory(dirPath)
		if e != nil {
			return nil, e
		}
		defer func() { _ = d.Close() }()
		var data []byte
		e = verifySourceMember(sealed, d, dirPath, name, ref, limit, func(r io.Reader) error { var x error; data, x = io.ReadAll(r); return x })
		return data, e
	}
	raw, err := read(path, "check.json", m.Evidence, 16*1024*1024)
	if err != nil {
		return nil, err
	}
	evidence, err := decodeAgentEvidence(raw, record.AgentRunID)
	if err != nil {
		return nil, errors.New("invalid agent evidence")
	}
	batches, err := read(path, "batches.json", *m.Batches, 1024*1024)
	if err != nil {
		return nil, err
	}
	replies := make([][]byte, len(m.Replies))
	for i, ref := range m.Replies {
		replies[i], err = read(filepath.Join(path, "replies"), strconv.Itoa(i+1)+".json", ref, 262144)
		if err != nil {
			return nil, err
		}
	}
	if sealed == nil {
		parent, e := releaseverify.OpenPrivateDirectory(filepath.Join(evidenceRoot, "agent-results"))
		if e != nil {
			return nil, e
		}
		if e = parent.Close(); e != nil {
			return nil, e
		}
		live, e := readAgentEvidenceDirectory(filepath.Join(evidenceRoot, "agent-results", record.AgentRunID), record.AgentRunID)
		if e != nil {
			return nil, e
		}
		liveBytes, e := encodeAgentEvidence(live)
		if e != nil || hashLine(liveBytes) != record.Evidence || !bytes.Equal(liveBytes, raw) {
			return nil, errors.New("agent live evidence mismatch")
		}
	}
	computed, encoded, err := recomputeAgentEvidence(record.AgentRunID, vision, m.TermsSHA256, batches, replies, evidence.Receipts, start, end)
	if err != nil || !bytes.Equal(raw, encoded) || computed.CheckKey != checkKey || computed.ModelID != record.ModelID {
		return nil, errors.New("agent evidence mismatch")
	}
	return newBoundCheck(m, hashLine(check.Manifest), &computed.Result), nil
}
