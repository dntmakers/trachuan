package evidence

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"

	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/internal/releasechanges"
)

func schema3SidecarArtifact(t *testing.T, f *fixture, authorities schema3Authorities, previous *releasechange.VerifiedPredecessor, name string, suffix []byte) artifact.Result {
	t.Helper()
	dir := realTempDir(t)
	if err := writeSchema3Sidecars(context.Background(), f.env, f.run, dir, authorities, previous, f.members, f.summary); err != nil {
		t.Fatal(err)
	}
	identity, err := os.ReadFile(filepath.Join(dir, identityFile))
	if err != nil {
		t.Fatal(err)
	}
	changes, err := os.ReadFile(filepath.Join(dir, changesFile))
	if err != nil {
		t.Fatal(err)
	}
	if name == identityFile {
		identity = append(identity, suffix...)
	}
	if name == changesFile {
		changes = append(changes, suffix...)
	}
	return f.publish("evidence", strings.Repeat("7", 64), map[string]string{"findings.json": "{}", identityFile: string(identity), changesFile: string(changes)})
}

func TestSchema3SidecarStreamsVerifyFullContents(t *testing.T) {
	for _, tc := range []struct {
		name, suffix string
		good         bool
	}{
		{"valid", "", true},
		{identityFile, `{"type":"unknown"}` + "\n", false},
		{changesFile, `{"type":"unknown"}` + "\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, _ := schema3AuthorityFixture(t)
			previous, _ := installSyntheticSignedCapsule(t, f, true)
			authorities, err := f.stage.prepareSchema3Authorities(context.Background(), f.env, f.run)
			if err != nil {
				t.Fatal(err)
			}
			art := schema3SidecarArtifact(t, f, authorities, &previous, tc.name, []byte(tc.suffix))
			proof, err := verifySchema3SidecarStreams(context.Background(), f.env, f.run, f.env.Artifacts.Abs(art.Path), art.SHA256, authorities, &previous)
			if (err == nil) != tc.good {
				t.Fatalf("verification: %v", err)
			}
			if !tc.good && proof != (schema3SidecarProof{}) {
				t.Fatalf("failed verification returned provisional proof: %+v", proof)
			}
		})
	}
}

func TestSchema3SidecarStreamDiscardsProvisionalDigest(t *testing.T) {
	f, _ := schema3AuthorityFixture(t)
	previous, _ := installSyntheticSignedCapsule(t, f, true)
	authorities, err := f.stage.prepareSchema3Authorities(context.Background(), f.env, f.run)
	if err != nil {
		t.Fatal(err)
	}
	art := schema3SidecarArtifact(t, f, authorities, &previous, "", nil)
	path := filepath.Join(f.env.Artifacts.Abs(art.Path), identityFile)
	identity, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := bytes.Replace(identity, []byte("1/2099/TT-NHNN"), []byte("2/2099/TT-NHNN"), 1)
	if bytes.Equal(changed, identity) {
		t.Fatal("synthetic identity mutation missing")
	}
	if err = os.WriteFile(path, changed, 0600); err != nil {
		t.Fatal(err)
	}
	proof, err := verifySchema3SidecarStreams(context.Background(), f.env, f.run, f.env.Artifacts.Abs(art.Path), art.SHA256, authorities, &previous)
	if err == nil || proof != (schema3SidecarProof{}) {
		t.Fatalf("invalid digest accepted or provisional proof returned: %+v %v", proof, err)
	}
}

func TestSchema3SidecarStreamDiscardsProvisionalChanges(t *testing.T) {
	f, _ := schema3AuthorityFixture(t)
	previous, _ := installSyntheticSignedCapsule(t, f, true)
	authorities, err := f.stage.prepareSchema3Authorities(context.Background(), f.env, f.run)
	if err != nil {
		t.Fatal(err)
	}
	art := schema3SidecarArtifact(t, f, authorities, &previous, "", nil)
	path := filepath.Join(f.env.Artifacts.Abs(art.Path), changesFile)
	changes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := bytes.Replace(changes, []byte("\n"), []byte(" \n"), 1)
	if bytes.Equal(changed, changes) {
		t.Fatal("synthetic mutation missing")
	}
	if err = os.WriteFile(path, changed, 0600); err != nil {
		t.Fatal(err)
	}
	proof, err := verifySchema3SidecarStreams(context.Background(), f.env, f.run, f.env.Artifacts.Abs(art.Path), art.SHA256, authorities, &previous)
	if err == nil || proof != (schema3SidecarProof{}) {
		t.Fatalf("invalid changes digest returned provisional proof: %+v %v", proof, err)
	}
}

func TestSchema3SidecarsUseVerifiedDescriptors(t *testing.T) {
	f, _ := schema3AuthorityFixture(t)
	previous, _ := installSyntheticSignedCapsule(t, f, true)
	authorities, err := f.stage.prepareSchema3Authorities(context.Background(), f.env, f.run)
	if err != nil {
		t.Fatal(err)
	}
	dir := realTempDir(t)
	if err = writeSchema3Sidecars(context.Background(), f.env, f.run, dir, authorities, &previous, f.members, f.summary); err != nil {
		t.Fatal(err)
	}
	identity, err := os.ReadFile(filepath.Join(dir, identityFile))
	if err != nil {
		t.Fatal(err)
	}
	checked, err := releasechange.ValidateIdentityStream(bytes.NewReader(identity))
	if err != nil {
		t.Fatal(err)
	}
	if checked.Header().Bindings != (identityBindings{Rel: testRel, DumpSHA256: authorities.Bindings.DumpSHA256, BuildArtifactSHA256: authorities.Bindings.BuildArtifactSHA256, ReportSHA256: authorities.Bindings.ReportSHA256}) {
		t.Fatalf("identity binding differs: %+v", checked.Header())
	}
	changes, err := os.ReadFile(filepath.Join(dir, changesFile))
	if err != nil {
		t.Fatal(err)
	}
	var header changesHeader
	firstLine(t, changes, &header)
	if header.Baseline || header.Bindings.PredecessorRel != previous.Rel || header.Bindings.PredecessorIdentitySHA256 != hashPrefix+previous.IdentitySHA256 {
		t.Fatalf("changes header differs: %+v", header)
	}
	if err = releasechange.ProjectStream(bytes.NewReader(changes), func(_ releasechanges.Row) error { return nil }); err != nil {
		t.Fatal(err)
	}
}

func TestSchema3SidecarsSignedAbsenceProducesBaseline(t *testing.T) {
	f, _ := schema3AuthorityFixture(t)
	previous, _ := installSyntheticSignedCapsule(t, f, false)
	authorities, err := f.stage.prepareSchema3Authorities(context.Background(), f.env, f.run)
	if err != nil {
		t.Fatal(err)
	}
	dir := realTempDir(t)
	if err = writeSchema3Sidecars(context.Background(), f.env, f.run, dir, authorities, &previous, f.members, f.summary); err != nil {
		t.Fatal(err)
	}
	changes, err := os.ReadFile(filepath.Join(dir, changesFile))
	if err != nil {
		t.Fatal(err)
	}
	var header changesHeader
	firstLine(t, changes, &header)
	if !header.Baseline || header.Bindings.PredecessorRel != previous.Rel || header.Bindings.PredecessorIdentitySHA256 != "none" {
		t.Fatalf("signed absence baseline differs: %+v", header)
	}
}

func TestSchema3SidecarsRejectUnverifiedPredecessor(t *testing.T) {
	f, _ := schema3AuthorityFixture(t)
	authorities, err := f.stage.prepareSchema3Authorities(context.Background(), f.env, f.run)
	if err != nil {
		t.Fatal(err)
	}
	dir := realTempDir(t)
	if err = writeSchema3Sidecars(context.Background(), f.env, f.run, dir, authorities, nil, f.members, f.summary); err == nil {
		t.Fatal("unverified predecessor accepted")
	}
	if _, err = os.Stat(filepath.Join(dir, identityFile)); !os.IsNotExist(err) {
		t.Fatalf("unverified output written: %v", err)
	}
}
