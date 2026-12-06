package artifact

import (
	"encoding/hex"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"
)

func canonicalMemberName(name string) bool {
	return filepath.IsLocal(name) && filepath.ToSlash(filepath.Clean(name)) == name && name != "." && name != manifestName && !strings.ContainsAny(name, "\n\r")
}

func capsuleDigest(s string) bool {
	if len(s) != 64 || strings.ToLower(s) != s {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func validBoundedLimit(limit int64) bool {
	return limit >= 0 && limit != math.MaxInt64
}

func validMemberLimits(limits map[string]int64) error {
	for name, limit := range limits {
		if !validBoundedLimit(limit) || !canonicalMemberName(name) {
			return fmt.Errorf("invalid artifact member or limit %q", name)
		}
	}
	return nil
}

func strictManifestCheck(raw []byte, entries map[string]string) error {
	lines := make([]string, 0, len(entries))
	for name, digest := range entries {
		if !canonicalMemberName(name) || !capsuleDigest(digest) {
			return fmt.Errorf("invalid manifest entry %q", name)
		}
		lines = append(lines, digest+"  "+name+"\n")
	}
	sort.Strings(lines)
	if strings.Join(lines, "") != string(raw) {
		return fmt.Errorf("noncanonical artifact manifest")
	}
	return nil
}

func sortedMembers(entries map[string]string) []string {
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
