package releasechange

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"unicode/utf8"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/releaseverify"
)

func LoadVerifiedPredecessor(ctx context.Context, artifacts artifact.Store, run stage.Run) (VerifiedPredecessor, error) {
	if run.Snapshot.GapPolicy == nil {
		return VerifiedPredecessor{}, refuse("verified predecessor reader requires an opted-in gap policy run")
	}
	if err := CheckSnapshotProofConsistency(run.Country, run.Rel, run.Snapshot); err != nil {
		return VerifiedPredecessor{}, err
	}
	proof := *run.Snapshot.PredecessorProof
	if proof.State == "no_previous" {
		return VerifyNoPreviousPredecessor(run.Country, run.Rel)
	}
	memberPins := map[string]string{
		stage.PreviousReportFile: proof.ReportSHA256,
		PredecessorManifestFile:  proof.ManifestSHA256,
		PredecessorBundleFile:    proof.BundleSHA256,
	}
	hasEvidence := proof.FindingsSHA256 != noneValue
	if hasEvidence {
		memberPins[PredecessorFindingsFile] = proof.FindingsSHA256
		memberPins[PredecessorIdentityFile] = proof.IdentitySHA256
	}
	capsuleDir := artifacts.Abs(run.Snapshot.PreviousReport.Path)
	var (
		reportBytes       []byte
		manifestBytes     []byte
		bundleBytes       []byte
		findingsBytes     []byte
		validatedIdentity *ValidatedIdentity
	)
	err := artifact.VerifyCapsule(ctx, capsuleDir, proof.ArtifactSHA256, memberPins, func(name string, r io.Reader) error {
		switch name {
		case stage.PreviousReportFile:
			var readErr error
			reportBytes, readErr = readExactBounded(r, ReportSizeLimit)
			return readErr
		case PredecessorManifestFile:
			var readErr error
			manifestBytes, readErr = readExactBounded(r, ManifestSizeLimit)
			return readErr
		case PredecessorBundleFile:
			var readErr error
			bundleBytes, readErr = readExactBounded(r, BundleSizeLimit)
			return readErr
		case PredecessorFindingsFile:
			var readErr error
			findingsBytes, readErr = readExactBounded(r, FindingsSizeLimit)
			return readErr
		case PredecessorIdentityFile:
			validated, streamErr := ValidateIdentityStream(r)
			if streamErr != nil {
				return streamErr
			}
			validatedIdentity = &validated
			return nil
		default:
			return refuse("unexpected capsule member %q", name)
		}
	})
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return VerifiedPredecessor{}, err
		}
		var input *InputError
		if errors.As(err, &input) {
			return VerifiedPredecessor{}, err
		}
		return VerifiedPredecessor{}, refuse("verify predecessor capsule: %v", err)
	}
	manifest, err := parseCapsuleManifest(manifestBytes, proof.Country, proof.Rel)
	if err != nil {
		return VerifiedPredecessor{}, err
	}
	if manifest.HasEvidence != hasEvidence {
		return VerifiedPredecessor{}, refuse("capsule manifest evidence disagrees with committed proof")
	}
	if err = validateCapsuleBundleJSON(bundleBytes); err != nil {
		return VerifiedPredecessor{}, err
	}
	if hasEvidence && (validatedIdentity == nil || validatedIdentity.SHA256() != proof.IdentitySHA256) {
		return VerifiedPredecessor{}, refuse("capsule identity digest disagrees with committed proof")
	}
	out, err := buildVerifiedSignedPredecessor(manifest, manifestBytes, bundleBytes, run.Rel, reportBytes, findingsBytes, validatedIdentity)
	if err != nil {
		return VerifiedPredecessor{}, err
	}
	if out.Proof() != proof {
		return VerifiedPredecessor{}, refuse("replayed predecessor capsule differs from committed proof")
	}
	if hasEvidence {
		out.IdentityPath = filepath.Join(capsuleDir, PredecessorIdentityFile)
	}
	return out, nil
}

func readExactBounded(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, refuse("capsule member exceeds %d byte limit", limit)
	}
	return data, nil
}

func parseCapsuleManifest(data []byte, country, rel string) (VerifiedManifest, error) {
	if len(data) == 0 || len(data) > ManifestSizeLimit || !utf8.Valid(data) {
		return VerifiedManifest{}, refuse("invalid capsule manifest bytes")
	}
	m, err := releaseverify.DecodeManifestJSON(data)
	if err != nil {
		return VerifiedManifest{}, refuse("decode capsule manifest: %v", err)
	}
	if err = capsuleManifestDepth(map[string]any(m), 0, false); err != nil {
		return VerifiedManifest{}, refuse("decode capsule manifest: %v", err)
	}
	recipes, ok := m["recipes"].(map[string]any)
	if !ok {
		return VerifiedManifest{}, refuse("capsule manifest recipes missing")
	}
	for _, name := range []string{"dense", "chunk", "lexical", "retrieval"} {
		raw, encodeErr := json.Marshal(recipes[name])
		if encodeErr != nil || !exactjson.ValidRecipe(raw) {
			return VerifiedManifest{}, refuse("invalid capsule %s recipe", name)
		}
	}
	if m["kind"] != "trachuan.corpus-release" || m["version"] != json.Number("1") || m["database"] != "corpus_"+country+"_"+rel {
		return VerifiedManifest{}, refuse("invalid capsule manifest identity")
	}
	return extractManifestMap(m, country, rel)
}

func capsuleManifestDepth(value any, depth int, recipes bool) error {
	if depth > 64 {
		return fmt.Errorf("JSON nesting limit")
	}
	switch item := value.(type) {
	case map[string]any:
		for key, child := range item {
			if recipes && (key == "dense" || key == "chunk" || key == "lexical" || key == "retrieval") {
				continue
			}
			if err := capsuleManifestDepth(child, depth+1, depth == 0 && key == "recipes"); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range item {
			if err := capsuleManifestDepth(child, depth+1, false); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateCapsuleBundleJSON(data []byte) error {
	if len(data) == 0 || len(data) > BundleSizeLimit || !utf8.Valid(data) {
		return refuse("invalid capsule bundle bytes")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	val, err := decodeUniqueJSONDepth(dec, 0)
	if err != nil {
		return refuse("decode capsule bundle: %v", err)
	}
	if _, err = dec.Token(); !errors.Is(err, io.EOF) {
		return refuse("trailing capsule bundle JSON")
	}
	if _, ok := val.(map[string]any); !ok {
		return refuse("capsule bundle is not a JSON object")
	}
	return nil
}

func decodeUniqueJSONDepth(d *json.Decoder, depth int) (any, error) {
	if depth > 64 {
		return nil, fmt.Errorf("JSON nesting limit")
	}
	tok, err := d.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return tok, nil
	}
	switch delim {
	case '{':
		obj := map[string]any{}
		for d.More() {
			k, keyErr := d.Token()
			if keyErr != nil {
				return nil, keyErr
			}
			key, okKey := k.(string)
			if !okKey {
				return nil, fmt.Errorf("invalid JSON key")
			}
			if _, exists := obj[key]; exists {
				return nil, fmt.Errorf("duplicate key %q", key)
			}
			v, valErr := decodeUniqueJSONDepth(d, depth+1)
			if valErr != nil {
				return nil, valErr
			}
			obj[key] = v
		}
		_, err = d.Token()
		return obj, err
	case '[':
		arr := []any{}
		for d.More() {
			v, valErr := decodeUniqueJSONDepth(d, depth+1)
			if valErr != nil {
				return nil, valErr
			}
			arr = append(arr, v)
		}
		_, err = d.Token()
		return arr, err
	default:
		return nil, fmt.Errorf("unexpected delimiter")
	}
}
