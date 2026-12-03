package export

import (
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/downstream"
	"github.com/stretchr/testify/require"
)

func TestManifest_GoldenByteStable(t *testing.T) {
	idHash := strings.Repeat("a", 64)
	chHash := strings.Repeat("b", 64)
	prevHash := strings.Repeat("c", 64)

	baseline := ExportManifest{
		Kind:       ManifestKind,
		Version:    ManifestVersion,
		CorpusKind: CorpusKind,
		Rel:        "20990101",
		Previous:   nil,
		Files: map[string]FileDigest{
			IdentityFilename: {SHA256: idHash, Size: 128},
			ChangesFilename:  {SHA256: chHash, Size: 64},
		},
	}
	wantBaseline := `{"corpus_kind":"frameworks","files":{"changes.jsonl":{"sha256":"` + chHash + `","size":64},"identity.jsonl":{"sha256":"` + idHash + `","size":128}},"kind":"trachuan.frameworks-export","previous":null,"rel":"20990101","version":1}`

	gotBaseline, err := MarshalManifest(baseline)
	require.NoError(t, err)
	require.Equal(t, wantBaseline, string(gotBaseline))

	followup := ExportManifest{
		Kind:       ManifestKind,
		Version:    ManifestVersion,
		CorpusKind: CorpusKind,
		Rel:        "20990102",
		Previous: &downstream.PreviousRelease{
			Rel:            "20990101",
			IdentitySHA256: prevHash,
		},
		Files: map[string]FileDigest{
			IdentityFilename: {SHA256: idHash, Size: 256},
			ChangesFilename:  {SHA256: chHash, Size: 96},
		},
	}
	wantFollowup := `{"corpus_kind":"frameworks","files":{"changes.jsonl":{"sha256":"` + chHash + `","size":96},"identity.jsonl":{"sha256":"` + idHash + `","size":256}},"kind":"trachuan.frameworks-export","previous":{"identity_sha256":"` + prevHash + `","rel":"20990101"},"rel":"20990102","version":1}`

	gotFollowup, err := MarshalManifest(followup)
	require.NoError(t, err)
	require.Equal(t, wantFollowup, string(gotFollowup))
}

func TestValidateManifest_Refusals(t *testing.T) {
	idHash := strings.Repeat("a", 64)
	chHash := strings.Repeat("b", 64)
	prevHash := strings.Repeat("c", 64)

	valid := func() ExportManifest {
		return ExportManifest{
			Kind:       ManifestKind,
			Version:    ManifestVersion,
			CorpusKind: CorpusKind,
			Rel:        "20990102",
			Previous: &downstream.PreviousRelease{
				Rel:            "20990101",
				IdentitySHA256: prevHash,
			},
			Files: map[string]FileDigest{
				IdentityFilename: {SHA256: idHash, Size: 128},
				ChangesFilename:  {SHA256: chHash, Size: 64},
			},
		}
	}

	tests := []struct {
		name    string
		mutate  func(*ExportManifest)
		wantErr string
	}{
		{
			name:    "wrong kind",
			mutate:  func(m *ExportManifest) { m.Kind = "trachuan.other" },
			wantErr: "invalid export manifest kind",
		},
		{
			name:    "unsupported version",
			mutate:  func(m *ExportManifest) { m.Version = 2 },
			wantErr: "unsupported export manifest version",
		},
		{
			name:    "wrong corpus_kind",
			mutate:  func(m *ExportManifest) { m.CorpusKind = "law" },
			wantErr: "invalid export manifest corpus_kind",
		},
		{
			name:    "invalid rel date",
			mutate:  func(m *ExportManifest) { m.Rel = "20990230" },
			wantErr: "invalid export manifest release",
		},
		{
			name:    "invalid previous rel date",
			mutate:  func(m *ExportManifest) { m.Previous.Rel = "20990230" },
			wantErr: "invalid export manifest previous release",
		},
		{
			name:    "previous rel equals current rel",
			mutate:  func(m *ExportManifest) { m.Previous.Rel = m.Rel },
			wantErr: "invalid export manifest previous release",
		},
		{
			name:    "invalid previous identity_sha256 short",
			mutate:  func(m *ExportManifest) { m.Previous.IdentitySHA256 = "abcd" },
			wantErr: "invalid export manifest previous digest",
		},
		{
			name:    "invalid previous identity_sha256 uppercase",
			mutate:  func(m *ExportManifest) { m.Previous.IdentitySHA256 = strings.Repeat("C", 64) },
			wantErr: "invalid export manifest previous digest",
		},
		{
			name:    "missing identity file entry",
			mutate:  func(m *ExportManifest) { delete(m.Files, IdentityFilename) },
			wantErr: "invalid export manifest files",
		},
		{
			name: "extra file entry",
			mutate: func(m *ExportManifest) {
				m.Files["extra.json"] = FileDigest{SHA256: idHash, Size: 1}
			},
			wantErr: "invalid export manifest files",
		},
		{
			name: "wrong file name with count two",
			mutate: func(m *ExportManifest) {
				delete(m.Files, ChangesFilename)
				m.Files["other.jsonl"] = FileDigest{SHA256: chHash, Size: 64}
			},
			wantErr: "invalid export manifest files",
		},
		{
			name: "uppercase file sha256",
			mutate: func(m *ExportManifest) {
				m.Files[IdentityFilename] = FileDigest{SHA256: strings.Repeat("A", 64), Size: 128}
			},
			wantErr: "invalid export manifest file digest",
		},
		{
			name: "non-hex file sha256",
			mutate: func(m *ExportManifest) {
				m.Files[ChangesFilename] = FileDigest{SHA256: strings.Repeat("g", 64), Size: 64}
			},
			wantErr: "invalid export manifest file digest",
		},
		{
			name: "zero file size",
			mutate: func(m *ExportManifest) {
				m.Files[ChangesFilename] = FileDigest{SHA256: chHash, Size: 0}
			},
			wantErr: "invalid export manifest file size",
		},
		{
			name: "negative file size",
			mutate: func(m *ExportManifest) {
				m.Files[IdentityFilename] = FileDigest{SHA256: idHash, Size: -1}
			},
			wantErr: "invalid export manifest file size",
		},
		{
			name: "oversized file size",
			mutate: func(m *ExportManifest) {
				m.Files[ChangesFilename] = FileDigest{SHA256: chHash, Size: downstream.MaxFileBytes + 1}
			},
			wantErr: "invalid export manifest file size",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := valid()
			tc.mutate(&m)
			_, err := MarshalManifest(m)
			require.EqualError(t, err, tc.wantErr)
		})
	}
}
