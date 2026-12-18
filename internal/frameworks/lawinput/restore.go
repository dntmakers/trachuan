package lawinput

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"danny.vn/trachuan/internal/knowledge"
	"danny.vn/trachuan/internal/lawkey"
	"danny.vn/trachuan/internal/lawreview"
)

type RestoreConfig struct {
	BuilderURL  string
	BuilderRole string
	Template    string
	PgRestore   string
	TempDir     string
	ConfigErr   error
}

func NewRestoreConfig(builderURL, template, pgRestore, tempDir string) RestoreConfig {
	if template == "" {
		template = "corpus_template"
	}
	return RestoreConfig{
		BuilderURL:  builderURL,
		BuilderRole: "corpus_builder",
		Template:    template,
		PgRestore:   pgRestore,
		TempDir:     tempDir,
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
	ordered, err := normalizeTargets(verified.release.Country, targets)
	if err != nil {
		return Result{}, err
	}
	out := Result{
		Release:       verified.release,
		ManifestBytes: bytes.Clone(verified.manifestBytes),
		BundleBytes:   bytes.Clone(verified.bundleBytes),
		Projection:    Projection{Version: ProjectionVersion, Targets: []ProjectedTarget{}},
	}
	if len(ordered) == 0 {
		return out, nil
	}
	if err = checkNoSymlinkDirectory(cfg.TempDir); err != nil {
		return Result{}, err
	}
	if cfg.ConfigErr != nil {
		return Result{}, fmt.Errorf("restore law input: %w", cfg.ConfigErr)
	}
	if cfg.PgRestore == "" {
		return Result{}, errMissingPgRestore
	}

	lrCfg := lawreview.Config{
		BuilderURL:  cfg.BuilderURL,
		BuilderRole: cfg.BuilderRole,
		Template:    cfg.Template,
		PgRestore:   cfg.PgRestore,
		TempDir:     cfg.TempDir,
	}
	if lrCfg.BuilderRole == "" {
		lrCfg.BuilderRole = "corpus_builder"
	}
	if lrCfg.Template == "" {
		lrCfg.Template = "corpus_template"
	}

	release := lawreview.Release{
		Country:        verified.release.Country,
		Rel:            verified.release.Rel,
		ManifestSHA256: verified.release.ManifestSHA256,
		DumpObject:     verified.dumpObject,
		DumpFile:       verified.dumpFile,
		DumpSHA256:     verified.release.DumpSHA256,
		DumpSize:       verified.release.DumpSize,
		SchemaVersion:  verified.release.SchemaVersion,
		Extensions:     verified.extensions,
		Recipes:        verified.recipes,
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

var errMissingPgRestore = errors.New("restore law input: pg_restore path is required")

var errUnverifiedRelease = errors.New("missing verified law release")

func validateVerifiedForRestore(v *Verified) error {
	if v == nil || !v.verified || v.dumpFile == nil {
		return errUnverifiedRelease
	}
	if v.release.SchemaVersion != 9 {
		return fmt.Errorf("unsupported law schema version %d", v.release.SchemaVersion)
	}
	if !validCountry(v.release.Country) || !validRelease(v.release.Rel) || v.release.Sequence <= 0 {
		return errors.New("invalid verified law release identity")
	}
	if !hexSHA256Pattern.MatchString(v.release.ManifestSHA256) || !hexSHA256Pattern.MatchString(v.release.DumpSHA256) || v.release.DumpSize <= 0 || v.release.DumpSize > MaxDumpBytes {
		return errors.New("invalid verified law release digests")
	}
	if len(v.manifestBytes) == 0 || len(v.bundleBytes) == 0 {
		return errors.New("missing verified manifest or bundle bytes")
	}
	if v.dumpObject != v.release.Country+"/"+v.release.Rel+"/corpus.dump" {
		return errors.New("invalid verified dump object")
	}
	if len(v.extensions) != 2 || v.extensions["vector"] == "" || v.extensions["ltree"] == "" {
		return errors.New("invalid verified extension versions")
	}
	for _, raw := range []json.RawMessage{v.recipes.Dense, v.recipes.Chunk, v.recipes.Lexical, v.recipes.Retrieval} {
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

type documentProjectionState struct {
	doc   lawreview.Document
	facts ProjectedDocument
	tree  *lawreview.AnchorTree
}

func buildProjection(targets []Target, docs map[string]lawreview.Document) (Projection, error) {
	states := make(map[string]documentProjectionState, len(docs))
	out := Projection{
		Version: ProjectionVersion,
		Targets: make([]ProjectedTarget, 0, len(targets)),
	}
	for _, t := range targets {
		state, ok := states[t.DocumentKey]
		if !ok {
			doc := docs[t.DocumentKey]
			state = documentProjectionState{
				doc:   doc,
				facts: projectDocumentFacts(doc),
				tree:  lawreview.NewAnchorTree(doc),
			}
			states[t.DocumentKey] = state
		}
		pt, err := projectTarget(t, state)
		if err != nil {
			return Projection{}, err
		}
		out.Targets = append(out.Targets, pt)
	}
	if err := ValidateProjection(out); err != nil {
		return Projection{}, err
	}
	return out, nil
}

func projectDocumentFacts(doc lawreview.Document) ProjectedDocument {
	if !doc.Present {
		return ProjectedDocument{}
	}
	return ProjectedDocument{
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
	}
}

func projectTarget(t Target, state documentProjectionState) (ProjectedTarget, error) {
	pt := ProjectedTarget{
		DocumentKey: t.DocumentKey,
		Anchor:      t.Anchor,
		Document:    state.facts,
		Ancestors:   []ProjectedAncestor{},
	}
	if !state.doc.Present {
		return pt, nil
	}
	resolved, err := state.tree.Resolve(t.Anchor)
	if err != nil {
		return ProjectedTarget{}, fmt.Errorf("invalid provision ancestry for %s", t.DocumentKey)
	}
	if !resolved.Present {
		return pt, nil
	}
	proj, ok := state.doc.Projections[t.Anchor]
	if !ok {
		return ProjectedTarget{}, fmt.Errorf("missing frozen own-text projection for %s", t.DocumentKey)
	}
	ancestors := make([]ProjectedAncestor, len(resolved.Ancestors))
	for i, anc := range resolved.Ancestors {
		ancestors[i] = ProjectedAncestor{
			Anchor:    anc.Anchor,
			Heading:   anc.Heading,
			Ambiguous: anc.Ambiguous,
		}
	}
	pt.Present = true
	pt.Text = resolved.Provision.Text
	pt.Heading = resolved.Provision.Heading
	pt.Ancestors = ancestors
	pt.TargetAmbiguous = resolved.AnchorAmbiguous
	pt.AnchorAmbiguous = resolved.AnyAnchorAmbiguous()
	pt.OwnText = proj.Text
	pt.OwnTextAmbiguous = proj.Ambiguous
	return pt, nil
}

func formatCivilDate(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.UTC().Format(time.DateOnly)
	return &s
}
