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
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"danny.vn/trachuan/internal/knowledge"
	"danny.vn/trachuan/internal/lawkey"
	"danny.vn/trachuan/internal/lawreview"
	"danny.vn/trachuan/internal/retrieval"
	"golang.org/x/sys/unix"
)

type RestoreConfig struct {
	BuilderURL  string
	BuilderRole string
	Template    string
	PgRestore   string
}

func NewRestoreConfig(builderURL, template, pgRestore string) RestoreConfig {
	if template == "" {
		template = "corpus_template"
	}
	if pgRestore == "" {
		pgRestore = "pg_restore"
	}
	return RestoreConfig{
		BuilderURL:  builderURL,
		BuilderRole: "corpus_builder",
		Template:    template,
		PgRestore:   pgRestore,
	}
}

type Result struct {
	Release       ReleaseEntry
	ManifestBytes []byte
	BundleBytes   []byte
	Projection    Projection
}

func Restore(ctx context.Context, verified *Verified, targets []Target, cfg RestoreConfig) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, fmt.Errorf("restore law input: %w", err)
	}
	if err := validateVerifiedForRestore(verified); err != nil {
		return Result{}, err
	}
	ordered, err := normalizeTargets(verified.Release.Country, targets)
	if err != nil {
		return Result{}, err
	}
	out := Result{
		Release:       verified.Release,
		ManifestBytes: bytes.Clone(verified.ManifestBytes),
		BundleBytes:   bytes.Clone(verified.BundleBytes),
		Projection:    Projection{Version: ProjectionVersion, Targets: []ProjectedTarget{}},
	}
	if len(ordered) == 0 {
		return out, nil
	}

	dumpPath, cleanup, err := prepareVerifiedDump(verified)
	if err != nil {
		return Result{}, err
	}
	defer cleanup()

	lrCfg := lawreview.Config{
		BuilderURL:  cfg.BuilderURL,
		BuilderRole: cfg.BuilderRole,
		Template:    cfg.Template,
		PgRestore:   cfg.PgRestore,
	}
	if lrCfg.BuilderRole == "" {
		lrCfg.BuilderRole = "corpus_builder"
	}
	if lrCfg.Template == "" {
		lrCfg.Template = "corpus_template"
	}
	if lrCfg.PgRestore == "" {
		lrCfg.PgRestore = "pg_restore"
	}

	release := lawreview.Release{
		Country:        verified.Release.Country,
		Rel:            verified.Release.Rel,
		ManifestSHA256: verified.Release.ManifestSHA256,
		DumpObject:     verified.DumpObject,
		DumpPath:       dumpPath,
		DumpSHA256:     verified.Release.DumpSHA256,
		DumpSize:       verified.Release.DumpSize,
		SchemaVersion:  verified.Release.SchemaVersion,
		Extensions:     verified.Extensions,
		Recipes:        verified.Recipes,
	}
	links := make([]knowledge.ControlLawLink, len(ordered))
	for i, t := range ordered {
		links[i] = knowledge.ControlLawLink{TargetKey: t.DocumentKey, TargetAnchor: t.Anchor}
	}
	docs, err := lawreview.Freeze(ctx, release, links, lrCfg)
	if err != nil {
		return Result{}, fmt.Errorf("restore law release: %w", err)
	}
	projection, err := buildProjection(ordered, docs)
	if err != nil {
		return Result{}, err
	}
	out.Projection = projection
	return out, nil
}

func validateVerifiedForRestore(v *Verified) error {
	if v == nil {
		return errors.New("missing verified law release")
	}
	if v.Release.SchemaVersion != 9 {
		return fmt.Errorf("unsupported law schema version %d", v.Release.SchemaVersion)
	}
	if !validCountry(v.Release.Country) || !validRelease(v.Release.Rel) || v.Release.Sequence <= 0 {
		return errors.New("invalid verified law release identity")
	}
	if !hexSHA256Pattern.MatchString(v.Release.ManifestSHA256) || !hexSHA256Pattern.MatchString(v.Release.DumpSHA256) || v.Release.DumpSize <= 0 || v.Release.DumpSize > MaxDumpBytes {
		return errors.New("invalid verified law release digests")
	}
	if len(v.ManifestBytes) == 0 || len(v.BundleBytes) == 0 {
		return errors.New("missing verified manifest or bundle bytes")
	}
	if v.DumpObject != v.Release.Country+"/"+v.Release.Rel+"/corpus.dump" {
		return errors.New("invalid verified dump object")
	}
	if len(v.Extensions) != 2 || v.Extensions["vector"] == "" || v.Extensions["ltree"] == "" {
		return errors.New("invalid verified extension versions")
	}
	for _, raw := range []json.RawMessage{v.Recipes.Dense, v.Recipes.Chunk, v.Recipes.Lexical, v.Recipes.Retrieval} {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err != nil || len(obj) == 0 {
			return errors.New("invalid verified release recipes")
		}
	}
	return nil
}

func normalizeTargets(country string, targets []Target) ([]Target, error) {
	if len(targets) == 0 {
		return nil, nil
	}
	out := make([]Target, len(targets))
	prefix := country + ":"
	for i, t := range targets {
		if !lawkey.DocumentKey(t.DocumentKey) || !strings.HasPrefix(t.DocumentKey, prefix) {
			return nil, errors.New("invalid law target document key")
		}
		if t.Anchor == "" || !utf8.ValidString(t.Anchor) || strings.ContainsRune(t.Anchor, 0) {
			return nil, errors.New("invalid law target anchor")
		}
		out[i] = t
	}
	slices.SortFunc(out, func(a, b Target) int {
		if cmp := strings.Compare(a.DocumentKey, b.DocumentKey); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.Anchor, b.Anchor)
	})
	return slices.Compact(out), nil
}

func prepareVerifiedDump(v *Verified) (string, func(), error) {
	if v.dumpFile == nil {
		if v.DumpPath == "" {
			return "", nil, errors.New("missing verified dump path")
		}
		return v.DumpPath, func() {}, nil
	}
	var st unix.Stat_t
	if err := unix.Fstat(int(v.dumpFile.Fd()), &st); err != nil || uint32(st.Mode)&unix.S_IFMT != unix.S_IFREG || st.Size != v.Release.DumpSize {
		return "", nil, errors.New("verified law dump changed before restore")
	}
	if _, err := v.dumpFile.Seek(0, io.SeekStart); err != nil {
		return "", nil, fmt.Errorf("seek verified law dump: %w", err)
	}
	dir, err := os.MkdirTemp("", "lawinput-dump-")
	if err != nil {
		return "", nil, fmt.Errorf("create staged dump directory: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	staged := filepath.Join(dir, "corpus.dump")
	out, err := os.OpenFile(staged, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		cleanup()
		return "", nil, fmt.Errorf("create staged law dump: %w", err)
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(out, h), io.LimitReader(v.dumpFile, v.Release.DumpSize+1))
	syncErr := out.Sync()
	closeErr := out.Close()
	if copyErr != nil || syncErr != nil || closeErr != nil || n != v.Release.DumpSize || hex.EncodeToString(h.Sum(nil)) != v.Release.DumpSHA256 {
		cleanup()
		return "", nil, errors.New("verified law dump changed before restore")
	}
	if _, err = v.dumpFile.Seek(0, io.SeekStart); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("rewind verified law dump: %w", err)
	}
	return staged, cleanup, nil
}

type siblingKey struct {
	parent int64
	base   string
}

type indexedDocument struct {
	doc      lawreview.Document
	facts    ProjectedDocument
	byID     map[int64]retrieval.Provision
	byAnchor map[string]retrieval.Provision
	suffixed map[siblingKey]bool
}

func indexDocument(doc lawreview.Document) indexedDocument {
	if !doc.Present {
		return indexedDocument{doc: doc}
	}
	idx := indexedDocument{
		doc: doc,
		facts: ProjectedDocument{
			Present:          true,
			NumberNorm:       doc.NumberNorm,
			TextSource:       doc.TextSource,
			TextComplete:     doc.TextComplete,
			BaselineServed:   doc.Baseline,
			StatusClass:      doc.StatusClass,
			StatusBasis:      doc.StatusBasis,
			IsCurrent:        doc.IsCurrent,
			ValidityConflict: doc.ValidityConflict,
			EffectiveFrom:    formatCivilDate(doc.EffectiveFrom),
			EffectiveTo:      formatCivilDate(doc.EffectiveTo),
		},
		byID:     make(map[int64]retrieval.Provision, len(doc.Nodes)),
		byAnchor: make(map[string]retrieval.Provision, len(doc.Nodes)),
		suffixed: make(map[siblingKey]bool),
	}
	for _, node := range doc.Nodes {
		idx.byID[node.ID] = node
		idx.byAnchor[node.Identity.Anchor] = node
		base, hasSuffix := anchorBase(node.Identity.Anchor)
		if hasSuffix {
			idx.suffixed[siblingKey{parentID(node), base}] = true
		}
	}
	return idx
}

func buildProjection(targets []Target, docs map[string]lawreview.Document) (Projection, error) {
	indexed := make(map[string]indexedDocument, len(docs))
	out := Projection{
		Version: ProjectionVersion,
		Targets: make([]ProjectedTarget, 0, len(targets)),
	}
	for _, t := range targets {
		idx, ok := indexed[t.DocumentKey]
		if !ok {
			idx = indexDocument(docs[t.DocumentKey])
			indexed[t.DocumentKey] = idx
		}
		pt, err := projectTarget(t, idx)
		if err != nil {
			return Projection{}, err
		}
		out.Targets = append(out.Targets, pt)
	}
	if err := validateProjection(out); err != nil {
		return Projection{}, err
	}
	return out, nil
}

func projectTarget(t Target, idx indexedDocument) (ProjectedTarget, error) {
	pt := ProjectedTarget{
		DocumentKey: t.DocumentKey,
		Anchor:      t.Anchor,
		Document:    idx.facts,
		Ancestors:   []ProjectedAncestor{},
	}
	if !idx.doc.Present {
		return pt, nil
	}
	node, found := idx.byAnchor[t.Anchor]
	if !found {
		return pt, nil
	}
	chain := []retrieval.Provision{node}
	seen := map[int64]bool{node.ID: true}
	for current := node; current.ParentID != nil; {
		parent, ok := idx.byID[*current.ParentID]
		if !ok || seen[parent.ID] {
			return ProjectedTarget{}, fmt.Errorf("invalid provision ancestry for %s", t.DocumentKey)
		}
		seen[parent.ID] = true
		chain = append(chain, parent)
		current = parent
	}
	slices.Reverse(chain)

	ancestors := make([]ProjectedAncestor, 0, len(chain)-1)
	for _, anc := range chain[:len(chain)-1] {
		ancestors = append(ancestors, ProjectedAncestor{
			Anchor:    anc.Identity.Anchor,
			Heading:   anc.Heading,
			Ambiguous: nodeAnchorAmbiguous(anc, idx.suffixed),
		})
	}
	proj, ok := idx.doc.Projections[t.Anchor]
	if !ok {
		own, gaps := retrieval.OwnText(idx.doc.Nodes, node)
		proj = lawreview.Projection{Text: own, Ambiguous: len(gaps) != 0}
	}
	pt.Present = true
	pt.Text = node.Text
	pt.Heading = node.Heading
	pt.Ancestors = ancestors
	pt.AnchorAmbiguous = nodeAnchorAmbiguous(node, idx.suffixed)
	pt.OwnText = proj.Text
	pt.OwnTextAmbiguous = proj.Ambiguous
	return pt, nil
}

func parentID(node retrieval.Provision) int64 {
	if node.ParentID == nil {
		return 0
	}
	return *node.ParentID
}

func nodeAnchorAmbiguous(node retrieval.Provision, suffixed map[siblingKey]bool) bool {
	base, hasSuffix := anchorBase(node.Identity.Anchor)
	if hasSuffix || suffixed[siblingKey{parentID(node), base}] {
		return true
	}
	if node.ParentID == nil {
		for _, component := range strings.Split(node.Identity.Anchor, "/") {
			if _, ok := anchorBase(component); ok {
				return true
			}
		}
	}
	return false
}

func anchorBase(anchor string) (string, bool) {
	at := strings.LastIndexByte(anchor, '~')
	if at < 0 || at == len(anchor)-1 || strings.Trim(anchor[at+1:], "0123456789") != "" {
		return anchor, false
	}
	return anchor[:at], true
}

func formatCivilDate(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.UTC().Format(time.DateOnly)
	return &s
}
