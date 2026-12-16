package evidence

import (
	"encoding/json"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
)

func readDisplayFindings(dir, manifestSHA256 string) (File, string, error) {
	data, err := verifiedFindingsBytes(dir, manifestSHA256, artifact.VerifyWithMemberSizes)
	if err != nil {
		return File{}, "", err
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
