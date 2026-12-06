package releasechange

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
)

func PreflightOptInProofJSON(data []byte) error {
	if err := observationJSONBounds(data); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	var value json.RawMessage
	if err := decoder.Decode(&value); err != nil {
		return fmt.Errorf("invalid proof JSON: %w", err)
	}
	var extra json.RawMessage
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("trailing proof JSON")
	}
	tokens := json.NewDecoder(bytes.NewReader(value))
	tokens.UseNumber()
	for {
		token, err := tokens.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("invalid proof JSON token: %w", err)
		}
		number, ok := token.(json.Number)
		if !ok {
			continue
		}
		text := string(number)
		if len(strings.TrimPrefix(text, "-")) > 19 {
			return fmt.Errorf("proof integer exceeds int64")
		}
		parsed, parseErr := strconv.ParseInt(text, 10, 64)
		if parseErr != nil || strconv.FormatInt(parsed, 10) != text {
			return fmt.Errorf("invalid proof integer")
		}
	}
	return nil
}
