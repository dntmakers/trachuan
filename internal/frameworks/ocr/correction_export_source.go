package ocr

import (
	"errors"
	"os"
	"path/filepath"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/releaseverify"
)

func resolveCorrectionSource(l *ledger, visionKey, visionDigest, sourceDigest string, checkers []registry.OCRChecker, terms map[string]registry.OCRTerms) (*boundCheck, error) {
	bound, _, err := resolveCorrectionSourceBundle(l, visionKey, visionDigest, sourceDigest, checkers, terms)
	return bound, err
}

func resolveCorrectionSourceBundle(l *ledger, visionKey, visionDigest, sourceDigest string, checkers []registry.OCRChecker, terms map[string]registry.OCRTerms) (*boundCheck, checkManifest, error) {
	candidates, err := checkerCandidates(checkers, visionDigest, terms)
	if err != nil {
		return nil, checkManifest{}, err
	}
	var found *boundCheck
	var foundManifest checkManifest
	for _, candidate := range candidates {
		if !candidate.valid {
			continue
		}
		var keys []string
		if candidate.agent {
			for _, r := range l.records {
				if r.Kind != "agent_check" || r.TermsID != candidate.termsID || r.TermsDigest != candidate.key.Terms {
					continue
				}
				key, e := (agentCheckerKey{VisionManifest: visionDigest, Recipe: candidate.key.Recipe, Terms: candidate.key.Terms, ModelID: r.ModelID}).digest()
				if e == nil && key == r.CheckKey {
					keys = append(keys, key)
				}
			}
		} else {
			key, e := candidate.key.digest()
			if e != nil {
				return nil, checkManifest{}, e
			}
			keys = append(keys, key)
		}
		for _, key := range keys {
			var path string
			if candidate.agent {
				r := agentCompletion(l, key)
				if r == nil {
					continue
				}
				path, _, err = agentBundleLocation(l, *r)
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				if err != nil {
					return nil, checkManifest{}, err
				}
			} else {
				var exists bool
				path, exists, err = captureDirectory(l.work, "check", key)
				if err != nil {
					return nil, checkManifest{}, err
				}
				if !exists {
					continue
				}
			}
			dir, e := releaseverify.OpenPrivateDirectory(filepath.Clean(path))
			if e != nil {
				return nil, checkManifest{}, e
			}
			manifest, e := readPrivateAt(dir, "manifest.json", 1024*1024)
			identityErr := verifyDirectoryIdentity(path, dir)
			closeErr := dir.Close()
			if identityErr != nil || closeErr != nil {
				return nil, checkManifest{}, errors.Join(identityErr, closeErr)
			}
			if e != nil {
				if failure := captureProofError(l, e); failure != nil {
					return nil, checkManifest{}, failure
				}
				continue
			}
			if hashLine(manifest) != sourceDigest {
				continue
			}
			if candidate.agent {
				verifiedPath, verifyErr := agentBundlePath(l, *agentCompletion(l, key))
				if verifyErr != nil {
					return nil, checkManifest{}, verifyErr
				}
				if verifiedPath != path {
					return nil, checkManifest{}, errors.New("source check path changed")
				}
			}
			check, e := readBundleDirectory(filepath.Clean(path), "check")
			if e != nil {
				return nil, checkManifest{}, e
			}
			if hashLine(check.Manifest) != sourceDigest {
				return nil, checkManifest{}, errors.New("source check changed")
			}
			if check.Check.TermsID != candidate.termsID || check.Check.TermsSHA256 != candidate.key.Terms || check.Check.Recipe.SHA256 != candidate.key.Recipe || check.Check.VisionManifestSHA256 != visionDigest {
				return nil, checkManifest{}, errors.New("source check mismatch")
			}
			bound, e := proofCheck(l, visionKey, key, terms)
			if e != nil {
				return nil, checkManifest{}, e
			}
			if bound.binding.CheckManifestSHA256 != sourceDigest {
				return nil, checkManifest{}, errors.New("source check changed")
			}
			if found != nil {
				return nil, checkManifest{}, errors.New("duplicate source check")
			}
			found, foundManifest = bound, check.Check
		}
	}
	if found == nil {
		return nil, checkManifest{}, errors.New("source check not found")
	}
	return found, foundManifest, nil
}
