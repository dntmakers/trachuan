package build

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

type markedControl struct {
	Control
	BodyBlocks []parse.TextBlock `json:"body_blocks"`
}

func errControlRecord() error { return errors.New("invalid control record") }

func marksControls(version int) (bool, error) {
	switch steprecipe.RecordSchema(version) {
	case "controls/1":
		return false, nil
	case "controls/2":
		return true, nil
	default:
		return false, errControlRecord()
	}
}

func writeControls(dir string, version int, controls []Control, stage *stagedOutputs) error {
	marked, err := marksControls(version)
	if err != nil {
		return err
	}
	for _, c := range controls {
		if !parse.ControlTextFits(c.TitleOriginal, c.Body, c.Notes, c.Tables) {
			return errControlRecord()
		}
	}
	if !marked {
		return writeRows(dir, "controls.jsonl", controls, stage)
	}
	rows := make([]markedControl, len(controls))
	for i, c := range controls {
		if parse.ValidateTextBlocks(c.Body, c.BodyBlocks) != nil {
			return errControlRecord()
		}
		rows[i] = markedControl{Control: c, BodyBlocks: c.BodyBlocks}
	}
	return writeRows(dir, "controls.jsonl", rows, stage)
}

func readControls(frozen *snapshotParseInputs, base string) ([]Control, error) {
	raw, err := frozen.artifactState().read(base, "parse", "controls.jsonl")
	if err != nil {
		return nil, err
	}
	step, err := frozen.artifactState().capture(base, "parse")
	if err != nil {
		return nil, err
	}
	return decodeControls(step.manifest.Recipe.Version, raw)
}

func decodeControls(version int, raw []byte) ([]Control, error) {
	marked, err := marksControls(version)
	if err != nil {
		return nil, err
	}
	var controls []Control
	rows := json.NewDecoder(bytes.NewReader(raw))
	for {
		var row json.RawMessage
		if err = rows.Decode(&row); errors.Is(err, io.EOF) {
			return controls, nil
		}
		if err != nil {
			return nil, errControlRecord()
		}
		c, ok := decodeControl(marked, row)
		if !ok || !parse.ControlTextFits(c.TitleOriginal, c.Body, c.Notes, c.Tables) {
			return nil, errControlRecord()
		}
		controls = append(controls, c)
	}
}

func decodeControl(marked bool, raw json.RawMessage) (Control, bool) {
	if !marked {
		var c Control
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &c) != nil || json.Unmarshal(raw, &fields) != nil {
			return Control{}, false
		}
		for name := range fields {
			if strings.EqualFold(name, "body_blocks") {
				return Control{}, false
			}
		}
		return c, true
	}
	var row struct {
		Control
		BodyBlocks json.RawMessage `json:"body_blocks"`
	}
	if json.Unmarshal(raw, &row) != nil {
		return Control{}, false
	}
	blocks, err := parse.DecodeTextBlocks(row.BodyBlocks, row.Body)
	if err != nil || !exactjson.MatchesJSON(raw, markedControl{Control: row.Control, BodyBlocks: blocks}) {
		return Control{}, false
	}
	row.Control.BodyBlocks = blocks
	return row.Control, true
}

func bodyBlocksValue(c Control) (any, error) {
	if c.BodyBlocks == nil {
		return nil, nil
	}
	if parse.ValidateTextBlocks(c.Body, c.BodyBlocks) != nil {
		return nil, errControlRecord()
	}
	raw, err := json.Marshal(c.BodyBlocks)
	if err != nil {
		return nil, errControlRecord()
	}
	return json.RawMessage(raw), nil
}
