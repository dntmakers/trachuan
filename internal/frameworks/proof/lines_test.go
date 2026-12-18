//go:build frameworksproof

package proof

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type lineRow struct {
	Release string `json:"release"`
	Case    string `json:"case"`
}

func lineKey(row lineRow) string { return row.Release + "\x00" + row.Case }

func decodeLineRows(data string) ([]lineRow, error) {
	var rows []lineRow
	err := DecodeLines(strings.NewReader(data), 128, []string{"case", "release"}, func(fields map[string]json.RawMessage) (string, error) {
		release, _ := decodeString(fields["release"])
		name, _ := decodeString(fields["case"])
		return release + "\x00" + name, nil
	}, func(fields map[string]json.RawMessage) error {
		release, _ := decodeString(fields["release"])
		name, _ := decodeString(fields["case"])
		rows = append(rows, lineRow{Release: release, Case: name})
		return nil
	})
	return rows, err
}

func TestProofLines_OrderedAndClosed(t *testing.T) {
	data, err := EncodeLines([]lineRow{{"20990102", "a"}, {"20990101", "b"}, {"20990101", "a"}}, lineKey)
	require.NoError(t, err)
	want := `{"case":"a","release":"20990101"}` + "\n" + `{"case":"b","release":"20990101"}` + "\n" + `{"case":"a","release":"20990102"}` + "\n"
	require.Equal(t, want, string(data))
	rows, err := decodeLineRows(string(data))
	require.NoError(t, err)
	require.Len(t, rows, 3)
	empty, err := decodeLineRows("")
	require.NoError(t, err)
	require.Empty(t, empty)
	_, err = EncodeLines([]lineRow{{"20990101", "a"}, {"20990101", "a"}}, lineKey)
	require.Equal(t, CodeInternal, Code(err))
	first, second := `{"case":"a","release":"20990101"}`, `{"case":"b","release":"20990101"}`
	for name, bad := range map[string]string{
		"unordered":    second + "\n" + first + "\n",
		"duplicate":    first + "\n" + first + "\n",
		"unterminated": first,
		"empty line":   first + "\n\n",
		"extra field":  `{"case":"a","release":"20990101","x":1}` + "\n",
		"missing":      `{"case":"a"}` + "\n",
		"spacing":      `{"case": "a","release":"20990101"}` + "\n",
		"trailing":     first + "{}\n",
		"oversized":    `{"case":"` + strings.Repeat("a", 200) + `","release":"20990101"}` + "\n",
		"array":        `["a"]` + "\n",
	} {
		_, err = decodeLineRows(bad)
		require.Equal(t, CodeInputChanged, Code(err), name)
	}
}
