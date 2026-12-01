package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strconv"

	"danny.vn/trachuan/internal/releaseverify"
)

func (s *ledgerSequence) publishAgentCheckBundle(run, key string, files map[string][]byte) error {
	if s == nil || s.ledger == nil || s.ledger.lock == nil || !validHex(run, 32) || !validHex(key, 64) {
		return errors.New("invalid agent bundle identity")
	}
	if err := s.ledger.verifyState(s.ledger.head, len(s.ledger.records), s.ledger.head, uint64(len(s.ledger.records)-1)); err != nil {
		return err
	}
	parent := filepath.Join(s.ledger.work, "ocr")
	for _, name := range []string{"agent-bundles", "vision_check", key} {
		var err error
		parent, err = s.ensureChildDirectory(parent, name)
		if err != nil {
			return err
		}
	}
	return s.publishBundleInParent(parent, "check", run, files, nil)
}

func (s *ledgerSequence) publishAgent(run, visionKey string, bundle bundleContents, batches []byte) error {
	if !validHex(run, 32) {
		return errors.New("invalid agent run")
	}
	current, err := readBundle(s.ledger.work, "vision", visionKey)
	if err != nil {
		return err
	}
	if !bytes.Equal(current.Manifest, bundle.Manifest) || current.InputSHA256 != bundle.InputSHA256 {
		return errors.New("vision bundle changed")
	}
	var parsed agentBatches
	if json.Unmarshal(batches, &parsed) != nil || parsed.RunID != run || parsed.VisionManifestSHA256 != hashLine(bundle.Manifest) || len(parsed.Batches) != (len(current.Pages)+7)/8 {
		return errors.New("invalid agent batches")
	}
	canonical, _, err := encodeAgentBatches(run, current, parsed.RecipeSHA256, parsed.TermsID, parsed.TermsSHA256)
	if err != nil || !bytes.Equal(canonical, batches) {
		return errors.New("invalid agent batches")
	}
	edition, err := json.Marshal(struct {
		Code    string `json:"code"`
		Version string `json:"version"`
	}{current.Vision.Code, current.Vision.Version})
	if err != nil {
		return err
	}
	handoff, err := encodeAgentHandoff(parsed)
	if err != nil {
		return err
	}
	files := map[string][]byte{"instruction.txt": []byte(Instruction), "schema.json": []byte(Schema), "edition.json": edition, "batches.json": batches, "handoff.json": handoff}
	dir, err := releaseverify.OpenPrivateDirectory(filepath.Join(s.ledger.work, "ocr", "vision", visionKey, "images"))
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	for i, page := range current.Pages {
		f, e := openPrivateAt(dir, strconv.Itoa(i+1)+".jpg")
		if e != nil {
			return e
		}
		data, e := io.ReadAll(io.LimitReader(f, maxPageBytes+1))
		_ = f.Close()
		if e != nil {
			return e
		}
		ref := current.Vision.Images[i]
		if int64(len(data)) != ref.Size || hashLine(data) != ref.SHA256 {
			return errors.New("vision image changed")
		}
		prefix := "batches/" + strconv.Itoa(i/8+1) + "/"
		number := strconv.Itoa(i%8 + 1)
		files[prefix+number+".jpg"] = data
		files[prefix+number+".txt"] = []byte(page.Text)
		files[prefix+"reply.json"] = []byte{}
	}
	return s.publishBundle("agent", run, files)
}
