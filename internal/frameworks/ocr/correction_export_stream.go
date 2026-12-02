package ocr

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"danny.vn/trachuan/internal/releaseverify"
)

type exportPage struct {
	batch     int
	local     int
	physical  int
	image     fileReference
	text      fileReference
	textValue string
}
type exportStage struct {
	imagePath  string
	pages      []exportPage
	references map[string]fileReference
	streams    []exportStream
}

func (s *ledgerSequence) publishExport(kind, run string, files map[string][]byte, export *exportStage) error {
	parent, err := s.bundleParent(kind, run)
	if err != nil {
		return err
	}
	return s.publishBundleInParentExport(parent, kind, run, files, nil, export)
}
func (s *ledgerSequence) writeExportPages(stage *os.File, stagePath string, tracked *createdStage, export *exportStage) error {
	source, err := releaseverify.OpenPrivateDirectory(export.imagePath)
	if err != nil {
		return err
	}
	defer func() { _ = source.Close() }()
	for _, p := range export.pages {
		batches, err := tracked.directory(stage, stagePath, "batches", "batches")
		if err != nil {
			return err
		}
		batchName := strconv.Itoa(p.batch)
		batchPath := filepath.Join(stagePath, "batches")
		batch, err := tracked.directory(batches, batchPath, batchName, "batches/"+batchName)
		_ = batches.Close()
		if err != nil {
			return err
		}
		if err = sameBundleDevice(s.bundleDevice, s.ledger.file, batch); err != nil {
			_ = batch.Close()
			return err
		}
		prefix := "batches/" + batchName + "/" + strconv.Itoa(p.local)
		image, err := readPrivateAt(source, strconv.Itoa(p.physical)+".jpg", maxPageBytes)
		if err == nil && (int64(len(image)) != p.image.Size || hashLine(image) != p.image.SHA256) {
			err = errors.New("vision image changed")
		}
		if err == nil {
			err = s.writeExclusiveTracked(batch, strconv.Itoa(p.local)+".jpg", image, func(f *os.File) error { return tracked.record(prefix+".jpg", f, false) })
		}
		if err == nil && (int64(len(p.textValue)) != p.text.Size || hashLine([]byte(p.textValue)) != p.text.SHA256) {
			err = errors.New("vision text changed")
		}
		if err == nil {
			err = s.writeExclusiveTracked(batch, strconv.Itoa(p.local)+".txt", []byte(p.textValue), func(f *os.File) error { return tracked.record(prefix+".txt", f, false) })
		}
		_ = batch.Close()
		if err != nil {
			return err
		}
	}
	return verifyDirectoryIdentity(export.imagePath, source)
}
func (n *stageNode) verifyExportBytes(parent *os.File, path string, files map[string][]byte, refs map[string]fileReference) error {
	f, err := n.open(parent)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if !n.dir {
		if ref, ok := refs[path]; ok {
			h := sha256.New()
			count, e := io.Copy(h, io.LimitReader(f, ref.Size+1))
			if e != nil {
				return e
			}
			if count != ref.Size || hex.EncodeToString(h.Sum(nil)) != ref.SHA256 {
				return errors.New("export stage member changed")
			}
			return nil
		}
		data, ok := files[path]
		if !ok {
			return errors.New("unexpected stage file")
		}
		got, e := io.ReadAll(io.LimitReader(f, int64(len(data))+1))
		if e != nil {
			return e
		}
		if !bytes.Equal(got, data) {
			return errors.New("stage file changed")
		}
		return nil
	}
	for _, child := range n.children {
		name := child.name
		if path != "" {
			name = path + "/" + name
		}
		if err = child.verifyExportBytes(f, name, files, refs); err != nil {
			return err
		}
	}
	return nil
}
