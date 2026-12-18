package ocr

import (
	"encoding/json"
	"errors"
	"strconv"
)

type stageShape struct {
	dirs   map[string]bool
	files  map[string]bool
	limits map[string]int64
}

func agentStageShape() stageShape {
	shape := stageShape{dirs: map[string]bool{"batches": true}, files: map[string]bool{"instruction.txt": true, "schema.json": true, "edition.json": true, "batches.json": true}, limits: map[string]int64{"instruction.txt": 1024 * 1024, "schema.json": 1024 * 1024, "edition.json": 1024 * 1024, "batches.json": 1024 * 1024}}
	for _, name := range []string{"handoff.json", "recipe.json"} {
		shape.files[name] = true
		shape.limits[name] = 1024 * 1024
	}
	for batch := 1; batch <= 63; batch++ {
		dir := "batches/" + strconv.Itoa(batch)
		shape.dirs[dir] = true
		shape.files[dir+"/reply.json"] = true
		shape.limits[dir+"/reply.json"] = 16 * 1024 * 1024
		shape.files[dir+"/binding.json"] = true
		shape.limits[dir+"/binding.json"] = 1024 * 1024
		for page := 1; page <= 8; page++ {
			base := dir + "/" + strconv.Itoa(page)
			shape.files[base+".jpg"] = true
			shape.files[base+".txt"] = true
			shape.limits[base+".jpg"] = maxPageBytes
			shape.limits[base+".txt"] = maxPageTextBytes
		}
	}
	return shape
}

func correctionStageShape() stageShape {
	shape := agentStageShape()
	for batch := 1; batch <= 63; batch++ {
		name := "batches/" + strconv.Itoa(batch) + "/findings.json"
		shape.files[name] = true
		shape.limits[name] = int64(maxCorrectionFindingsBytes)
	}
	return shape
}

func bundleStageShape() stageShape {
	shape := stageShape{dirs: map[string]bool{"images": true}, files: map[string]bool{"manifest.json": true, "recipe.json": true, "pages.jsonl": true, "check.json": true}, limits: map[string]int64{"manifest.json": maxBundleManifestBytes, "recipe.json": maxBundleRecipeBytes, "pages.jsonl": maxBundlePagesBytes, "check.json": maxCheckEvidenceBytes}}
	for i := 1; i <= maxPages; i++ {
		name := "images/" + strconv.Itoa(i) + ".jpg"
		shape.files[name] = true
		shape.limits[name] = maxPageBytes
	}
	shape.dirs["replies"] = true
	shape.files["batches.json"] = true
	shape.limits["batches.json"] = maxBundleBatchesBytes
	for i := 1; i <= 63; i++ {
		name := "replies/" + strconv.Itoa(i) + ".json"
		shape.files[name] = true
		shape.limits[name] = maxCorrectionReplyBytes
	}
	return shape
}

func agentEvidenceStageShape() stageShape {
	shape := stageShape{dirs: map[string]bool{"replies": true}, files: map[string]bool{"check.json": true, "batches.json": true}, limits: map[string]int64{"check.json": maxCheckEvidenceBytes, "batches.json": maxBundleBatchesBytes}}
	for i := 1; i <= 63; i++ {
		name := "replies/" + strconv.Itoa(i) + ".json"
		shape.files[name] = true
		shape.limits[name] = maxCorrectionReplyBytes
	}
	return shape
}

func agentExpectedFiles(run string, files map[string][]byte) (map[string]bool, error) {
	var batches agentBatches
	if json.Unmarshal(files["batches.json"], &batches) != nil || batches.RunID != run || len(batches.Batches) < 1 || len(batches.Batches) > 63 {
		return nil, errors.New("invalid agent batches")
	}
	bound := batches.CorrectedManifestSHA256 != ""
	expected := map[string]bool{"instruction.txt": true, "schema.json": true, "edition.json": true, "batches.json": true, "handoff.json": true}
	if bound {
		expected["recipe.json"] = true
	}
	pages := 0
	for i, batch := range batches.Batches {
		if batch.Batch != i+1 || len(batch.Pages) < 1 || len(batch.Pages) > 8 || (i < len(batches.Batches)-1 && len(batch.Pages) != 8) {
			return nil, errors.New("invalid agent batch")
		}
		pages += len(batch.Pages)
		if pages > maxPages {
			return nil, errors.New("too many agent pages")
		}
		prefix := "batches/" + strconv.Itoa(i+1) + "/"
		expected[prefix+"reply.json"] = true
		if bound {
			expected[prefix+"binding.json"] = true
		}
		for j := range batch.Pages {
			expected[prefix+strconv.Itoa(j+1)+".jpg"] = true
			expected[prefix+strconv.Itoa(j+1)+".txt"] = true
		}
	}
	if len(expected) != len(files) {
		return nil, errors.New("incomplete agent export")
	}
	for name := range expected {
		if _, ok := files[name]; !ok {
			return nil, errors.New("incomplete agent export")
		}
	}
	return expected, nil
}

func correctionEvidenceStageShape() stageShape {
	shape := stageShape{dirs: map[string]bool{"replies": true}, files: map[string]bool{"correction.json": true, "batches.json": true, "edits.jsonl": true}, limits: map[string]int64{"correction.json": maxCheckEvidenceBytes, "batches.json": maxBundleBatchesBytes, "edits.jsonl": maxCorrectionEditBytes}}
	for i := 1; i <= 63; i++ {
		name := "replies/" + strconv.Itoa(i) + ".json"
		shape.files[name] = true
		shape.limits[name] = maxCorrectionReplyBytes
	}
	return shape
}

func correctedBundleStageShape() stageShape {
	shape := correctionEvidenceStageShape()
	shape.files["manifest.json"] = true
	shape.limits["manifest.json"] = maxBundleManifestBytes
	shape.files["recipe.json"] = true
	shape.limits["recipe.json"] = maxBundleRecipeBytes
	return shape
}

func stageShapeFor(kind string) stageShape {
	switch kind {
	case "agent":
		return agentStageShape()
	case "correction":
		return correctionStageShape()
	case "agent-results":
		return agentEvidenceStageShape()
	case "correction-results":
		return correctionEvidenceStageShape()
	case "corrected":
		return correctedBundleStageShape()
	case "acceptance":
		return acceptanceStageShape()
	}
	return bundleStageShape()
}

func validateStagedBundle(path, kind, key string) error {
	var err error
	switch kind {
	case "agent", "correction":
	case "agent-results":
		_, err = readAgentEvidenceDirectory(path, key)
	case "correction-results":
		_, err = readCorrectionEvidenceDirectory(path, key)
	case "corrected":
		_, err = readCorrectedBundleDirectory(path, nil)
	case "acceptance":
		_, err = readAcceptanceDirectory(path)
	default:
		_, err = readBundleDirectory(path, kind)
	}
	return err
}
