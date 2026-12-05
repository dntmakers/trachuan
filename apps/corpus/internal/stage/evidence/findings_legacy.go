package evidence

import (
	"encoding/json"
	"os"
	"path/filepath"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
)

func readDisplayFindings(dir, manifestSHA256 string) (File, string, error) {
	verified, err := artifact.Verify(dir)
	if err != nil || verified != manifestSHA256 {
		return File{}, "", refuse("evidence artifact failed verification")
	}
	data, err := os.ReadFile(filepath.Join(dir, findingsFile))
	if err != nil {
		return File{}, "", refuse("read findings: %v", err)
	}
	var legacy File
	if err = json.Unmarshal(data, &legacy); err != nil {
		return File{}, "", refuse("decode findings: %v", err)
	}
	if legacy.Schema == 1 {
		return legacy, bareSHA256(data), nil
	}
	file, err := releasechange.DecodeFindings(data)
	if err != nil {
		return File{}, "", err
	}
	return File(file), bareSHA256(data), nil
}
