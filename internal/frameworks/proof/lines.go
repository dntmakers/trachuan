//go:build frameworksproof

package proof

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"slices"

	"danny.vn/trachuan/internal/exactjson"
)

func EncodeLines[T any](rows []T, key func(T) string) ([]byte, error) {
	sorted := slices.Clone(rows)
	slices.SortStableFunc(sorted, func(a, b T) int { return cmp.Compare(key(a), key(b)) })
	var buf bytes.Buffer
	for i, row := range sorted {
		if i > 0 && key(sorted[i-1]) == key(row) {
			return nil, fail(CodeInternal, errors.New("duplicate line identity"))
		}
		raw, err := json.Marshal(row)
		if err != nil {
			return nil, fail(CodeInternal, err)
		}
		canonical, err := exactjson.CanonicalJSON(raw)
		if err != nil || !isObject(canonical) {
			return nil, fail(CodeInternal, errors.New("line is not a JSON object"))
		}
		buf.Write(canonical)
		buf.WriteByte('\n')
	}
	return buf.Bytes(), nil
}

func DecodeLines(r io.Reader, maxLine int, fields []string, key func(map[string]json.RawMessage) (string, error), visit func(map[string]json.RawMessage) error) error {
	invalid := fail(CodeInputChanged, errors.New("invalid ordered lines"))
	reader := bufio.NewReader(r)
	previous, first := "", true
	for {
		line, err := readBoundedLine(reader, maxLine)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		canonical, err := exactjson.CanonicalJSON(line)
		if err != nil || !bytes.Equal(canonical, line) {
			return invalid
		}
		row, err := closedObject(line, fields...)
		if err != nil {
			return invalid
		}
		identity, err := key(row)
		if err != nil || (!first && identity <= previous) {
			return invalid
		}
		if err = visit(row); err != nil {
			return err
		}
		previous, first = identity, false
	}
}

func readBoundedLine(reader *bufio.Reader, maxLine int) ([]byte, error) {
	var line []byte
	for {
		chunk, err := reader.ReadSlice('\n')
		line = append(line, chunk...)
		if len(line) > maxLine+1 {
			return nil, fail(CodeInputChanged, errTooLarge)
		}
		switch {
		case err == nil:
			if len(line) == 1 {
				return nil, fail(CodeInputChanged, errors.New("empty line"))
			}
			return line[:len(line)-1], nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF) && len(line) == 0:
			return nil, io.EOF
		case errors.Is(err, io.EOF):
			return nil, fail(CodeInputChanged, errors.New("unterminated line"))
		default:
			return nil, fail(CodeIO, err)
		}
	}
}
