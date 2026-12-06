package adminportal

import (
	"os"
	"path/filepath"
)

func readHolds(dir string) map[string]bool {
	causes := make(map[string]bool)
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		causes["holds"] = true
		return causes
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		causes["holds"] = true
		return causes
	}
	for _, entry := range entries {
		reason := "holds"
		switch entry.Name() {
		case "operator-hold":
			reason = "operator"
		case "restore-hold":
			reason = "restore"
		case "deploy-hold":
			reason = "deploy"
		case "connector-secret-hold":
			reason = "connector_secret"
		}
		info, err := os.Lstat(filepath.Join(dir, entry.Name()))
		if err != nil || !info.Mode().IsRegular() || info.Size() > 9 {
			reason = "holds"
		} else {
			data, readErr := os.ReadFile(filepath.Join(dir, entry.Name()))
			if readErr != nil || (string(data) != "held\n" && string(data) != "clearing\n") {
				reason = "holds"
			}
		}
		causes[reason] = true
	}
	return causes
}
