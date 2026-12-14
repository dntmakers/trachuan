package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/fixture"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
	"danny.vn/trachuan/internal/releaseverify"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sys/unix"
)

var connectFixtureDB = func(ctx context.Context, database string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, database)
	if err != nil {
		return nil, err
	}
	if err = pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

var runFixtureCapture = fixture.Capture

type extraURLs []string

func (e *extraURLs) String() string { return "" }
func (e *extraURLs) Set(v string) error {
	if len(*e) >= 7 {
		return errors.New("too many URLs")
	}
	*e = append(*e, v)
	return nil
}
func cleanAbsolute(path string) bool { return filepath.IsAbs(path) && filepath.Clean(path) == path }

func runSGFixtures(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	usage := func() int { _, _ = fmt.Fprintln(stderr, "invalid fixture capture arguments"); return 2 }
	fail := func(category string) int { _, _ = fmt.Fprintln(stderr, category); return 1 }
	if len(args) == 0 || args[0] != "capture" {
		return usage()
	}
	flags := flag.NewFlagSet("sg-fixtures capture", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	id := flags.String("id", "", "")
	storePath := flags.String("store", "", "")
	manifestPath := flags.String("manifest", "", "")
	permissionPath := flags.String("permission", "", "")
	clock := flags.Bool("clock-synced", false, "")
	resume := flags.Bool("resume", false, "")
	var extra extraURLs
	flags.Var(&extra, "extra", "")
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 || len(*id) > 32 || !regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`).MatchString(*id) || !cleanAbsolute(*storePath) || !cleanAbsolute(*manifestPath) || !cleanAbsolute(*permissionPath) || !*clock {
		return usage()
	}
	for _, u := range extra {
		if _, err := transport.Route(u); err != nil {
			return usage()
		}
	}
	agent := os.Getenv("CORPUS_SSO_USER_AGENT")
	database := os.Getenv("CORPUS_DATABASE_URL")
	if agent == "" || database == "" {
		return usage()
	}
	client, err := transport.New(transport.Config{UserAgent: agent})
	if err != nil {
		return usage()
	}
	permission, err := fixture.LoadPermission(*permissionPath)
	if err != nil {
		return fail("permission record unavailable")
	}
	if err = fixture.CheckPermission(permission, time.Now(), *clock); err != nil {
		return fail("permission record unavailable")
	}
	dir, err := ssoDir()
	if err != nil {
		return fail("session unavailable")
	}
	status, err := admission.Inspect(dir)
	if err != nil {
		return fail(admissionError(err))
	}
	if status.Crashed {
		return fail("session unavailable")
	}
	if status.Paused {
		return fail("session paused")
	}
	pool, err := connectFixtureDB(ctx, database)
	if err != nil {
		return fail("database unavailable")
	}
	if pool != nil {
		defer pool.Close()
	}
	category := captureSession(ctx, dir, pool, client, *id, *storePath, *manifestPath, *permissionPath, *clock, *resume, extra, stdout)
	if category != "" {
		return fail(category)
	}
	return 0
}

func captureSession(ctx context.Context, dir string, pool *pgxpool.Pool, client *transport.Client, id, storePath, manifestPath, permissionPath string, clock, resume bool, extra []string, stdout io.Writer) (category string) {
	session, err := admission.Open(dir, admission.Config{RPS: 1, Concurrency: 1, Profile: "fixture-serial"})
	if err != nil {
		return admissionError(err)
	}
	defer func() {
		if closeErr := session.Close(); closeErr != nil {
			category = admissionError(closeErr)
		}
	}()
	objects, err := sgcache.Open(storePath, "fixtures", id)
	if err != nil {
		return "store unavailable"
	}
	manifest, err := openFixtureManifest(manifestPath, resume)
	if err != nil {
		return "manifest unavailable"
	}
	defer func() {
		if finishErr := finishFixtureManifest(manifestPath, manifest, resume); finishErr != nil {
			category = "manifest unavailable"
		}
	}()
	recorded := map[int]fixture.Progress{}
	if resume {
		recorded, err = fixture.ReadCaptureManifest(manifest, id, extra)
		if err != nil {
			return "manifest unavailable"
		}
	}
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		return "capture failed"
	}
	cfg := fixture.Config{ID: id, Extra: extra, Resume: resume, ClockSynced: clock, Permission: func() (fixture.Permission, error) { return fixture.LoadPermission(permissionPath) }, Now: time.Now, Gate: session, Store: ledger.New(pool), Fetcher: client, Objects: objects, Manifest: manifest, Recorded: recorded, Session: hex.EncodeToString(random[:])}
	result, err := runFixtureCapture(ctx, cfg)
	if err != nil {
		if errors.Is(err, admission.ErrPaused) || errors.Is(err, admission.ErrWindowClosed) || errors.Is(err, admission.ErrClock) {
			return admissionError(err)
		}
		return "capture failed"
	}
	return writeFixtureResult(stdout, result)
}

func writeFixtureResult(stdout io.Writer, result fixture.Result) string {
	report := struct {
		Recorded int    `json:"recorded"`
		Attempts int    `json:"attempts"`
		Skipped  int    `json:"skipped"`
		Stopped  string `json:"stopped"`
	}{result.Recorded, result.Attempts, result.Skipped, result.Stopped}
	if err := json.NewEncoder(stdout).Encode(report); err != nil {
		return "capture failed"
	}
	switch result.Stopped {
	case "":
		if result.Skipped > 0 {
			return "capture failed"
		}
		return ""
	case "window_closed":
		return "outside the collection window"
	case "denied":
		return "session paused"
	case "permission":
		return "permission record unavailable"
	default:
		return "capture failed"
	}
}

func finishFixtureManifest(path string, file *os.File, resume bool) error {
	var result error
	if !resume {
		var opened unix.Stat_t
		if err := unix.Fstat(int(file.Fd()), &opened); err != nil {
			result = err
		} else if opened.Size == 0 {
			dir, err := releaseverify.OpenPrivateDirectory(filepath.Dir(path))
			if err != nil {
				result = err
			} else {
				var current unix.Stat_t
				if err = unix.Fstatat(int(dir.Fd()), filepath.Base(path), &current, unix.AT_SYMLINK_NOFOLLOW); err != nil {
					result = err
				} else if current.Dev != opened.Dev || current.Ino != opened.Ino || current.Size != 0 || current.Mode&unix.S_IFMT != unix.S_IFREG {
					result = errors.New("manifest changed")
				} else {
					result = unix.Unlinkat(int(dir.Fd()), filepath.Base(path), 0)
				}
				result = errors.Join(result, dir.Close())
			}
		}
	}
	return errors.Join(result, file.Close())
}

func openFixtureManifest(path string, resume bool) (*os.File, error) {
	flags := unix.O_RDWR | unix.O_APPEND | unix.O_CLOEXEC | unix.O_NOFOLLOW | unix.O_NONBLOCK
	if !resume {
		flags |= unix.O_CREAT | unix.O_EXCL
	}
	dir, err := releaseverify.OpenPrivateDirectory(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	fd, err := unix.Openat(int(dir.Fd()), filepath.Base(path), flags, 0600)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "manifest")
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&07777 != 0600 || st.Uid != uint32(os.Getuid()) || st.Nlink != 1 {
		_ = finishFixtureManifest(path, f, resume)
		return nil, errors.New("unsafe manifest")
	}
	if err = releaseverify.ValidatePrivateFile(f); err != nil {
		_ = finishFixtureManifest(path, f, resume)
		return nil, err
	}
	return f, nil
}
