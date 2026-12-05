package openapiyaml

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"

	"gopkg.in/yaml.v3"
)

type document struct {
	root    *yaml.Node
	schemas *yaml.Node
	owned   []int
}

func parse(data []byte, names map[string]*yaml.Node) (*document, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var root, extra yaml.Node
	err := decoder.Decode(&root)
	if err != nil {
		return nil, fmt.Errorf("parse openapi document: %w", err)
	}
	err = decoder.Decode(&extra)
	if err == nil {
		return nil, errors.New("openapi file holds more than one YAML document")
	}
	if !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("parse openapi document: %w", err)
	}
	if len(root.Content) != 1 || root.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("openapi document root must be a mapping")
	}
	err = walk(&root, checkKeys)
	if err != nil {
		return nil, err
	}
	schemas := lookup(lookup(root.Content[0], "components"), "schemas")
	if schemas == nil || schemas.Kind != yaml.MappingNode {
		return nil, errors.New("openapi document needs one components.schemas mapping")
	}
	doc := &document{root: &root, schemas: schemas}
	found := map[string]bool{}
	for i := 0; i < len(schemas.Content); i += 2 {
		if name := schemas.Content[i].Value; names[name] != nil {
			doc.owned = append(doc.owned, i)
			found[name] = true
		}
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if !found[name] {
			return nil, fmt.Errorf("components.schemas is missing %s", name)
		}
	}
	err = doc.checkOutgoingAliases()
	if err != nil {
		return nil, err
	}
	return doc, nil
}

func checkKeys(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return nil
	}
	seen := make(map[string]bool, len(node.Content)/2)
	for i := 0; i < len(node.Content); i += 2 {
		key := node.Content[i]
		if key.Kind != yaml.ScalarNode {
			return fmt.Errorf("line %d: mapping key is not a scalar", key.Line)
		}
		if seen[key.Value] {
			return fmt.Errorf("line %d: duplicate key %q", key.Line, key.Value)
		}
		seen[key.Value] = true
	}
	return nil
}

func lookup(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

func walk(node *yaml.Node, visit func(*yaml.Node) error) error {
	err := visit(node)
	for i := 0; err == nil && i < len(node.Content); i++ {
		err = walk(node.Content[i], visit)
	}
	return err
}

func (d *document) eachOwned(visit func(name string, n *yaml.Node) error) error {
	for _, i := range d.owned {
		name := d.schemas.Content[i].Value
		for _, node := range d.schemas.Content[i : i+2] {
			err := walk(node, func(n *yaml.Node) error { return visit(name, n) })
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *document) checkOutgoingAliases() error {
	inside := map[*yaml.Node]string{}
	_ = d.eachOwned(func(name string, n *yaml.Node) error {
		inside[n] = name
		return nil
	})
	return walk(d.root, func(n *yaml.Node) error {
		if n.Kind != yaml.AliasNode || inside[n] != "" {
			return nil
		}
		if name := inside[n.Alias]; name != "" {
			return fmt.Errorf("line %d: alias *%s refers to an anchor inside %s", n.Line, n.Value, name)
		}
		return nil
	})
}

func (d *document) checkOwnedAliases() error {
	return d.eachOwned(func(name string, n *yaml.Node) error {
		if n.Kind == yaml.AliasNode {
			return fmt.Errorf("%w %s: line %d: *%s", errAlias, name, n.Line, n.Value)
		}
		return nil
	})
}

func (d *document) replace(components map[string]*yaml.Node) {
	for _, i := range d.owned {
		name := d.schemas.Content[i].Value
		d.schemas.Content[i] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name, HeadComment: marker}
		d.schemas.Content[i+1] = components[name]
	}
}

func (d *document) renderOwned() (map[string][]byte, error) {
	out := make(map[string][]byte, len(d.owned))
	for _, i := range d.owned {
		pair := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: d.schemas.Content[i : i+2 : i+2]}
		data, err := encode(pair)
		if err != nil {
			return nil, err
		}
		out[d.schemas.Content[i].Value] = data
	}
	return out, nil
}
