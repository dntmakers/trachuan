package ocr

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"

	"danny.vn/trachuan/internal/releaseverify"
)

func readCheckerInput(path string, liveLayout bool) (bundleContents, error) {
	return readCheckerInputWith(path, liveLayout, nil)
}

func readCheckerInputWith(path string, liveLayout bool, sealed *sealedFileReader) (bundleContents, error) {
	var result bundleContents
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return result, err
	}
	defer func() { _ = dir.Close() }()
	result.Manifest, err = readBundleManifest(dir, path, sealed)
	if err != nil {
		return result, err
	}
	result.Vision, err = decodeVisionManifest(result.Manifest)
	if err != nil {
		return result, err
	}
	v := result.Vision
	if len(v.Images) > maxPages {
		return result, errors.New("too many images")
	}
	var pages []bundlePage
	if err = verifySourceMember(sealed, dir, path, "pages.jsonl", v.Pages, int64(maxPages)*6_001_024, func(r io.Reader) error {
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 4096), 6_001_025)
		scanner.Split(bundlePageLine)
		nonempty := false
		for scanner.Scan() {
			line := scanner.Bytes()
			var row bundlePage
			if !validBundleJSON(line) || json.Unmarshal(line, &row) != nil || !validPageText(row.Text) || row.Page != len(pages)+1 || row.Page > len(v.Images) || row.ImageSHA256 != v.Images[row.Page-1].SHA256 {
				return errors.New("invalid bundle page")
			}
			canonical, e := json.Marshal(row)
			if e != nil || !bytes.Equal(canonical, line) {
				return errors.New("noncanonical bundle page")
			}
			nonempty = nonempty || hasPageReading(row.Text)
			pages = append(pages, row)
		}
		if e := scanner.Err(); e != nil {
			return e
		}
		if len(pages) != len(v.Images) || !nonempty {
			return errors.New("invalid bundle pages")
		}
		return nil
	}); err != nil {
		return result, err
	}
	result.Pages = pages
	imageDir, e := releaseverify.OpenPrivateDirectory(filepath.Join(path, "images"))
	if e != nil {
		return result, e
	}
	defer func() { _ = imageDir.Close() }()
	names := map[string]bool{}
	hasher := newBundleInputHasher(len(result.Pages))
	for i, ref := range v.Images {
		name := strconv.Itoa(i+1) + ".jpg"
		names[name] = true
		if e = verifySourceMember(sealed, imageDir, filepath.Join(path, "images"), name, ref, maxPageBytes, func(r io.Reader) error { return hasher.writeImage(ref.Size, r) }); e != nil {
			return result, e
		}
		hasher.writeText(result.Pages[i].Text)
	}
	if e = bundleEntries(imageDir, names); e != nil {
		return result, e
	}

	entries, err := dir.Readdirnames(5)
	if err != nil && !errors.Is(err, io.EOF) {
		return result, fmt.Errorf("read checker input directory: %w: %w", releaseverify.ErrPrivateIO, err)
	}
	if len(entries) > 4 {
		return result, errors.New("too many checker input entries")
	}
	expected := map[string]bool{"manifest.json": true, "pages.jsonl": true, "images": true}
	for _, name := range entries {
		if liveLayout && name == "recipe.json" {
			continue
		}
		if !expected[name] {
			return result, errors.New("unexpected checker input entry")
		}
		delete(expected, name)
	}
	if len(expected) != 0 {
		return result, errors.New("missing checker input entry")
	}
	result.InputSHA256 = hasher.digest()
	return result, nil
}
