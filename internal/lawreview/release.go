package lawreview

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/knowledge"
	"danny.vn/trachuan/internal/pgrestore"
	"golang.org/x/sys/unix"
)

type Recipes struct {
	Dense, Chunk, Lexical, Retrieval json.RawMessage
}

type Release struct {
	Country, Rel, ManifestSHA256, DumpObject, DumpPath, DumpSHA256 string
	DumpFile                                                       *os.File
	SchemaVersion                                                  int
	DumpSize                                                       int64
	Extensions                                                     map[string]string
	Recipes                                                        Recipes
}

type Config struct {
	BuilderURL, BuilderRole, Template, PgRestore, TempDir string
}

func NewConfig(builderURL, template, pgRestore string) Config {
	return Config{BuilderURL: builderURL, BuilderRole: "corpus_builder", Template: template, PgRestore: pgRestore}
}

func Freeze(ctx context.Context, release Release, links []knowledge.ControlLawLink, cfg Config) (map[string]Document, error) {
	if release.SchemaVersion != 9 {
		return nil, fmt.Errorf("unsupported law schema version %d", release.SchemaVersion)
	}
	validHash := regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString
	if release.Country == "" || release.Rel == "" || !validHash(release.ManifestSHA256) || !validHash(release.DumpSHA256) || release.DumpSize < 0 || release.DumpObject == "" || cfg.BuilderURL == "" || cfg.BuilderRole == "" || cfg.Template == "" || cfg.PgRestore == "" {
		return nil, fmt.Errorf("invalid verified release record or restore configuration")
	}
	if len(release.Extensions) != 2 || release.Extensions["vector"] == "" || release.Extensions["ltree"] == "" {
		return nil, fmt.Errorf("invalid verified extension versions")
	}
	for _, raw := range []json.RawMessage{release.Recipes.Dense, release.Recipes.Chunk, release.Recipes.Lexical, release.Recipes.Retrieval} {
		var object map[string]json.RawMessage
		if err := json.Unmarshal(raw, &object); err != nil || len(object) == 0 || !exactjson.EqualJSON(raw, raw) {
			return nil, fmt.Errorf("invalid verified release recipes")
		}
	}
	for _, link := range links {
		if !strings.HasPrefix(link.TargetKey, release.Country+":") {
			return nil, fmt.Errorf("target country does not match release")
		}
	}
	if (release.DumpFile == nil) != (cfg.TempDir == "") {
		return nil, fmt.Errorf("dump file and temporary directory must be set together")
	}
	var (
		path    string
		cleanup func()
		err     error
	)
	if release.DumpFile != nil {
		path, cleanup, err = copyVerifiedFile(cfg.TempDir, release.DumpFile, release.DumpSHA256, release.DumpSize)
	} else {
		path, cleanup, err = pgrestore.CopyVerified(release.DumpPath, release.DumpSHA256, release.DumpSize)
	}
	if err != nil {
		return nil, fmt.Errorf("copy law dump: %w", err)
	}
	defer cleanup()
	return restoreSnapshot(ctx, cfg, path, release, links)
}

func validateTempDir(path string) error {
	if path == "" || strings.ContainsRune(path, 0) || !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return fmt.Errorf("temporary directory must be a clean absolute path")
	}
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open root for temporary directory: %w", err)
	}
	for _, part := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if part == "" {
			continue
		}
		next, openErr := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		_ = unix.Close(fd)
		if openErr != nil {
			return fmt.Errorf("invalid temporary directory: %w", openErr)
		}
		fd = next
	}
	return unix.Close(fd)
}

func copyVerifiedFile(tempDir string, source *os.File, digest string, size int64) (string, func(), error) {
	if source == nil || size < 0 || size == int64(^uint64(0)>>1) {
		return "", nil, fmt.Errorf("invalid dump identity")
	}
	if err := validateTempDir(tempDir); err != nil {
		return "", nil, err
	}
	var st unix.Stat_t
	if err := unix.Fstat(int(source.Fd()), &st); err != nil || uint32(st.Mode)&unix.S_IFMT != unix.S_IFREG || st.Size != size {
		return "", nil, fmt.Errorf("dump size or type mismatch")
	}
	if _, err := source.Seek(0, io.SeekStart); err != nil {
		return "", nil, fmt.Errorf("seek dump: %w", err)
	}
	dir, err := os.MkdirTemp(tempDir, "lawreview-dump-")
	if err != nil {
		return "", nil, fmt.Errorf("create private dump directory: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	path := filepath.Join(dir, "dump")
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		cleanup()
		return "", nil, fmt.Errorf("create private dump: %w", err)
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(out, h), io.LimitReader(source, size+1))
	syncErr := out.Sync()
	closeErr := out.Close()
	if copyErr != nil || syncErr != nil || closeErr != nil || n != size || hex.EncodeToString(h.Sum(nil)) != digest {
		cleanup()
		return "", nil, fmt.Errorf("dump digest or size mismatch")
	}
	if _, err = source.Seek(0, io.SeekStart); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("rewind dump: %w", err)
	}
	return path, cleanup, nil
}
