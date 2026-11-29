package ocr

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strconv"

	"danny.vn/trachuan/internal/releaseverify"
)

func readCheckerInput(path string, liveLayout bool) (bundleContents, error) {
	var result bundleContents
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return result, err
	}
	defer func() { _ = dir.Close() }()
	result.Manifest, err = readPrivateAt(dir, "manifest.json", 1024*1024)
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
	if err = verifyBundleMember(dir, "pages.jsonl", v.Pages, int64(maxPages)*6_001_024, func(r io.Reader) error {
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 4096), 6_001_025)
		scanner.Split(bundlePageLine)
		nonempty := false
		for scanner.Scan() {
			line := scanner.Bytes()
			var row bundlePage
			if !validBundleJSON(line) || json.Unmarshal(line, &row) != nil || len(row.Text) > maxPageTextBytes || row.Page != len(result.Pages)+1 || row.Page > len(v.Images) || row.ImageSHA256 != v.Images[row.Page-1].SHA256 {
				return errors.New("invalid bundle page")
			}
			canonical, e := json.Marshal(row)
			if e != nil || !bytes.Equal(canonical, line) {
				return errors.New("noncanonical bundle page")
			}
			nonempty = nonempty || hasPageReading(row.Text)
			result.Pages = append(result.Pages, row)
		}
		if e := scanner.Err(); e != nil {
			return e
		}
		if len(result.Pages) != len(v.Images) || !nonempty {
			return errors.New("invalid bundle pages")
		}
		return nil
	}); err != nil {
		return result, err
	}
	imageDir, e := releaseverify.OpenPrivateDirectory(filepath.Join(path, "images"))
	if e != nil {
		return result, e
	}
	defer func() { _ = imageDir.Close() }()
	names := map[string]bool{}
	for i, ref := range v.Images {
		name := strconv.Itoa(i+1) + ".jpg"
		names[name] = true
		if e = verifyBundleMember(imageDir, name, ref, maxPageBytes, nil); e != nil {
			return result, e
		}
	}
	if e = bundleEntries(imageDir, names); e != nil {
		return result, e
	}

	entries, err := dir.Readdirnames(-1)
	if err != nil {
		return result, err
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
	return result, nil
}
