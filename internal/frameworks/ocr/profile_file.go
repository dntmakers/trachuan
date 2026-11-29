package ocr

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"strconv"

	"danny.vn/trachuan/internal/releaseverify"
	"gopkg.in/yaml.v3"
)

func LoadProfiles() (map[string]Profile, error) {
	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil || account.HomeDir == "" {
		return nil, errors.New("cannot determine account home")
	}
	return readProfiles(filepath.Join(account.HomeDir, ".config", "trachuan", "ocr-profiles.yaml"))
}

func readProfiles(path string) (map[string]Profile, error) {
	data, err := releaseverify.ReadPrivateFile(path, 65536)
	if err != nil {
		return nil, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	var profiles map[string]Profile
	if err := decoder.Decode(&profiles); err != nil {
		return nil, errors.New("invalid OCR profiles")
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, errors.New("invalid OCR profiles")
	}
	if len(profiles) < 2 || len(profiles) > 3 {
		return nil, errors.New("invalid OCR profiles")
	}
	google, ok := profiles["google-vision-trachuan"]
	if !ok || google.ClientEmail == "" || google.ProjectID == "" || google.OrganizationID != "" || google.WorkspaceID != "" {
		return nil, errors.New("invalid Google profile")
	}
	claude, ok := profiles["claude-commercial-standard"]
	if !ok || claude.OrganizationID == "" || claude.WorkspaceID == "" || claude.ClientEmail != "" || claude.ProjectID != "" {
		return nil, errors.New("invalid Claude profile")
	}
	if len(profiles) == 3 {
		openai, ok := profiles["openai-frameworks-standard"]
		if !ok || openai.OrganizationID == "" || openai.ProjectID == "" || openai.ClientEmail != "" || openai.WorkspaceID != "" {
			return nil, errors.New("invalid OpenAI profile")
		}
	}
	return profiles, nil
}
