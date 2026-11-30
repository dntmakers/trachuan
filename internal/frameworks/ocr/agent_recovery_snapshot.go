package ocr

import (
	"crypto/sha256"
	"errors"
)

func agentSnapshotMatches(n *stageNode, path string, files map[string][]byte) error {
	if !n.dir {
		data, ok := files[path]
		if !ok || int64(len(data)) != n.stat.Size || sha256.Sum256(data) != n.digest {
			return errors.New("agent evidence changed")
		}
		delete(files, path)
		return nil
	}
	for _, child := range n.children {
		name := child.name
		if path != "" {
			name = path + "/" + name
		}
		if err := agentSnapshotMatches(child, name, files); err != nil {
			return err
		}
	}
	return nil
}
