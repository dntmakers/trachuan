package parse

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"danny.vn/trachuan/internal/exactjson"
)

const (
	BlockLabel   = "label"
	BlockText    = "text"
	BlockLiteral = "literal"
	BlockTable   = "table"

	maxTextBlocks = 16384
	storedBlock   = `{"last": , "first": , "format": "literal"}, `

	MaxTextBlockBytes = len("[]") + maxTextBlocks*(len(storedBlock)+2*len("1073741823"))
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
	if len(blocks) > maxTextBlocks {
		return errTextBlocks()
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

func maxTextBlockBytes(body string) int {
	last := strings.Count(body, "\n")
	return len("[]") + min(last+1, maxTextBlocks)*(len(storedBlock)+2*len(strconv.Itoa(last)))
}

func DecodeTextBlocks(raw []byte, body string) ([]TextBlock, error) {
	if len(raw) > maxTextBlockBytes(body) {
		return nil, errTextBlocks()
	}
	var blocks []TextBlock
	if json.Unmarshal(raw, &blocks) != nil || ValidateTextBlocks(body, blocks) != nil || !exactjson.MatchesJSON(raw, blocks) {
		return nil, errTextBlocks()
	}
	return blocks, nil
}
