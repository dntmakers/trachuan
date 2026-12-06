package fetch

import (
	"bytes"
	"encoding/json"
	"fmt"
)

func componentStringArray(data []byte, allowEmpty, sorted bool) ([]string, error) {
	var raw []json.RawMessage
	if json.Unmarshal(data, &raw) != nil || raw == nil {
		return nil, fmt.Errorf("invalid string array")
	}
	values := make([]string, 0, len(raw))
	for _, item := range raw {
		var value string
		if bytes.Equal(bytes.TrimSpace(item), []byte("null")) || json.Unmarshal(item, &value) != nil || (!allowEmpty && value == "") {
			return nil, fmt.Errorf("invalid string array element")
		}
		if sorted && len(values) > 0 && value <= values[len(values)-1] {
			return nil, fmt.Errorf("string array is not sorted distinct")
		}
		values = append(values, value)
	}
	return values, nil
}
