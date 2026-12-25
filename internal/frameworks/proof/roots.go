//go:build frameworksproof

package proof

import (
	"errors"
	"slices"
	"strings"

	"danny.vn/trachuan/internal/releaseverify"
)

type Roots struct {
	ID       string
	Releases []string
	Active   string
}

func (r Roots) Check(key string) error {
	if !validKey(key) {
		return fail(CodeUnsafePath, errors.New("unsafe record key"))
	}
	parts := strings.Split(key, "/")
	switch {
	case parts[0] == "proof" && len(parts) == 3 && parts[1] == "spent":
		if validID(r.ID) && parts[2] == r.ID+".json" {
			return nil
		}
	case parts[0] == "proof":
		if len(parts) >= 3 && parts[1] == r.ID && validID(r.ID) {
			return nil
		}
	case parts[0] == "release-inputs":
		if len(parts) >= 3 && r.Active != "" && parts[1] == "frameworks-"+r.Active && releaseverify.ValidFrameworksRelease(r.Active) {
			return nil
		}
	default:
		if len(parts) >= 2 && releaseverify.ValidFrameworksRelease(parts[0]) && slices.Contains(r.Releases, parts[0]) {
			return nil
		}
	}
	return fail(CodeUnsafePath, errors.New("record key outside allowed roots"))
}

func (r Roots) checkKeys(keys map[string]Member, seen map[string]bool) error {
	for key := range keys {
		if err := r.Check(key); err != nil {
			return err
		}
		folded := strings.ToLower(key)
		if seen[folded] {
			return fail(CodeUnsafePath, errors.New("aliased record key"))
		}
		seen[folded] = true
	}
	return nil
}

func stagePrefix(id, stage string) string { return "proof/" + id + "/" + stage + "/" }

func validKey(key string) bool {
	if key == "" || strings.HasPrefix(key, "/") {
		return false
	}
	for i := 0; i < len(key); i++ {
		if c := key[i]; c < 0x20 || c > 0x7e || c == '\\' {
			return false
		}
	}
	for _, part := range strings.Split(key, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func validID(s string) bool {
	if len(s) != 32 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func validStage(stage string) bool {
	switch stage {
	case "freeze", "run", "holdout", "check":
		return true
	}
	return false
}
