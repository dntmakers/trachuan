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
	return readProfilesMode(path, true)
}

func readProfilesMode(path string, includeOpenAI bool) (map[string]Profile, error) {
	data, err := releaseverify.ReadPrivateFile(path, 65536)
	if err != nil {
		return nil, err
	}
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil || len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("invalid OCR profiles")
	}
	for i := 0; i < len(document.Content[0].Content); i += 2 {
		name := document.Content[0].Content[i].Value
		allowed := map[string]map[string]bool{
			"google-vision-trachuan":     {"client_email": true, "project_id": true},
			"claude-commercial-standard": {"organization_id": true, "workspace_id": true},
			"openai-frameworks-standard": {"organization_id": true, "project_id": true},
		}
		fields, ok := allowed[name]
		if !ok || document.Content[0].Content[i].Tag != "!!str" {
			return nil, errors.New("invalid OCR profiles")
		}
		value := document.Content[0].Content[i+1]
		if value.Kind != yaml.MappingNode {
			return nil, errors.New("invalid OCR profiles")
		}
		for j := 0; j < len(value.Content); j += 2 {
			if !fields[value.Content[j].Value] || value.Content[j].Tag != "!!str" || value.Content[j+1].Tag != "!!str" || value.Content[j+1].Kind != yaml.ScalarNode {
				return nil, errors.New("invalid OCR profiles")
			}
		}
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	var profiles map[string]Profile
	if err := decoder.Decode(&profiles); err != nil {
		return nil, errors.New("invalid OCR profiles")
	}
	var extra any
	if decodeErr := decoder.Decode(&extra); decodeErr != io.EOF {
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
		if !ok || openai.ClientEmail != "" || openai.WorkspaceID != "" || (includeOpenAI && (openai.OrganizationID == "" || openai.ProjectID == "")) {
			return nil, errors.New("invalid OpenAI profile")
		}
	}
	return profiles, nil
}

func loadProfilesMode(includeOpenAI bool) (map[string]Profile, error) {
	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil || account.HomeDir == "" {
		return nil, errors.New("cannot determine account home")
	}
	return readProfilesMode(filepath.Join(account.HomeDir, ".config", "trachuan", "ocr-profiles.yaml"), includeOpenAI)
}
