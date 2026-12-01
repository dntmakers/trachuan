package ocr

import (
	"errors"
	"os"
	"path/filepath"

	"danny.vn/trachuan/internal/releaseverify"
)

type publishedAgentDirectory struct {
	parentPath string
	parent     *os.File
	node       *stageNode
	files      map[string][]byte
}

func inspectPublishedAgent(s *ledgerSequence, parentPath, name string, shape stageShape, files map[string][]byte) (*publishedAgentDirectory, error) {
	parent, err := releaseverify.OpenPrivateDirectory(parentPath)
	if err != nil {
		return nil, err
	}
	node, err := inspectStageNode(parent, s.ledger.file, s.bundleDevice, name, "", shape)
	if err != nil {
		_ = parent.Close()
		return nil, err
	}
	expected := make(map[string]bool, len(files))
	for name := range files {
		expected[name] = true
	}
	if err = node.exact("", expected); err != nil {
		_ = parent.Close()
		return nil, err
	}
	p := &publishedAgentDirectory{parentPath: parentPath, parent: parent, node: node, files: files}
	if err = p.verify(); err != nil {
		_ = parent.Close()
		return nil, err
	}
	return p, nil
}

func (p *publishedAgentDirectory) verify() error {
	return errors.Join(verifyDirectoryIdentity(p.parentPath, p.parent), p.node.verify(p.parent), p.node.verifyBytes(p.parent, "", p.files))
}

func (s *ledgerSequence) syncAgentAncestors(key string) error {
	root := filepath.Join(s.ledger.work, "ocr")
	for _, path := range []string{root, filepath.Join(root, "agent-results"), filepath.Join(root, "agent-bundles"), filepath.Join(root, "agent-bundles", "vision_check"), filepath.Join(root, "agent-bundles", "vision_check", key)} {
		dir, err := releaseverify.OpenPrivateDirectory(path)
		if err != nil {
			return err
		}
		err = errors.Join(syncDirectory(dir), dir.Close())
		if err != nil {
			return err
		}
	}
	return syncFile(s.ledger.file)
}
