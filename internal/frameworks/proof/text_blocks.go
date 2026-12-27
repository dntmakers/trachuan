//go:build frameworksproof

package proof

import (
	"encoding/json"
	"errors"

	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

func checkTextBlocks(steps map[string]json.RawMessage) error {
	var build struct {
		Parameters struct {
			Schema int `json:"schema_version"`
		} `json:"parameters"`
	}
	var snapshot struct {
		Version int `json:"version"`
	}
	var parse struct {
		Version    int `json:"version"`
		Parameters struct {
			Schema string `json:"schema"`
		} `json:"parameters"`
	}
	for step, recipe := range map[string]any{"build": &build, "snapshot": &snapshot, "parse": &parse} {
		if json.Unmarshal(steps[step], recipe) != nil {
			return errNoTextBlocks
		}
	}
	made := steprecipe.Combination{Schema: build.Parameters.Schema, Snapshot: snapshot.Version, Parse: parse.Version, Record: parse.Parameters.Schema}
	if made != (steprecipe.Combination{Schema: 3, Snapshot: 4, Parse: 8, Record: "controls/2"}) {
		return errNoTextBlocks
	}
	return nil
}

var errNoTextBlocks = fail(CodeFreeze, errors.New("release was not made with text blocks"))
