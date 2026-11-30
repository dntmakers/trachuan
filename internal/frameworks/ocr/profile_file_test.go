package ocr

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestProfileFile_IgnoresHomeOverride(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	profileDir := filepath.Join(dir, ".config", "trachuan")
	if makeErr := os.MkdirAll(profileDir, 0700); makeErr != nil {
		t.Fatal(makeErr)
	}
	data := []byte("google-vision-trachuan:\n  client_email: fake@example.test\n  project_id: fake\nclaude-commercial-standard:\n  organization_id: fake\n  workspace_id: fake\n")
	if writeErr := os.WriteFile(filepath.Join(profileDir, "ocr-profiles.yaml"), data, 0600); writeErr != nil {
		t.Fatal(writeErr)
	}
	t.Setenv("HOME", dir)
	profiles, err := LoadProfiles()
	if err == nil && profiles["google-vision-trachuan"].ClientEmail == "fake@example.test" {
		t.Fatal("accepted HOME override")
	}
}

func TestProfileFile_Read(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "profiles.yaml")
	data := []byte("google-vision-trachuan:\n  client_email: service@example.test\n  project_id: project\nclaude-commercial-standard:\n  organization_id: org\n  workspace_id: workspace\n")
	if writeErr := os.WriteFile(name, data, 0600); writeErr != nil {
		t.Fatal(writeErr)
	}
	profiles, err := readProfiles(name)
	if runtime.GOOS != "darwin" {
		if err == nil {
			t.Fatal("accepted profile without supported ACL checks")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := profiles["google-vision-trachuan"].MatchGoogle([]byte(`{"type":"service_account","client_email":"service@example.test","project_id":"project"}`)); err != nil {
		t.Fatal(err)
	}
	withOpenAI := append(append([]byte(nil), data...), []byte("openai-frameworks-standard:\n  organization_id: org\n  project_id: project\n")...)
	if err := os.WriteFile(name, withOpenAI, 0600); err != nil {
		t.Fatal(err)
	}
	openAIProfiles, openAIErr := readProfiles(name)
	if openAIErr != nil || openAIProfiles["openai-frameworks-standard"].ProjectID != "project" {
		t.Fatalf("OpenAI profile: %v", openAIErr)
	}
	if err := os.Chmod(name, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := readProfiles(name); err == nil {
		t.Fatal("accepted unsafe permissions")
	}
	if err := os.Chmod(name, 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.yaml")
	if err := os.Symlink(name, link); err != nil {
		t.Fatal(err)
	}
	if _, err := readProfiles(link); err == nil {
		t.Fatal("accepted symlink")
	}
	for _, bad := range []string{
		"google-vision-trachuan:\n  client_email: x\n  project_id: y\n",
		string(data) + "  unknown: value\n",
		string(data) + "openai-frameworks-standard:\n  project_id: project\n",
		string(data) + "openai-frameworks-standard:\n  organization_id: org\n",
		string(data) + "google-vision-trachuan:\n  client_email: x\n  project_id: y\n",
	} {
		if err := os.WriteFile(name, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readProfiles(name); err == nil {
			t.Fatal("accepted invalid profile file")
		}
	}
}

func TestProfileFile_OpenAIOnlyValidatedWhenSelected(t *testing.T) {
	requireOCRFS(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "profiles.yaml")
	data := "google-vision-trachuan:\n  client_email: a@example.test\n  project_id: p\nclaude-commercial-standard:\n  organization_id: o\n  workspace_id: w\nopenai-frameworks-standard:\n  invalid_field: value\n"
	if err = os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if _, readErr := readProfilesMode(path, false); readErr == nil {
		t.Fatal("accepted unknown field in unused OpenAI profile")
	}
	if _, err = readProfilesMode(path, true); err == nil {
		t.Fatal("accepted invalid selected OpenAI profile")
	}
	base := "google-vision-trachuan:\n  client_email: a@example.test\n  project_id: p\nclaude-commercial-standard:\n  organization_id: o\n  workspace_id: w\nopenai-frameworks-standard:\n  organization_id: org\n  project_id: project\n"
	for _, bad := range []string{
		strings.Replace(base, "client_email: a@example.test", "client_email: 123", 1),
		strings.Replace(base, "workspace_id: w", "workspace_id: [w]", 1),
		strings.Replace(base, "project_id: project", "project_id: 123", 1),
		base + "openai-frameworks-standard:\n  organization_id: org\n  project_id: project\n",
	} {
		if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		for _, selected := range []bool{false, true} {
			if _, err := readProfilesMode(path, selected); err == nil {
				t.Fatalf("accepted invalid profiles selected=%v: %s", selected, bad)
			}
		}
	}
}
