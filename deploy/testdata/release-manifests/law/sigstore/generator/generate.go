package main

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/testing/ca"
)

type claims struct{ issuer, identity, repository, ref, sha string }
type generator struct {
	virtual          *ca.VirtualSigstore
	issuer, caRoot   *x509.Certificate
	issuerKey, ctKey *ecdsa.PrivateKey
	now              time.Time
}

func mainWorkflow(name string) string {
	return "https://github.com/dntmakers/trachuan/.github/workflows/" + name + "@refs/heads/main"
}

func generate(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: generator <manifest> <output-directory> | generator image <output-directory>")
	}
	data, err := os.ReadFile(args[0])
	if err != nil {
		return err
	}
	if err = os.MkdirAll(args[1], 0700); err != nil {
		return err
	}
	g, err := newGenerator(args[1])
	if err != nil {
		return err
	}
	normal := claims{issuer: "https://token.actions.githubusercontent.com", identity: mainWorkflow("corpus-release.yml"), repository: "dntmakers/trachuan", ref: "refs/heads/main", sha: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}
	cases := map[string]claims{"valid": normal}
	c := normal
	c.issuer = "https://issuer.invalid"
	cases["wrong-issuer"] = c
	c = normal
	c.identity = mainWorkflow("wrong.yml")
	cases["wrong-workflow"] = c
	c = normal
	c.repository = "unknown/repo"
	cases["wrong-repository"] = c
	c = normal
	c.ref = "refs/heads/other"
	cases["wrong-ref"] = c
	c = normal
	c.sha = "cccccccccccccccccccccccccccccccccccccccc"
	cases["wrong-sha"] = c
	c = normal
	c.identity = mainWorkflow("frameworks-release.yml")
	cases["frameworks"] = c
	var valid []byte
	for name, claims := range cases {
		bundle, err := g.sign(data, claims)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if name == "valid" {
			valid = bundle
		}
		if err = os.WriteFile(filepath.Join(args[1], name+".json"), bundle, 0644); err != nil {
			return err
		}
	}
	return writeMutations(args[1], data, valid, g.issuer, g.caRoot)
}

func newGenerator(out string) (generator, error) {
	now := time.Now().UTC()
	virtual, err := ca.NewVirtualSigstore()
	if err != nil {
		return generator{}, err
	}
	caRoot, rootKey, err := ca.GenerateRootCa()
	if err != nil {
		return generator{}, err
	}
	issuer, issuerKey, err := ca.GenerateFulcioIntermediate(caRoot, rootKey)
	if err != nil {
		return generator{}, err
	}
	ctKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return generator{}, err
	}
	ctPub, err := x509.MarshalPKIXPublicKey(&ctKey.PublicKey)
	if err != nil {
		return generator{}, err
	}
	ctID := sha256.Sum256(ctPub)
	logs := virtual.RekorLogs()
	for id, log := range logs {
		log.ID, err = hex.DecodeString(id)
		if err != nil {
			return generator{}, err
		}
	}
	ctlogs := map[string]*root.TransparencyLog{hex.EncodeToString(ctID[:]): {BaseURL: "https://ct.invalid", ID: ctID[:], ValidityPeriodStart: now.Add(-time.Hour), ValidityPeriodEnd: now.Add(time.Hour), HashFunc: crypto.SHA256, PublicKey: &ctKey.PublicKey, SignatureHashFunc: crypto.SHA256}}
	authority := &root.FulcioCertificateAuthority{Root: caRoot, Intermediates: []*x509.Certificate{issuer}, ValidityPeriodStart: now.Add(-time.Hour), ValidityPeriodEnd: now.Add(time.Hour), URI: "https://fulcio.invalid"}
	trusted, err := root.NewTrustedRoot(root.TrustedRootMediaType01, []root.CertificateAuthority{authority}, ctlogs, virtual.TimestampingAuthorities(), logs)
	if err != nil {
		return generator{}, err
	}
	dataRoot, err := json.Marshal(trusted)
	if err != nil {
		return generator{}, err
	}
	if err = os.WriteFile(filepath.Join(out, "trusted_root.json"), dataRoot, 0644); err != nil {
		return generator{}, err
	}
	return generator{virtual: virtual, issuer: issuer, caRoot: caRoot, issuerKey: issuerKey, ctKey: ctKey, now: now}, nil
}
