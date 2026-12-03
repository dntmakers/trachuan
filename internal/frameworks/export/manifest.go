package export

import (
	"encoding/json"
	"errors"
	"regexp"

	"danny.vn/trachuan/internal/frameworks/downstream"
	"danny.vn/trachuan/internal/releasechanges"
	"danny.vn/trachuan/internal/releaseverify"
)

const (
	ManifestKind            = "trachuan.frameworks-export"
	ManifestVersion         = 1
	CorpusKind              = "frameworks"
	IdentityFilename        = "identity.jsonl"
	ChangesFilename         = "changes.jsonl"
	ExportManifestFilename  = "manifest.json"
	ReleaseManifestFilename = "release-manifest.json"
	ReleaseSigstoreFilename = "release-manifest.sigstore.json"

	MaxManifestBytes       int64 = 1 << 20
	MaxBundleBytes         int64 = 2 << 20
	MaxExportManifestBytes int64 = 1 << 20
)

var lowerHex64Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

type FileDigest struct {
	SHA256 string
	Size   int64
}

type ExportManifest struct {
	Kind       string
	Version    int
	CorpusKind string
	Rel        string
	Previous   *downstream.PreviousRelease
	Files      map[string]FileDigest
}

type wireFileDigest struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type wirePrevious struct {
	Rel            string `json:"rel"`
	IdentitySHA256 string `json:"identity_sha256"`
}

type wireExportManifest struct {
	Kind       string                    `json:"kind"`
	Version    int                       `json:"version"`
	CorpusKind string                    `json:"corpus_kind"`
	Rel        string                    `json:"rel"`
	Previous   *wirePrevious             `json:"previous"`
	Files      map[string]wireFileDigest `json:"files"`
}

func ValidateManifest(m ExportManifest) error {
	if m.Kind != ManifestKind {
		return errors.New("invalid export manifest kind")
	}
	if m.Version != ManifestVersion {
		return errors.New("unsupported export manifest version")
	}
	if m.CorpusKind != CorpusKind {
		return errors.New("invalid export manifest corpus_kind")
	}
	if !releaseverify.ValidFrameworksRelease(m.Rel) {
		return errors.New("invalid export manifest release")
	}
	if m.Previous != nil {
		if !releaseverify.ValidFrameworksRelease(m.Previous.Rel) || m.Previous.Rel == m.Rel {
			return errors.New("invalid export manifest previous release")
		}
		if !lowerHex64Pattern.MatchString(m.Previous.IdentitySHA256) {
			return errors.New("invalid export manifest previous digest")
		}
	}
	if len(m.Files) != 2 {
		return errors.New("invalid export manifest files")
	}
	for _, name := range []string{IdentityFilename, ChangesFilename} {
		entry, ok := m.Files[name]
		if !ok {
			return errors.New("invalid export manifest files")
		}
		if !lowerHex64Pattern.MatchString(entry.SHA256) {
			return errors.New("invalid export manifest file digest")
		}
		if entry.Size <= 0 || entry.Size > downstream.MaxFileBytes {
			return errors.New("invalid export manifest file size")
		}
	}
	return nil
}

func MarshalManifest(m ExportManifest) ([]byte, error) {
	if err := ValidateManifest(m); err != nil {
		return nil, err
	}
	var prev *wirePrevious
	if m.Previous != nil {
		prev = &wirePrevious{
			Rel:            m.Previous.Rel,
			IdentitySHA256: m.Previous.IdentitySHA256,
		}
	}
	wire := wireExportManifest{
		Kind:       m.Kind,
		Version:    m.Version,
		CorpusKind: m.CorpusKind,
		Rel:        m.Rel,
		Previous:   prev,
		Files: map[string]wireFileDigest{
			IdentityFilename: {SHA256: m.Files[IdentityFilename].SHA256, Size: m.Files[IdentityFilename].Size},
			ChangesFilename:  {SHA256: m.Files[ChangesFilename].SHA256, Size: m.Files[ChangesFilename].Size},
		},
	}
	raw, err := json.Marshal(wire)
	if err != nil {
		return nil, errors.New("encode export manifest failed")
	}
	canonical, err := releasechanges.CanonicalPayload(raw)
	if err != nil {
		return nil, errors.New("canonicalize export manifest failed")
	}
	if len(canonical) == 0 || int64(len(canonical)) > MaxExportManifestBytes {
		return nil, errors.New("export manifest exceeds size limit")
	}
	return []byte(canonical), nil
}
