package build

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStoredStep_RefusesEveryChange(t *testing.T) {
	for _, tc := range []struct {
		name, refusal string
		change        func(*testing.T, string, *recipe, map[string]*string)
	}{
		{"unchanged", "", func(*testing.T, string, *recipe, map[string]*string) {}},
		{"recipe", "inputs or recipe changed", func(_ *testing.T, _ string, r *recipe, _ map[string]*string) { r.Version++ }},
		{"input", "inputs or recipe changed", func(_ *testing.T, _ string, _ *recipe, inputs map[string]*string) {
			inputs["embed/manifest.json"] = new(digest([]byte("other")))
		}},
		{"retained output", "output validation failed", func(t *testing.T, dir string, _ *recipe, _ map[string]*string) {
			require.NoError(t, os.WriteFile(filepath.Join(dir, "build.json"), []byte("other"), 0600))
		}},
		{"hashed output", "output validation failed", func(t *testing.T, dir string, _ *recipe, _ map[string]*string) {
			require.NoError(t, os.WriteFile(filepath.Join(dir, "frameworks.dump"), []byte("other"), 0600))
		}},
		{"missing output", "output validation failed", func(t *testing.T, dir string, _ *recipe, _ map[string]*string) {
			require.NoError(t, os.Remove(filepath.Join(dir, "frameworks.dump")))
		}},
		{"unrecorded output", "output validation failed", func(t *testing.T, dir string, _ *recipe, _ map[string]*string) {
			require.NoError(t, os.WriteFile(filepath.Join(dir, "extra"), nil, 0600))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			tmp, target := filepath.Join(base, "tmp"), filepath.Join(base, "build")
			require.NoError(t, os.Mkdir(tmp, 0700))
			stage := newStagedOutputs(tmp)
			require.NoError(t, writeFile(tmp, "build.json", []byte("invented"), stage))
			require.NoError(t, writeFile(tmp, "frameworks.dump", []byte("invented"), stage))
			expected := recipe{Name: "build", Version: 1, Parameters: map[string]any{}}
			inputs := map[string]*string{"embed/manifest.json": new(digest([]byte("invented")))}
			require.NoError(t, seal(tmp, target, expected, inputs, stage))
			tc.change(t, target, &expected, inputs)
			err := new(runState).validateStep(base, "build", expected, inputs)
			if tc.refusal == "" {
				require.NoError(t, err)
			} else {
				require.EqualError(t, err, tc.refusal)
			}
		})
	}
}

func TestSeal_RefusesNestedSyncFolderBeforeTheManifest(t *testing.T) {
	base := t.TempDir()
	tmp, target := filepath.Join(base, "tmp"), filepath.Join(base, "build")
	require.NoError(t, os.MkdirAll(filepath.Join(tmp, "nested", ".dropbox"), 0700))
	stage := newStagedOutputs(tmp)
	require.NoError(t, writeFile(tmp, "artifact", []byte("invented"), stage))
	err := seal(tmp, target, recipe{Name: "build", Version: 1}, nil, stage)
	require.ErrorIs(t, err, errUnsafePath)
	require.NoFileExists(t, filepath.Join(tmp, "manifest.json"))
	require.NoDirExists(t, target)
}
