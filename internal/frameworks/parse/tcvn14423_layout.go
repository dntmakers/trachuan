package parse

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

func tcvn14423Payload(page int, text string) ([]string, error) {
	const identifier = "TCVN 14423:2025"
	if len(text) > 1_000_000 || !utf8.ValidString(text) {
		return nil, fmt.Errorf("invalid OCR page text")
	}
	var lines []string
	header, rank, nonblank := -1, 0, 0
	for raw := range strings.SplitSeq(text, "\n") {
		line := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			if len(lines) > 0 && lines[len(lines)-1] != "" {
				lines = append(lines, "")
			}
			continue
		}
		nonblank++
		if trimmed == identifier {
			if header >= 0 {
				return nil, fmt.Errorf("duplicate page furniture")
			}
			header, rank = len(lines), nonblank
		}
		lines = append(lines, line)
	}
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	wantRank := 1
	switch page {
	case 1:
		wantRank = 3
	case 2, 3, 4, 5:
		wantRank = 0
	case 6, 18, 48:
		wantRank = 2
	}
	if rank != wantRank || len(lines) == 0 || (page > 1 && strings.TrimSpace(lines[len(lines)-1]) != strconv.Itoa(page+1)) {
		return nil, fmt.Errorf("invalid page furniture")
	}
	furniture := 0
	if page > 1 {
		furniture++
	}
	if header >= 0 {
		furniture++
	}
	if nonblank <= furniture {
		return nil, fmt.Errorf("missing page payload")
	}
	if page < tcvn14423FirstPage {
		return nil, nil
	}
	lines = slices.Delete(lines[:len(lines)-1], header, header+1)
	if lines[0] == "" {
		lines = lines[1:]
	}
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines, nil
}

func tcvn14423Bibliography(lines []string) error {
	if len(lines) < 4 || !tcvn14423Prose(lines[0]) || strings.TrimSpace(lines[1]) != "[1]" {
		return fmt.Errorf("missing required region end marker")
	}
	second, prose := false, false
	for _, line := range lines[2:] {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			if second || !prose || !strings.HasPrefix(trimmed, "[2] ") || strings.TrimSpace(trimmed[4:]) == "" {
				return fmt.Errorf("invalid required region end marker")
			}
			second = true
		} else if trimmed != "" {
			if !tcvn14423Prose(trimmed) {
				return fmt.Errorf("invalid required region end marker")
			}
			prose = true
		}
	}
	if !second {
		return fmt.Errorf("missing required region end marker")
	}
	return nil
}

func tcvn14423Title(page int, citation, inline string, rest []string) (string, int, error) {
	split, wrap := tcvn14423TitlePages(citation)
	if (split > 0) != (inline == "") || (split > 0 && split != page) || (wrap > 0 && wrap != page) {
		return "", 0, fmt.Errorf("invalid heading title layout")
	}
	if split == 0 && wrap == 0 {
		return inline, 0, nil
	}
	for i, line := range rest {
		next := strings.TrimSpace(line)
		if next == "" {
			continue
		}
		if !tcvn14423Prose(next) {
			break
		}
		return strings.TrimSpace(inline + " " + next), i + 1, nil
	}
	return "", 0, fmt.Errorf("missing heading title continuation")
}

func tcvn14423TitlePages(citation string) (split, wrap int) {
	switch citation {
	case "4.2":
		return 12, 0
	case "4.4.2.4":
		return 14, 0
	case "4.12.1":
		return 21, 0
	case "5.1":
		return 25, 0
	case "5.2":
		return 26, 0
	case "5.3":
		return 27, 0
	case "5.6":
		return 31, 0
	case "5.8":
		return 34, 0
	case "5.9":
		return 36, 0
	case "4.5.2.1":
		return 0, 14
	case "4.13.2.2":
		return 0, 23
	case "5.3.2.3":
		return 0, 28
	case "5.5.2.3":
		return 0, 31
	case "5.13.2.2", "5.13.2.3":
		return 0, 41
	case "5.14.2.2":
		return 0, 42
	case "5.16.2.8":
		return 0, 44
	default:
		return 0, 0
	}
}
