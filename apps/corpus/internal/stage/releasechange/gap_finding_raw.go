package releasechange

import "fmt"

func DecodeFindingReview(data []byte) (FindingsFile, error) {
	if err := PreflightOptInProofJSON(data); err != nil {
		return FindingsFile{}, err
	}
	file, err := DecodeFindings(data)
	if err != nil {
		return FindingsFile{}, err
	}
	if file.Schema != 3 {
		return FindingsFile{}, fmt.Errorf("finding review requires schema 3")
	}
	return file, nil
}
