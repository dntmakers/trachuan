package fixture

import (
	"mime"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

type headerEvidence struct {
	Headers         map[string]string `json:"headers"`
	WAFActions      []string          `json:"waf_actions"`
	LocationLengths []int             `json:"location_lengths,omitempty"`
	Incomplete      bool              `json:"incomplete"`
}

func makeResponseEvidence(final http.Header, interim []http.Header, rejected http.Header) headerEvidence {
	result := makeHeaderEvidence(final)
	finalActions := result.WAFActions
	result.WAFActions = make([]string, 0)
	for _, headers := range interim {
		appendWAFActions(&result, headers)
	}
	appendWAFActions(&result, rejected)
	result.WAFActions = append(result.WAFActions, finalActions...)
	return result
}

func appendWAFActions(result *headerEvidence, headers http.Header) {
	keys := make([]string, 0, len(headers))
	for key := range headers {
		if strings.EqualFold(key, "X-Amzn-Waf-Action") {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		values := headers[key]
		if len(values) == 0 {
			result.WAFActions = append(result.WAFActions, "redacted")
		}
		for _, value := range values {
			oversized := len(value) > 2048
			if oversized {
				result.Incomplete = true
			}
			value = strings.Trim(value, " \t")
			if oversized || (value != "challenge" && value != "captcha") {
				value = "redacted"
			}
			result.WAFActions = append(result.WAFActions, value)
		}
	}
}

func makeHeaderEvidence(in http.Header) headerEvidence {
	result := headerEvidence{Headers: make(map[string]string), WAFActions: make([]string, 0)}
	appendWAFActions(&result, in)
	grouped := make(map[string][]string)
	keys := make([]string, 0, len(in))
	for key := range in {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		name := strings.ToLower(key)
		grouped[name] = append(grouped[name], in[key]...)
	}
	for _, name := range []string{"content-type", "content-length", "content-encoding", "etag", "last-modified", "cache-control", "expires", "date", "age", "vary", "retry-after", "location"} {
		values, exists := grouped[name]
		if !exists {
			continue
		}
		if name == "location" {
			if len(values) == 1 && len(values[0]) <= 2048 && allowedLocation(values[0]) {
				result.Headers[name] = values[0]
				continue
			}
			result.Headers[name] = "redacted"
			result.Incomplete = true
			for _, v := range values {
				result.LocationLengths = append(result.LocationLengths, len(v))
			}
			continue
		}
		if len(values) != 1 || len(values[0]) > 2048 {
			result.Incomplete = true
			continue
		}
		value := strings.Trim(values[0], " \t")
		if !validEvidenceValue(name, value) {
			result.Incomplete = true
			continue
		}
		if name == "retry-after" {
			if parsed, err := http.ParseTime(value); err == nil {
				value = parsed.UTC().Format(http.TimeFormat)
			}
		}
		result.Headers[name] = value
	}
	return result
}

func allowedLocation(value string) bool {
	target := value
	if strings.HasPrefix(target, "/") && !strings.HasPrefix(target, "//") {
		target = "https://" + transport.Host + target
	}
	_, err := transport.Route(target)
	return err == nil
}

func validEvidenceValue(name, value string) bool {
	if value == "" {
		return false
	}
	for i := range len(value) {
		if value[i] < 32 || value[i] > 126 {
			return false
		}
	}
	switch name {
	case "content-type":
		media, _, err := mime.ParseMediaType(value)
		major, minor, ok := strings.Cut(media, "/")
		return err == nil && ok && major != "" && minor != ""
	case "content-length", "age":
		for i := range len(value) {
			if value[i] < '0' || value[i] > '9' {
				return false
			}
		}
		_, err := strconv.ParseUint(value, 10, 63)
		return err == nil
	case "last-modified", "expires", "date":
		_, err := http.ParseTime(value)
		return err == nil
	case "retry-after":
		if _, err := http.ParseTime(value); err == nil {
			return true
		}
		for i := range len(value) {
			if value[i] < '0' || value[i] > '9' {
				return false
			}
		}
		n, err := strconv.ParseUint(value, 10, 63)
		return err == nil && n <= uint64((1<<63-1)/int64(time.Second))
	case "etag":
		tag := strings.TrimPrefix(value, "W/")
		if len(tag) < 2 || tag[0] != '"' || tag[len(tag)-1] != '"' {
			return false
		}
		for i := 1; i < len(tag)-1; i++ {
			if tag[i] < 0x21 || tag[i] == '"' || tag[i] > 0x7e {
				return false
			}
		}
	case "content-encoding":
		return strings.EqualFold(value, "identity") || strings.EqualFold(value, "gzip")
	}
	return true
}
