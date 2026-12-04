package build

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"

	"danny.vn/trachuan/internal/knowledge"
	"gopkg.in/yaml.v3"
)

func marshalControlLawLinks(links []knowledge.ControlLawLink) ([]byte, error) {
	if len(links) == 0 {
		return nil, nil
	}
	nodes := make([]*yaml.Node, len(links))
	for i, link := range links {
		nodes[i] = controlLawLinkNode(link)
	}
	return encodeYAMLSequence(nodes)
}

func mergeKnowledgeYAML(existingBytes []byte, completed []knowledge.ControlLawLink) ([]byte, error) {
	existingNodes, err := decodeKnowledgeNodes(existingBytes)
	if err != nil {
		return nil, err
	}
	draftNodes := make([]*yaml.Node, len(completed))
	for i, link := range completed {
		draftNodes[i] = controlLawLinkNode(link)
	}
	merged := make([]*yaml.Node, 0, len(existingNodes)+len(draftNodes))
	i, j := 0, 0
	for i < len(existingNodes) && j < len(draftNodes) {
		if yamlEntryID(existingNodes[i]) <= completed[j].ID {
			merged = append(merged, existingNodes[i])
			i++
		} else {
			merged = append(merged, draftNodes[j])
			j++
		}
	}
	merged = append(merged, existingNodes[i:]...)
	merged = append(merged, draftNodes[j:]...)
	return encodeYAMLSequence(merged)
}

func decodeKnowledgeNodes(data []byte) ([]*yaml.Node, error) {
	if len(data) == 0 {
		return nil, nil
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, nil
		}
		return nil, err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("existing knowledge is not a sequence")
	}
	return doc.Content[0].Content, nil
}

func yamlEntryID(node *yaml.Node) string {
	if node == nil || node.Kind != yaml.MappingNode {
		return ""
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == "id" && node.Content[i+1].Kind == yaml.ScalarNode {
			return node.Content[i+1].Value
		}
	}
	return ""
}

func encodeYAMLSequence(nodes []*yaml.Node) ([]byte, error) {
	if len(nodes) == 0 {
		return nil, nil
	}
	seq := &yaml.Node{Kind: yaml.SequenceNode, Content: nodes}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(seq); err != nil {
		_ = enc.Close()
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func controlLawLinkNode(link knowledge.ControlLawLink) *yaml.Node {
	ancestorsNode := &yaml.Node{Kind: yaml.SequenceNode}
	if len(link.TargetDepends.Ancestors) == 0 {
		ancestorsNode.Style = yaml.FlowStyle
	} else {
		for _, anc := range link.TargetDepends.Ancestors {
			ancestorsNode.Content = append(ancestorsNode.Content, yamlMap(0,
				"anchor", yamlStr(anc.Anchor),
				"heading_sha256", yamlStr(anc.HeadingSHA256),
			))
		}
	}

	var reviewedNode *yaml.Node
	if link.Reviewed.Method == "model-adjudicated" {
		reviewedNode = yamlMap(0,
			"date", yamlStr(link.Reviewed.Date),
			"by", yamlStr(link.Reviewed.By),
			"method", yamlStr(link.Reviewed.Method),
			"batch", yamlStr(link.Reviewed.Batch),
			"sample_read", yamlInt(link.Reviewed.SampleRead),
			"sample_of", yamlInt(link.Reviewed.SampleOf),
		)
	} else {
		reviewedNode = yamlMap(yaml.FlowStyle,
			"date", yamlStr(link.Reviewed.Date),
			"by", yamlStr(link.Reviewed.By),
			"method", yamlStr(link.Reviewed.Method),
		)
	}

	return yamlMap(0,
		"id", yamlStr(link.ID),
		"kind", yamlStr("control_law_link"),
		"target", yamlMap(yaml.FlowStyle,
			"key", yamlStr(link.TargetKey),
			"anchor", yamlStr(link.TargetAnchor),
		),
		"claim", yamlMap(0,
			"control", yamlMap(yaml.FlowStyle,
				"code", yamlStr(link.Control.Code),
				"version", yamlStr(link.Control.Version),
				"citation", yamlStr(link.Control.Citation),
			),
			"relation_kind", yamlStr(link.RelationKind),
		),
		"evidence", yamlMap(yaml.FlowStyle,
			"quote", yamlStr(link.Quote),
		),
		"depends", yamlMap(0,
			"contract", yamlInt(link.Contract),
			"target", yamlMap(0,
				"number_norm", yamlStr(link.TargetDepends.NumberNorm),
				"text_source", yamlStr(link.TargetDepends.TextSource),
				"text_sha256", yamlStr(link.TargetDepends.TextSHA256),
				"heading_sha256", yamlStr(link.TargetDepends.HeadingSHA256),
				"ancestors", ancestorsNode,
			),
			"target_own_sha256", yamlStr(link.TargetOwnSHA256),
			"control_sha256", yamlStr(link.ControlSHA256),
		),
		"reviewed", reviewedNode,
	)
}

func yamlKey(k string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k}
}

func yamlStr(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Style: yaml.DoubleQuotedStyle, Value: v}
}

func yamlInt(v int) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(v)}
}

func yamlMap(style yaml.Style, kv ...any) *yaml.Node {
	m := &yaml.Node{Kind: yaml.MappingNode, Style: style, Content: make([]*yaml.Node, 0, len(kv))}
	for i := 0; i+1 < len(kv); i += 2 {
		m.Content = append(m.Content, yamlKey(kv[i].(string)), kv[i+1].(*yaml.Node))
	}
	return m
}
