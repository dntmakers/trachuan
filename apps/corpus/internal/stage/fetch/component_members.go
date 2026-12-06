package fetch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"unicode/utf8"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
)

const ComponentMemberLimit int64 = 256 << 20

type componentMembers struct {
	text, body, provisions, report []byte
}

func readComponentMembers(dir, manifestHash string) (componentMembers, error) {
	return readComponentMembersContext(context.Background(), dir, manifestHash)
}

func readComponentMembersContext(ctx context.Context, dir, manifestHash string) (componentMembers, error) {
	if err := ctx.Err(); err != nil {
		return componentMembers{}, err
	}
	var result componentMembers
	for _, member := range []struct {
		name string
		root json.Delim
		dst  *[]byte
	}{
		{"text.json", '{', &result.text},
		{"body.json", '{', &result.body},
		{"provisions.json", '[', &result.provisions},
		{"report.json", '[', &result.report},
	} {
		listed, _, data, err := artifact.ReadVerifiedMemberBounded(ctx, dir, member.name, manifestHash, -1, ComponentMemberLimit)
		if err == nil && !listed {
			err = fmt.Errorf("missing member")
		}
		if err != nil {
			return componentMembers{}, fmt.Errorf("read %s: %w", member.name, err)
		}
		if err = validateComponentJSON(data, member.root); err != nil {
			return componentMembers{}, fmt.Errorf("decode %s: %w", member.name, err)
		}
		*member.dst = data
	}
	return result, nil
}

func validateComponentJSON(data []byte, root json.Delim) error {
	if !utf8.Valid(data) {
		return fmt.Errorf("invalid UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	token, err := decoder.Token()
	if err != nil || token != root {
		return fmt.Errorf("invalid root")
	}
	if err = componentJSONContainer(decoder, root, 1); err != nil {
		return err
	}
	if _, err = decoder.Token(); err != io.EOF {
		return fmt.Errorf("trailing JSON")
	}
	return nil
}

func componentJSONContainer(decoder *json.Decoder, root json.Delim, depth int) error {
	seen := make(map[string]struct{})
	for decoder.More() {
		if root == '{' {
			token, err := decoder.Token()
			if err != nil {
				return err
			}
			key, ok := token.(string)
			if !ok {
				return fmt.Errorf("invalid object key")
			}
			if _, ok = seen[key]; ok {
				return fmt.Errorf("duplicate object key %q", key)
			}
			seen[key] = struct{}{}
		}
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		if delim, ok := token.(json.Delim); ok {
			if delim != '{' && delim != '[' {
				return fmt.Errorf("invalid JSON delimiter")
			}
			if depth >= 64 {
				return fmt.Errorf("component JSON nesting limit")
			}
			if err = componentJSONContainer(decoder, delim, depth+1); err != nil {
				return err
			}
		}
	}
	end, err := decoder.Token()
	if err != nil {
		return err
	}
	if (root == '{' && end != json.Delim('}')) || (root == '[' && end != json.Delim(']')) {
		return fmt.Errorf("invalid container end")
	}
	return nil
}
