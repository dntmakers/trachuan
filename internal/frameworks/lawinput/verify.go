package lawinput

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"

	"danny.vn/trachuan/internal/lawreview"
	"danny.vn/trachuan/internal/releaseverify"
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
	verified      bool
	release       ReleaseEntry
	manifestBytes []byte
	bundleBytes   []byte
	dumpObject    string
	extensions    map[string]string
	recipes       lawreview.Recipes
	dumpFile      *os.File
}

func (v *Verified) Release() ReleaseEntry {
	if v == nil {
		return ReleaseEntry{}
	}
	return v.release
}

func (v *Verified) ManifestBytes() []byte {
	if v == nil {
		return nil
	}
	return bytes.Clone(v.manifestBytes)
}

func (v *Verified) BundleBytes() []byte {
	if v == nil {
		return nil
	}
	return bytes.Clone(v.bundleBytes)
}

func (v *Verified) Close() error {
	if v == nil {
		return nil
	}
	v.verified = false
	if v.dumpFile == nil {
		return nil
	}
	f := v.dumpFile
	v.dumpFile = nil
	return f.Close()
}

type verifierFunc func(ctx context.Context, kind releaseverify.Kind, country, rel string, manifest, bundle []byte) (*releaseverify.Result, error)

func Verify(ctx context.Context, sel Selection) (*Verified, error) {
	return verifyWith(ctx, sel, releaseverify.Verify)
}

func verifyWith(ctx context.Context, sel Selection, verify verifierFunc) (*Verified, error) {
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
	dumpFile, _, err := openRegularAt(int(dir.Fd()), "corpus.dump")
	if err != nil {
		return nil, fmt.Errorf("open law dump: %w", err)
	}
	verified, err := verifyOpened(ctx, sel.Country, sel.Rel, manifestBytes, bundleBytes, dumpFile, verify)
	if err != nil {
		_ = dumpFile.Close()
		return nil, err
	}
	return verified, nil
}

func verifyOpened(ctx context.Context, country, rel string, manifestBytes, bundleBytes []byte, dumpFile *os.File, verify verifierFunc) (*Verified, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("verify law input: %w", err)
	}
	if verify == nil {
		return nil, errors.New("verify law input: verifier unavailable")
	}
	if !validCountry(country) || !validRelease(rel) || dumpFile == nil {
		return nil, errors.New("verify law input: invalid verified input")
	}
	result, err := verify(ctx, releaseverify.Law, country, rel, manifestBytes, bundleBytes)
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
	verified, err := extractVerifiedMetadata(Selection{Country: country, Rel: rel}, result)
	if err != nil {
		return nil, err
	}
	if verified.release.SchemaVersion != 9 {
		return nil, fmt.Errorf("unsupported law schema version %d", verified.release.SchemaVersion)
	}
	if err = verifyOpenDump(dumpFile, verified.release.DumpSHA256, verified.release.DumpSize); err != nil {
		return nil, err
	}
	verified.dumpFile = dumpFile
	verified.verified = true
	return verified, nil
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
		release: ReleaseEntry{
			Country:        country,
			Rel:            rel,
			Sequence:       seq,
			ManifestSHA256: result.SHA256,
			DumpSHA256:     dumpSHA,
			DumpSize:       dumpSize,
			SchemaVersion:  int(schema64),
		},
		manifestBytes: bytes.Clone(result.ManifestBytes),
		bundleBytes:   bytes.Clone(result.BundleBytes),
		dumpObject:    object,
		extensions:    extensions,
		recipes: lawreview.Recipes{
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
