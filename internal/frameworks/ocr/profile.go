package ocr

import (
	"encoding/json"
	"errors"
	"net/http"
)

type Profile struct {
	ClientEmail    string `yaml:"client_email"`
	ProjectID      string `yaml:"project_id"`
	OrganizationID string `yaml:"organization_id"`
	WorkspaceID    string `yaml:"workspace_id"`
}

func (p Profile) MatchGoogle(credentials []byte) error {
	var identity struct {
		Type        string `json:"type"`
		ClientEmail string `json:"client_email"`
		ProjectID   string `json:"project_id"`
	}
	if json.Unmarshal(credentials, &identity) != nil || identity.Type != "service_account" || p.ClientEmail == "" || p.ProjectID == "" || identity.ClientEmail != p.ClientEmail || identity.ProjectID != p.ProjectID {
		return errors.New("vision identity does not match approved profile")
	}
	return nil
}

func (p Profile) MatchClaude(headers http.Header) error {
	org := headers.Values("Anthropic-Organization-Id")
	workspace := headers.Values("Anthropic-Workspace-Id")
	if p.OrganizationID == "" || p.WorkspaceID == "" || len(org) != 1 || len(workspace) != 1 || org[0] != p.OrganizationID || workspace[0] != p.WorkspaceID {
		return errors.New("checker identity does not match approved profile")
	}
	return nil
}
