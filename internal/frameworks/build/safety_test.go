package build

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/registry"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestRun_RequiresDirectories(t *testing.T) {
	for _, name := range []string{"FRAMEWORKS_SOURCE_DIR", "FRAMEWORKS_WORK_DIR"} {
		t.Run(name, func(t *testing.T) {
			fixture(t)
			t.Setenv(name, "")
			require.ErrorContains(t, testRun(context.Background(), "20990101", &bytes.Buffer{}), name)
		})
	}
}

func TestRun_RefusesSyncFolders(t *testing.T) {
	for _, name := range []string{"FRAMEWORKS_SOURCE_DIR", "FRAMEWORKS_WORK_DIR"} {
		for _, folder := range []string{"Library/Mobile Documents", "Library/CloudStorage/Provider", "Dropbox", "Google Drive", "OneDrive", "OneDrive - Company", "Desktop", "Documents", "reported", "marker", "symlink"} {
			t.Run(name+"/"+folder, func(t *testing.T) {
				fixture(t)
				home := os.Getenv("HOME")
				root := filepath.Join(home, folder)
				require.NoError(t, os.MkdirAll(root, 0700))
				switch folder {
				case "reported":
					require.NoError(t, os.Mkdir(filepath.Join(home, ".dropbox"), 0700))
					data, err := json.Marshal(map[string]any{"business": map[string]string{"path": root}})
					require.NoError(t, err)
					require.NoError(t, os.WriteFile(filepath.Join(home, ".dropbox/info.json"), data, 0600))
				case "marker":
					require.NoError(t, os.WriteFile(filepath.Join(root, ".dropbox"), nil, 0600))
				case "symlink":
					root = filepath.Join(home, "Dropbox")
					require.NoError(t, os.Mkdir(root, 0700))
					link := filepath.Join(home, "alias")
					require.NoError(t, os.Symlink(root, link))
					t.Setenv(name, link)
				}
				if folder != "symlink" {
					t.Setenv(name, filepath.Join(root, "nested"))
				}
				err := testRun(context.Background(), "20990101", &bytes.Buffer{})
				require.ErrorContains(t, err, "sync folder refused")
				if folder == "Library/CloudStorage/Provider" {
					require.Contains(t, err.Error(), "CloudStorage")
				} else {
					require.Contains(t, err.Error(), filepath.Base(root))
				}
			})
		}
	}
}

func TestRun_ProcessProtection(t *testing.T) {
	work := fixture(t)
	require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
	path, err := filepath.EvalSymlinks(os.Getenv("TMPDIR"))
	require.NoError(t, err)
	realWork, err := filepath.EvalSymlinks(work)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(realWork, "tmp"), path)
	var limit unix.Rlimit
	require.NoError(t, unix.Getrlimit(unix.RLIMIT_CORE, &limit))
	require.Zero(t, limit.Cur)
	require.Zero(t, limit.Max)
}

func TestCheckSync_CaseAndClientConfiguration(t *testing.T) {
	for _, folder := range []string{"dropbox", "onedrive - Company"} {
		t.Run(folder, func(t *testing.T) {
			home := t.TempDir()
			home, err := filepath.EvalSymlinks(home)
			require.NoError(t, err)
			root := filepath.Join(home, folder)
			require.NoError(t, os.Mkdir(root, 0700))
			require.ErrorContains(t, checkSync(filepath.Join(root, "nested"), home), "sync folder refused")
		})
	}
	t.Run("configuration is not a root marker", func(t *testing.T) {
		home := t.TempDir()
		home, err := filepath.EvalSymlinks(home)
		require.NoError(t, err)
		require.NoError(t, os.Mkdir(filepath.Join(home, ".dropbox"), 0700))
		require.NoError(t, os.WriteFile(filepath.Join(home, ".dropbox/info.json"), []byte(`{"personal":{"path":"/invented/sync"}}`), 0600))
		require.NoError(t, checkSync(filepath.Join(home, "ordinary"), home))
	})
}

func TestRun_RefusesUncreatedOneDriveVariant(t *testing.T) {
	fixture(t)
	t.Setenv("FRAMEWORKS_WORK_DIR", filepath.Join(os.Getenv("HOME"), "OneDrive - NewCompany", "artifacts"))
	err := testRun(context.Background(), "20990101", &bytes.Buffer{})
	require.ErrorContains(t, err, "sync folder refused")
	require.ErrorContains(t, err, "OneDrive - NewCompany")
}

func TestRun_ResolvesSymlinkBeforeParent(t *testing.T) {
	for _, name := range []string{"FRAMEWORKS_SOURCE_DIR", "FRAMEWORKS_WORK_DIR"} {
		t.Run(name, func(t *testing.T) {
			fixture(t)
			root := filepath.Dir(os.Getenv("FRAMEWORKS_SOURCE_DIR"))
			child := filepath.Join(os.Getenv("HOME"), "Documents", "child")
			require.NoError(t, os.MkdirAll(child, 0700))
			link := filepath.Join(root, "link")
			require.NoError(t, os.Symlink(child, link))
			t.Setenv(name, link+"/../source")
			err := testRun(context.Background(), "20990101", &bytes.Buffer{})
			require.ErrorContains(t, err, "sync folder refused")
			require.ErrorContains(t, err, "Documents")
		})
	}
}

func TestRun_RefusesNestedSyncDirectories(t *testing.T) {
	for _, directory := range []string{"20990101", "tmp", "20990101/snapshot", "20990101/.tmp-parse-leftover"} {
		for _, kind := range []string{"reported", "marker"} {
			t.Run(directory+"/"+kind, func(t *testing.T) {
				work := fixture(t)
				root := filepath.Join(work, directory)
				require.NoError(t, os.MkdirAll(root, 0700))
				if strings.HasPrefix(directory, "20990101/") {
					require.NoError(t, RunOptions{}.writeRunMode(filepath.Join(work, "20990101")))
				}
				if kind == "marker" {
					require.NoError(t, os.WriteFile(filepath.Join(root, ".dropbox"), nil, 0600))
				} else {
					home := os.Getenv("HOME")
					require.NoError(t, os.Mkdir(filepath.Join(home, ".dropbox"), 0700))
					data, err := json.Marshal(map[string]any{"business": map[string]string{"path": root}})
					require.NoError(t, err)
					require.NoError(t, os.WriteFile(filepath.Join(home, ".dropbox/info.json"), data, 0600))
				}
				err := testRun(context.Background(), "20990101", &bytes.Buffer{})
				require.ErrorContains(t, err, "sync folder refused")
				require.ErrorContains(t, err, filepath.Base(root))
			})
		}
	}
}

func TestSnapshot_UsesCheckedSource(t *testing.T) {
	fixture(t)
	source := os.Getenv("FRAMEWORKS_SOURCE_DIR")
	link := filepath.Join(filepath.Dir(source), "source-link")
	require.NoError(t, os.Symlink(source, link))
	t.Setenv("FRAMEWORKS_SOURCE_DIR", link)
	checkedSource, _, err := prepare()
	require.NoError(t, err)
	require.NoError(t, os.Remove(link))
	require.NoError(t, os.Symlink(filepath.Join(filepath.Dir(source), "missing"), link))
	t.Setenv("FRAMEWORKS_SOURCE_DIR", link)
	_, err = snapshot(context.Background(), t.TempDir(), checkedSource)
	require.NoError(t, err)
}

func TestRun_RefusesNestedInputAndArtifactDirectories(t *testing.T) {
	t.Run("source", func(t *testing.T) {
		fixture(t)
		source := os.Getenv("FRAMEWORKS_SOURCE_DIR")
		nested := filepath.Join(source, "nested")
		require.NoError(t, os.Mkdir(nested, 0700))
		require.NoError(t, os.Rename(filepath.Join(source, "fw-alpha.json"), filepath.Join(nested, "fw-alpha.json")))
		require.NoError(t, os.WriteFile(filepath.Join(nested, ".dropbox"), nil, 0600))
		editRegistry(t, func(reg *registry.Registry) { reg.Frameworks[0].Files[0].Path = "nested/fw-alpha.json" })
		err := testRun(context.Background(), "20990101", &bytes.Buffer{})
		require.ErrorContains(t, err, "sync folder refused")
		require.ErrorContains(t, err, "nested")
	})
	t.Run("artifact", func(t *testing.T) {
		work := fixture(t)
		require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
		nested := filepath.Join(work, "20990101/snapshot/files")
		require.NoError(t, os.WriteFile(filepath.Join(nested, ".dropbox"), nil, 0600))
		err := testRun(context.Background(), "20990101", &bytes.Buffer{})
		require.ErrorContains(t, err, "sync folder refused")
		require.ErrorContains(t, err, "files")
	})
}

func TestRealPath_RejectsParentAfterFile(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "file")
	require.NoError(t, os.WriteFile(file, nil, 0600))
	_, err := realPath(file + "/../target")
	require.Error(t, err)
}

func TestRealPath_RelativeToSymlinkWorkingDirectory(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "actual", "child")
	require.NoError(t, os.MkdirAll(child, 0700))
	link := filepath.Join(root, "link")
	require.NoError(t, os.Symlink(child, link))
	t.Chdir(link)
	t.Setenv("PWD", link)
	path, err := realPath("../target")
	require.NoError(t, err)
	realRoot, err := filepath.EvalSymlinks(root)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(realRoot, "actual", "target"), path)
}

func TestContained_SeparatesCaseSensitivePaths(t *testing.T) {
	require.True(t, contained("/synthetic/work/child", "/synthetic/work"))
	require.False(t, contained("/synthetic/WORK/child", "/synthetic/work"))
	require.False(t, contained("/synthetic/work-other/child", "/synthetic/work"))
}

func TestCheckedDirectory_RefusesAccountHomeSyncFolderWhenHomeOverridden(t *testing.T) {
	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	require.NoError(t, err)
	require.NotEmpty(t, account.HomeDir)
	t.Setenv("HOME", t.TempDir())
	_, err = CheckedDirectory(filepath.Join(account.HomeDir, "Documents"))
	require.ErrorContains(t, err, "sync folder refused")
}

func TestCheckedDirWithHomes_RefusesSyncedFolderInEitherHome(t *testing.T) {
	for _, folder := range []string{"Library/Mobile Documents", "Library/CloudStorage/Provider", "Dropbox", "Google Drive", "OneDrive", "OneDrive - Company", "Desktop", "Documents", "uncreated-onedrive", "reported", "symlink"} {
		t.Run("account/"+folder, func(t *testing.T) {
			envHome := t.TempDir()
			accountHome := t.TempDir()
			var target string
			switch folder {
			case "uncreated-onedrive":
				target = filepath.Join(accountHome, "OneDrive - NewCompany", "nested")
			case "reported":
				synced := filepath.Join(t.TempDir(), "custom-dropbox")
				require.NoError(t, os.MkdirAll(synced, 0700))
				require.NoError(t, os.Mkdir(filepath.Join(accountHome, ".dropbox"), 0700))
				data, err := json.Marshal(map[string]any{"business": map[string]string{"path": synced}})
				require.NoError(t, err)
				require.NoError(t, os.WriteFile(filepath.Join(accountHome, ".dropbox/info.json"), data, 0600))
				target = filepath.Join(synced, "nested")
			case "symlink":
				synced := filepath.Join(accountHome, "Documents")
				require.NoError(t, os.MkdirAll(synced, 0700))
				link := filepath.Join(t.TempDir(), "alias")
				require.NoError(t, os.Symlink(synced, link))
				target = filepath.Join(link, "nested")
			default:
				synced := filepath.Join(accountHome, folder)
				require.NoError(t, os.MkdirAll(synced, 0700))
				target = filepath.Join(synced, "nested")
			}
			_, err := checkedDirWithHomes(target, envHome, accountHome)
			require.ErrorContains(t, err, "sync folder refused")
		})
	}
	t.Run("env_home_still_refused", func(t *testing.T) {
		envHome := t.TempDir()
		accountHome := t.TempDir()
		synced := filepath.Join(envHome, "Documents")
		require.NoError(t, os.MkdirAll(synced, 0700))
		_, err := checkedDirWithHomes(filepath.Join(synced, "nested"), envHome, accountHome)
		require.ErrorContains(t, err, "sync folder refused")
	})
	t.Run("ordinary_paths_allowed_with_dropbox_config_dirs", func(t *testing.T) {
		envHome := t.TempDir()
		accountHome := t.TempDir()
		for _, home := range []string{envHome, accountHome} {
			require.NoError(t, os.Mkdir(filepath.Join(home, ".dropbox"), 0700))
			require.NoError(t, os.WriteFile(filepath.Join(home, ".dropbox/info.json"), []byte(`{"personal":{"path":"/invented/sync"}}`), 0600))
		}
		for _, candidate := range []string{filepath.Join(envHome, "ordinary"), filepath.Join(accountHome, "ordinary"), filepath.Join(t.TempDir(), "ordinary")} {
			got, err := checkedDirWithHomes(candidate, envHome, accountHome)
			require.NoError(t, err)
			expected, err := realPath(candidate)
			require.NoError(t, err)
			require.Equal(t, expected, got)
		}
	})
	t.Run("empty_account_home_keeps_env_home_check", func(t *testing.T) {
		envHome := t.TempDir()
		_, err := checkedDirWithHomes(filepath.Join(envHome, "Documents", "nested"), envHome, "")
		require.ErrorContains(t, err, "sync folder refused")
		_, err = checkedDirWithHomes(filepath.Join(envHome, "ordinary"), envHome, "")
		require.NoError(t, err)
	})
}

func TestSyncHomes_AccountLookupHandling(t *testing.T) {
	t.Run("returns_both_homes", func(t *testing.T) {
		var lookedUp string
		homes, err := syncHomes(
			func() (string, error) { return "/synthetic/env-home", nil },
			func(uid string) (*user.User, error) {
				lookedUp = uid
				return &user.User{HomeDir: "/synthetic/account-home"}, nil
			},
			501,
		)
		require.NoError(t, err)
		require.Equal(t, "501", lookedUp)
		require.Equal(t, []string{"/synthetic/env-home", "/synthetic/account-home"}, homes)
	})
	t.Run("unknown_user_keeps_env_home", func(t *testing.T) {
		homes, err := syncHomes(
			func() (string, error) { return "/synthetic/env-home", nil },
			func(string) (*user.User, error) { return nil, user.UnknownUserIdError(99999) },
			99999,
		)
		require.NoError(t, err)
		require.Equal(t, []string{"/synthetic/env-home"}, homes)
	})
	t.Run("lookup_error_returned", func(t *testing.T) {
		sentinel := errors.New("directory service unavailable")
		_, err := syncHomes(
			func() (string, error) { return "/synthetic/env-home", nil },
			func(string) (*user.User, error) { return nil, sentinel },
			501,
		)
		require.ErrorIs(t, err, sentinel)
	})
	t.Run("empty_account_home_keeps_env_home", func(t *testing.T) {
		homes, err := syncHomes(
			func() (string, error) { return "/synthetic/env-home", nil },
			func(string) (*user.User, error) { return &user.User{HomeDir: ""}, nil },
			501,
		)
		require.NoError(t, err)
		require.Equal(t, []string{"/synthetic/env-home"}, homes)
	})
	t.Run("user_home_error_returned", func(t *testing.T) {
		sentinel := errors.New("home unset")
		_, err := syncHomes(
			func() (string, error) { return "", sentinel },
			func(string) (*user.User, error) { return &user.User{HomeDir: "/synthetic/account-home"}, nil },
			501,
		)
		require.ErrorIs(t, err, sentinel)
	})
}

func TestCheckedDirWithHomes_IgnoresMissingAccountHome(t *testing.T) {
	envHome := t.TempDir()
	target := filepath.Join(t.TempDir(), "work")
	require.NoError(t, os.Mkdir(target, 0700))
	_, err := checkedDirWithHomes(target, envHome, filepath.Join(t.TempDir(), "nonexistent"))
	require.NoError(t, err)
	_, err = checkedDirWithHomes(target, filepath.Join(t.TempDir(), "nonexistent"))
	require.Error(t, err)
}
