package transport

import (
	"bufio"
	"bytes"
	"net/http"
	"net/textproto"
)

func parseResponseStatus(line []byte) (int, bool) {
	statusLine := append(bytes.Clone(line), '\r', '\n')
	response, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(statusLine)), &http.Request{Method: http.MethodHead})
	if err != nil {
		return 0, false
	}
	if response.Body != nil {
		_ = response.Body.Close()
	}
	return response.StatusCode, true
}

func validResponseStatus(line []byte) bool { _, ok := parseResponseStatus(line); return ok }

func partialSafetyHeaders(raw []byte) http.Header {
	statusEnd := bytes.IndexByte(raw, '\n')
	if statusEnd < 0 {
		return nil
	}
	if !validResponseStatus(raw[:statusEnd+1]) {
		return nil
	}
	rest := raw[statusEnd+1:]
	lastNewline := bytes.LastIndexByte(rest, '\n')
	if lastNewline < 0 {
		return nil
	}
	complete := rest[:lastNewline+1]
	trailing := rest[lastNewline+1:]
	if len(trailing) > 0 && (trailing[0] == ' ' || trailing[0] == '\t') {
		lastField := -1
		for start := 0; start < len(complete); {
			end := bytes.IndexByte(complete[start:], '\n')
			if end < 0 {
				break
			}
			if complete[start] != ' ' && complete[start] != '\t' {
				lastField = start
			}
			start += end + 1
		}
		if lastField >= 0 {
			complete = complete[:lastField]
		} else {
			return nil
		}
	}
	result := make(http.Header)
	var field []byte
	flush := func() {
		if len(field) == 0 {
			return
		}
		input := append(bytes.Clone(field), '\r', '\n')
		parsed, err := textproto.NewReader(bufio.NewReader(bytes.NewReader(input))).ReadMIMEHeader()
		if err == nil {
			for name, values := range selectSafetyHeaders(http.Header(parsed)) {
				result[name] = append(result[name], values...)
			}
		}
		field = nil
	}
	for len(complete) > 0 {
		end := bytes.IndexByte(complete, '\n') + 1
		line := complete[:end]
		complete = complete[end:]
		if bytes.Equal(line, []byte("\n")) || bytes.Equal(line, []byte("\r\n")) {
			flush()
			break
		}
		if line[0] != ' ' && line[0] != '\t' {
			flush()
		}
		field = append(field, line...)
	}
	flush()
	if len(result) == 0 {
		return nil
	}
	return result
}

func selectSafetyHeaders(headers http.Header) http.Header {
	result := make(http.Header)
	for _, name := range []string{"X-Amzn-Waf-Action", "Retry-After", "Content-Type"} {
		if values := headers.Values(name); len(values) > 0 {
			result[name] = values
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

func bufferedPartialStatus(reader *bufio.Reader, limit int64) int {
	available := reader.Buffered()
	if limit <= 0 {
		return 0
	}
	if int64(available) > limit {
		available = int(limit)
	}
	raw, _ := reader.Peek(available)
	end := bytes.IndexByte(raw, '\n')
	if end < 0 {
		return 0
	}
	status, ok := parseResponseStatus(raw[:end+1])
	if !ok {
		return 0
	}
	return status
}

func bufferedPartialSafety(reader *bufio.Reader, limit int64) http.Header {
	available := reader.Buffered()
	if limit <= 0 {
		return nil
	}
	if int64(available) > limit {
		available = int(limit)
	}
	raw, _ := reader.Peek(available)
	return partialSafetyHeaders(raw)
}
