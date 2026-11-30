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
	if !includeOpenAI {
		var node yaml.Node
		decoder := yaml.NewDecoder(bytes.NewReader(data))
		if decodeErr := decoder.Decode(&node); decodeErr != nil || len(node.Content) != 1 || node.Content[0].Kind != yaml.MappingNode {
			return nil, errors.New("invalid OCR profiles")
		}
		var extra any
		if decodeErr := decoder.Decode(&extra); decodeErr != io.EOF {
			return nil, errors.New("invalid OCR profiles")
		}
		mapping := node.Content[0]
		filtered := make([]*yaml.Node, 0, len(mapping.Content))
		for i := 0; i+1 < len(mapping.Content); i += 2 {
			if mapping.Content[i].Value != "openai-frameworks-standard" {
				filtered = append(filtered, mapping.Content[i], mapping.Content[i+1])
			}
		}
		mapping.Content = filtered
		data, err = yaml.Marshal(&node)
		if err != nil {
			return nil, errors.New("invalid OCR profiles")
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
		if !ok || openai.OrganizationID == "" || openai.ProjectID == "" || openai.ClientEmail != "" || openai.WorkspaceID != "" {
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
