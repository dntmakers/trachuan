package parse

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
)

func BaselineRecords(result *Result) (int, string, []string, error) {
	if result == nil {
		return 0, "", nil, fmt.Errorf("missing parser result")
	}
	hashes := make([]string, 0, len(result.Nodes))
	whole := sha256.New()
	for i, node := range result.Nodes {
		parent := ""
		if node.Parent != -1 {
			if node.Parent < 0 || node.Parent >= i {
				return 0, "", nil, fmt.Errorf("invalid parent")
			}
			parent = result.Nodes[node.Parent].Citation
		}
		value := struct {
			Citation       string
			Kind           string
			Parent         string
			PublisherTitle string
			Body           string
			Ordinal        int
		}{node.Citation, node.Kind, parent, node.PublisherTitle, node.Body, node.Ordinal}
		data, err := json.Marshal(value)
		if err != nil {
			return 0, "", nil, fmt.Errorf("encode baseline record: %w", err)
		}
		hashes = append(hashes, fmt.Sprintf("%x", sha256.Sum256(data)))
		_, _ = whole.Write(data)
		_, _ = whole.Write([]byte{'\n'})
	}
	return len(result.Nodes), fmt.Sprintf("%x", whole.Sum(nil)), hashes, nil
}
