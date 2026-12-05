package retrieval

import (
	"fmt"
	"strconv"
	"strings"
)

type taxonomyGraphNode struct {
	id             int64
	parentID       int64
	level          int
	code           string
	status         string
	path           string
	provisionCount int
}

func taxonomyAncestorIndex(nodes []taxonomyGraphNode) (map[string][]string, error) {
	byID := make(map[int64]taxonomyGraphNode, len(nodes))
	codes := make(map[string]struct{}, len(nodes))
	for _, node := range nodes {
		if node.id <= 0 || node.code == "" || node.level < 1 || node.level > 4 || node.provisionCount < 0 || (node.status != "active" && node.status != "retired") {
			return nil, fmt.Errorf("invalid taxonomy node %d", node.id)
		}
		if _, ok := byID[node.id]; ok {
			return nil, fmt.Errorf("duplicate taxonomy node id %d", node.id)
		}
		if _, ok := codes[node.code]; ok {
			return nil, fmt.Errorf("duplicate taxonomy node code %q", node.code)
		}
		byID[node.id] = node
		codes[node.code] = struct{}{}
	}
	index := make(map[string][]string)
	for _, node := range nodes {
		var ancestors []string
		var path []string
		seen := make(map[int64]bool)
		current := node
		for {
			if seen[current.id] {
				return nil, fmt.Errorf("taxonomy cycle at node %d", current.id)
			}
			seen[current.id] = true
			ancestors = append(ancestors, current.code)
			path = append(path, "n"+strconv.FormatInt(current.id, 10))
			if current.parentID == 0 {
				if current.level != 1 {
					return nil, fmt.Errorf("taxonomy root %d has level %d", current.id, current.level)
				}
				break
			}
			parent, ok := byID[current.parentID]
			if !ok {
				return nil, fmt.Errorf("taxonomy node %d has missing parent %d", current.id, current.parentID)
			}
			if current.level != parent.level+1 || current.status == "active" && parent.status != "active" {
				return nil, fmt.Errorf("invalid taxonomy parent of node %d", current.id)
			}
			current = parent
		}
		for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
			path[i], path[j] = path[j], path[i]
			ancestors[i], ancestors[j] = ancestors[j], ancestors[i]
		}
		if strings.Join(path, ".") != node.path {
			return nil, fmt.Errorf("invalid taxonomy path for node %d", node.id)
		}
		if node.status == "active" && node.provisionCount > 0 {
			index[node.code] = ancestors
		}
	}
	return index, nil
}
