package parse

import (
	"encoding/json"
	"errors"
	"strings"

	"danny.vn/trachuan/internal/exactjson"
)

const (
	BlockLabel   = "label"
	BlockText    = "text"
	BlockLiteral = "literal"
	BlockTable   = "table"
)

type TextBlock struct {
	Format string `json:"format"`
	First  int    `json:"first"`
	Last   int    `json:"last"`
}

func errTextBlocks() error { return errors.New("invalid text blocks") }

func ValidateTextBlocks(body string, blocks []TextBlock) error {
	if blocks == nil {
		return nil
	}
	lines := strings.Split(body, "\n")
	next := 0
	for _, b := range blocks {
		if b.First < next || b.Last < b.First || b.Last >= len(lines) || lines[b.First] == "" || lines[b.Last] == "" {
			return errTextBlocks()
		}
		switch b.Format {
		case BlockLabel:
			if b.First != b.Last {
				return errTextBlocks()
			}
		case BlockText, BlockLiteral, BlockTable:
		default:
			return errTextBlocks()
		}
		if !blankLines(lines[next:b.First]) {
			return errTextBlocks()
		}
		next = b.Last + 1
	}
	if !blankLines(lines[next:]) {
		return errTextBlocks()
	}
	return nil
}

func blankLines(lines []string) bool {
	for _, line := range lines {
		if line != "" {
			return false
		}
	}
	return true
}

func DecodeTextBlocks(raw []byte, body string) ([]TextBlock, error) {
	var blocks []TextBlock
	if json.Unmarshal(raw, &blocks) != nil || !exactjson.MatchesJSON(raw, blocks) || ValidateTextBlocks(body, blocks) != nil {
		return nil, errTextBlocks()
	}
	return blocks, nil
}
