package steprecipe_test

import (
	"slices"
	"strconv"
	"strings"
)

func wordByte(b byte) bool {
	return b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b >= 128
}

func quotedEnd(s string, escape bool) int {
	for i := 1; i < len(s); i++ {
		if escape && s[i] == '\\' {
			i++
			continue
		}
		if s[i] != s[0] {
			continue
		}
		if i+1 < len(s) && s[i+1] == s[0] {
			i++
			continue
		}
		return i + 1
	}
	return len(s)
}

func commentEnd(s string) int {
	depth := 1
	for i := 2; i+1 < len(s); i++ {
		switch s[i : i+2] {
		case "/*":
			depth++
			i++
		case "*/":
			depth--
			i++
			if depth == 0 {
				return i + 1
			}
		}
	}
	return len(s)
}

func sqlSpace(s string) string {
	for {
		s = strings.TrimLeft(s, " \t\n\r\f\v")
		switch {
		case strings.HasPrefix(s, "--"):
			_, s, _ = strings.Cut(s, "\n")
		case strings.HasPrefix(s, "/*"):
			s = s[commentEnd(s):]
		default:
			return s
		}
	}
}

func unicodeIdentifier(name, rest string) (string, string) {
	escape := `\`
	const keyword = "uescape"
	if len(rest) > len(keyword) && strings.EqualFold(rest[:len(keyword)], keyword) {
		literal := sqlSpace(rest[len(keyword):])
		if len(literal) >= 3 && literal[0] == '\'' && literal[2] == '\'' {
			escape, rest = literal[1:2], literal[3:]
		}
	}
	var decoded strings.Builder
	for {
		prefix, suffix, found := strings.Cut(name, escape)
		decoded.WriteString(prefix)
		if !found {
			return decoded.String(), rest
		}
		if strings.HasPrefix(suffix, escape) {
			decoded.WriteString(escape)
			name = suffix[len(escape):]
			continue
		}
		digits := 4
		if strings.HasPrefix(suffix, "+") {
			suffix, digits = suffix[1:], 6
		}
		if len(suffix) < digits {
			return "?", rest
		}
		code, err := strconv.ParseUint(suffix[:digits], 16, 32)
		if err != nil {
			return "?", rest
		}
		decoded.WriteRune(rune(code))
		name = suffix[digits:]
	}
}

func sqlTokens(s string) []string {
	var out []string
	for s = sqlSpace(s); len(s) > 0; s = sqlSpace(s) {
		switch {
		case s[0] == '\'' || strings.HasPrefix(s, "E'") || strings.HasPrefix(s, "e'"):
			escape := s[0] != '\''
			if escape {
				s = s[1:]
			}
			s = s[quotedEnd(s, escape):]
			out = append(out, "?")
		case s[0] == '"' || strings.HasPrefix(s, `U&"`) || strings.HasPrefix(s, `u&"`):
			unicode := s[0] != '"'
			if unicode {
				s = s[2:]
			}
			n := quotedEnd(s, false)
			if n < 2 || s[n-1] != '"' {
				return out
			}
			name := strings.ReplaceAll(s[1:n-1], `""`, `"`)
			s = s[n:]
			if unicode {
				name, s = unicodeIdentifier(name, sqlSpace(s))
			}
			out = append(out, name)
		case wordByte(s[0]) || s[0] == '$':
			i := 1
			for i < len(s) && (wordByte(s[i]) || s[0] != '$' && s[i] == '$') {
				i++
			}
			if s[0] == '$' && i < len(s) && s[i] == '$' {
				delim := s[:i+1]
				_, s, _ = strings.Cut(s[i+1:], delim)
				out = append(out, "?")
				continue
			}
			out = append(out, strings.ToLower(s[:i]))
			s = s[i:]
		default:
			if s[0] > ' ' {
				out = append(out, s[:1])
			}
			s = s[1:]
		}
	}
	return out
}

type relationName struct{ schema, name string }

func (r relationName) isRelease() bool {
	return r.name == "release" && (r.schema == "" || r.schema == "public")
}

func tableName(tokens []string) relationName {
	for len(tokens) > 0 {
		if len(tokens) >= 3 && tokens[1] == "." {
			return relationName{schema: tokens[0], name: tokens[2]}
		}
		switch tokens[0] {
		case "only", "(", "lateral":
			tokens = tokens[1:]
		default:
			return relationName{name: tokens[0]}
		}
	}
	return relationName{}
}

func qualifiedRelease(tokens []string) bool {
	for i := 0; i+2 < len(tokens); i++ {
		if tokens[i] == "public" && tokens[i+1] == "." && tokens[i+2] == "release" {
			return true
		}
	}
	return false
}

func releaseSQL(sql string) bool {
	lower := strings.ToLower(sql)
	if !strings.Contains(lower, "release") && !strings.Contains(lower, "_recipe") && !strings.Contains(lower, `u&"`) {
		return false
	}
	tokens := sqlTokens(sql)
	for len(tokens) > 0 {
		end := slices.Index(tokens, ";")
		if end < 0 {
			end = len(tokens)
		}
		if releaseStatement(tokens[:end]) {
			return true
		}
		if end == len(tokens) {
			break
		}
		tokens = tokens[end+1:]
	}
	return false
}

func releaseStatement(t []string) bool {
	if len(t) == 0 {
		return false
	}
	if qualifiedRelease(t) {
		return true
	}
	switch t[0] {
	case "%", "select", "with", "from", "join", "update", "insert", "into", "delete", "truncate", "copy", "table", "alter", "create", "drop", "merge", "explain", "prepare", "values", "returning", "(":
	default:
		return false
	}
	var release, recipe, framework, law, source bool
	var sources, selects, level int
	fromLevel := -1
	for i, token := range t {
		switch token {
		case "(":
			level++
		case ")":
			level--
		case "select":
			selects++
		case "snapshot_recipe", "parse_recipe", "relate_recipe", "embed_recipe":
			recipe = true
			framework = true
		case "chunk_recipe", "dense_recipe", "lexical_recipe", "retrieval_recipe":
			recipe = true
		case "versions_sealed", "framework_count", "version_count", "control_count":
			framework = true
		case "country", "taxonomy_version", "build_input_hash", "lexical_stats", "source_manifest_hash":
			if i > 0 && i+1 < len(t) {
				switch t[i-1] {
				case "select", ",", "where", "and", "(":
					law = law || t[i+1] == "=" || t[i+1] == "," || t[i+1] == "from"
				}
			}
		case "where", "order", "group", "limit", "returning", "set", "values", "on":
			fromLevel = -1
		case "from", "join", "into", "update", "using", "table", "copy", "truncate", ",":
			if token == "," && level != fromLevel {
				continue
			}
			if token == "from" {
				fromLevel = level
			}
			name := tableName(t[i+1:])
			if name.name == "" {
				continue
			}
			source = true
			sources++
			if name.isRelease() {
				release = true
			}
		}
	}
	if !framework && sources <= 1 && selects <= 1 && law {
		return false
	}
	if len(t) >= 6 && slices.Equal(t[:6], []string{"insert", "into", "release", "values", "(", "true"}) && selects == 0 && sources == 1 {
		fields := 1
		depth := 0
		for _, part := range t[5:] {
			switch part {
			case "(":
				depth++
			case ")":
				depth--
			case ",":
				if depth == 0 {
					fields++
				}
			}
		}
		if fields == 15 {
			return false
		}
	}
	return release || recipe && !source
}
