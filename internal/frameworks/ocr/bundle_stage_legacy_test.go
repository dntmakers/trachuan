package ocr

import (
	"io"
	"os"
)

func inspectStageFiles(dir *os.File, images bool) ([]stageEntry, bool, error) {
	names, err := dir.Readdirnames(-1)
	if err != nil && err != io.EOF {
		return nil, false, err
	}
	var entries []stageEntry
	for _, name := range names {
		path := name
		if images {
			path = "images/" + name
		}
		node, e := inspectStageNode(dir, dir, statBundleDevice, name, path, bundleStageShape())
		if e != nil {
			for _, entry := range entries {
				_ = entry.file.Close()
			}
			return nil, false, e
		}
		if node.dir {

			return entries, true, nil
		}
		f, e := openPrivateAt(dir, name)
		if e != nil {
			return nil, false, e
		}
		entries = append(entries, stageEntry{name: name, stat: node.stat, file: f})
	}
	return entries, false, nil
}
