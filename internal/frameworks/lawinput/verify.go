package lawinput

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"danny.vn/trachuan/internal/lawreview"
	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

const (
	MaxManifestBytes int64 = 1 << 20
	MaxBundleBytes   int64 = 2 << 20
	MaxDumpBytes     int64 = 16 << 30
)

var hexSHA256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

type ReleaseEntry struct {
	Country        string `json:"country"`
	Rel            string `json:"rel"`
	Sequence       int64  `json:"sequence"`
	ManifestSHA256 string `json:"manifest_sha256"`
	DumpSHA256     string `json:"dump_sha256"`
	DumpSize       int64  `json:"dump_size"`
	SchemaVersion  int    `json:"schema_version"`
}

type Verified struct {
	Release       ReleaseEntry
	ManifestBytes []byte
	BundleBytes   []byte
	DumpObject    string
	DumpPath      string
	Extensions    map[string]string
	Recipes       lawreview.Recipes
	dumpFile      *os.File
}

func (v *Verified) Close() error {
	if v == nil || v.dumpFile == nil {
		return nil
	}
	f := v.dumpFile
	v.dumpFile = nil
	return f.Close()
}

type VerifierFunc func(ctx context.Context, kind releaseverify.Kind, country, rel string, manifest, bundle []byte) (*releaseverify.Result, error)

func Verify(ctx context.Context, sel Selection) (*Verified, error) {
	return VerifyWith(ctx, sel, releaseverify.Verify)
}

func VerifyWith(ctx context.Context, sel Selection, verify VerifierFunc) (*Verified, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("verify law input: %w", err)
	}
	if verify == nil {
		return nil, errors.New("verify law input: verifier unavailable")
	}
	if !validCountry(sel.Country) || !validRelease(sel.Rel) || !validInputDirPath(sel.Dir) {
		return nil, errors.New("verify law input: invalid selection")
	}
	dir, err := openInputDirectory(sel.Dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()

	if err = checkInputEntries(int(dir.Fd())); err != nil {
		return nil, err
	}
	manifestBytes, err := readRegularAt(int(dir.Fd()), "manifest.json", MaxManifestBytes)
	if err != nil {
		return nil, fmt.Errorf("read law manifest: %w", err)
	}
	bundleBytes, err := readRegularAt(int(dir.Fd()), "manifest.sigstore.json", MaxBundleBytes)
	if err != nil {
		return nil, fmt.Errorf("read law bundle: %w", err)
	}
	dumpFile, err := openRegularAt(int(dir.Fd()), "corpus.dump")
	if err != nil {
		return nil, fmt.Errorf("open law dump: %w", err)
	}
	keepDump := false
	defer func() {
		if !keepDump {
			_ = dumpFile.Close()
		}
	}()

	result, err := verify(ctx, releaseverify.Law, sel.Country, sel.Rel, manifestBytes, bundleBytes)
	if err != nil {
		return nil, fmt.Errorf("verify law signature: %w", err)
	}
	if result == nil || len(result.ManifestBytes) == 0 || len(result.BundleBytes) == 0 {
		return nil, errors.New("verify law signature: empty verified result")
	}
	manifestSum := sha256.Sum256(result.ManifestBytes)
	if result.SHA256 != hex.EncodeToString(manifestSum[:]) {
		return nil, errors.New("verify law signature: manifest hash mismatch")
	}
	verified, err := extractVerifiedMetadata(sel, result)
	if err != nil {
		return nil, err
	}
	if err = verifyOpenDump(dumpFile, verified.Release.DumpSHA256, verified.Release.DumpSize); err != nil {
		return nil, err
	}
	verified.DumpPath = filepath.Join(sel.Dir, "corpus.dump")
	verified.dumpFile = dumpFile
	keepDump = true
	return verified, nil
}

func openInputDirectory(path string) (*os.File, error) {
	if !validInputDirPath(path) {
		return nil, errors.New("law input directory must be a clean absolute path")
	}
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open law input root: %w", err)
	}
	for _, part := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if part == "" {
			continue
		}
		sticky, checkErr := releaseverify.CheckDirectoryAncestor(fd)
		if checkErr != nil {
			_ = unix.Close(fd)
			return nil, fmt.Errorf("unsafe law input ancestor: %w", checkErr)
		}
		next, openErr := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		_ = unix.Close(fd)
		if openErr != nil {
			return nil, fmt.Errorf("open law input directory: %w", openErr)
		}
		if sticky {
			var st unix.Stat_t
			if statErr := unix.Fstat(next, &st); statErr != nil || st.Uid != uint32(os.Getuid()) {
				_ = unix.Close(next)
				return nil, errors.New("unsafe sticky directory child in law input path")
			}
		}
		fd = next
	}
	if _, checkErr := releaseverify.CheckDirectoryAncestor(fd); checkErr != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("unsafe law input directory: %w", checkErr)
	}
	return os.NewFile(uintptr(fd), "law input directory"), nil
}

func checkInputEntries(dirFD int) error {
	copyFD, err := unix.Openat(dirFD, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("inspect law input directory: %w", err)
	}
	dir := os.NewFile(uintptr(copyFD), "law input entries")
	names, readErr := dir.Readdirnames(-1)
	closeErr := dir.Close()
	if readErr != nil || closeErr != nil {
		return errors.New("cannot read law input directory entries")
	}
	expected := map[string]bool{
		"manifest.json":          true,
		"manifest.sigstore.json": true,
		"corpus.dump":            true,
	}
	if len(names) != len(expected) {
		return errors.New("law input directory must contain exactly manifest.json, manifest.sigstore.json and corpus.dump")
	}
	seen := make(map[string]bool, len(expected))
	for _, name := range names {
		if !expected[name] || seen[name] {
			return errors.New("unexpected entry in law input directory")
		}
		seen[name] = true
	}
	return nil
}

func openRegularAt(dirFD int, name string) (*os.File, error) {
	fd, err := unix.Openat(dirFD, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", name, err)
	}
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err != nil || uint32(st.Mode)&unix.S_IFMT != unix.S_IFREG {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("%s must be a regular file", name)
	}
	if err = unix.SetNonblock(fd, false); err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("configure %s: %w", name, err)
	}
	return os.NewFile(uintptr(fd), name), nil
}

func readRegularAt(dirFD int, name string, limit int64) ([]byte, error) {
	f, err := openRegularAt(dirFD, name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	if len(data) == 0 || int64(len(data)) > limit {
		return nil, fmt.Errorf("invalid %s size", name)
	}
	return data, nil
}

func verifyOpenDump(f *os.File, digest string, size int64) error {
	if size <= 0 || size > MaxDumpBytes || !hexSHA256Pattern.MatchString(digest) {
		return errors.New("invalid verified dump identity")
	}
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil || uint32(st.Mode)&unix.S_IFMT != unix.S_IFREG || st.Size != size {
		return errors.New("law dump size or type mismatch")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("seek law dump: %w", err)
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, size+1))
	if err != nil {
		return fmt.Errorf("hash law dump: %w", err)
	}
	if n != size || hex.EncodeToString(h.Sum(nil)) != digest {
		return errors.New("law dump size or hash mismatch")
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("rewind law dump: %w", err)
	}
	return nil
}

func extractVerifiedMetadata(sel Selection, result *releaseverify.Result) (*Verified, error) {
	m := result.Manifest
	if m == nil {
		return nil, errors.New("missing verified manifest")
	}
	country, ok := m["country"].(string)
	if !ok || country != sel.Country {
		return nil, errors.New("verified manifest country mismatch")
	}
	rel, ok := m["rel"].(string)
	if !ok || rel != sel.Rel {
		return nil, errors.New("verified manifest release mismatch")
	}
	seq, ok := positiveInt64(m["sequence"])
	if !ok {
		return nil, errors.New("invalid verified manifest sequence")
	}
	schema64, ok := positiveInt64(m["schema_version"])
	if !ok || schema64 < 4 || schema64 > 9 {
		return nil, errors.New("invalid verified manifest schema version")
	}
	dumpObj, ok := m["dump"].(map[string]any)
	if !ok {
		return nil, errors.New("invalid verified manifest dump metadata")
	}
	object, ok := dumpObj["object"].(string)
	if !ok || object != sel.Country+"/"+sel.Rel+"/corpus.dump" {
		return nil, errors.New("verified manifest dump object mismatch")
	}
	dumpSHA, ok := dumpObj["sha256"].(string)
	if !ok || !hexSHA256Pattern.MatchString(dumpSHA) {
		return nil, errors.New("invalid verified manifest dump sha256")
	}
	dumpSize, ok := positiveInt64(dumpObj["size"])
	if !ok || dumpSize > MaxDumpBytes {
		return nil, errors.New("invalid verified manifest dump size")
	}
	extRaw, ok := m["extensions"].(map[string]any)
	if !ok || len(extRaw) != 2 {
		return nil, errors.New("invalid verified manifest extensions")
	}
	extensions := make(map[string]string, 2)
	for _, key := range []string{"vector", "ltree"} {
		val, vOK := extRaw[key].(string)
		if !vOK || val == "" {
			return nil, errors.New("invalid verified manifest extension version")
		}
		extensions[key] = val
	}
	recipesRaw, ok := m["recipes"].(map[string]any)
	if !ok || len(recipesRaw) != 4 {
		return nil, errors.New("invalid verified manifest recipes")
	}
	dense, err := marshalRecipe(recipesRaw["dense"])
	if err != nil {
		return nil, err
	}
	chunk, err := marshalRecipe(recipesRaw["chunk"])
	if err != nil {
		return nil, err
	}
	lexical, err := marshalRecipe(recipesRaw["lexical"])
	if err != nil {
		return nil, err
	}
	retrieval, err := marshalRecipe(recipesRaw["retrieval"])
	if err != nil {
		return nil, err
	}
	return &Verified{
		Release: ReleaseEntry{
			Country:        country,
			Rel:            rel,
			Sequence:       seq,
			ManifestSHA256: result.SHA256,
			DumpSHA256:     dumpSHA,
			DumpSize:       dumpSize,
			SchemaVersion:  int(schema64),
		},
		ManifestBytes: bytes.Clone(result.ManifestBytes),
		BundleBytes:   bytes.Clone(result.BundleBytes),
		DumpObject:    object,
		Extensions:    extensions,
		Recipes: lawreview.Recipes{
			Dense:     dense,
			Chunk:     chunk,
			Lexical:   lexical,
			Retrieval: retrieval,
		},
	}, nil
}

func positiveInt64(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	if err != nil || i <= 0 {
		return 0, false
	}
	return i, true
}

func marshalRecipe(v any) (json.RawMessage, error) {
	obj, ok := v.(map[string]any)
	if !ok || len(obj) == 0 {
		return nil, errors.New("invalid verified manifest recipe")
	}
	raw, err := json.Marshal(obj)
	if err != nil {
		return nil, fmt.Errorf("encode verified manifest recipe: %w", err)
	}
	return raw, nil
}
