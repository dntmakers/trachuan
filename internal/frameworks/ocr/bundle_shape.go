package ocr

import (
	"encoding/json"
	"errors"
	"strconv"
)

type stageShape struct {
	dirs  map[string]bool
	files map[string]bool
}

func agentStageShape() stageShape {
	shape := stageShape{dirs: map[string]bool{"batches": true}, files: map[string]bool{"instruction.txt": true, "schema.json": true, "edition.json": true, "batches.json": true}}
	for batch := 1; batch <= 63; batch++ {
		dir := "batches/" + strconv.Itoa(batch)
		shape.dirs[dir] = true
		shape.files[dir+"/reply.json"] = true
		for page := 1; page <= 8; page++ {
			base := dir + "/" + strconv.Itoa(page)
			shape.files[base+".jpg"] = true
			shape.files[base+".txt"] = true
		}
	}
	return shape
}

func bundleStageShape() stageShape {
	shape := stageShape{dirs: map[string]bool{"images": true}, files: map[string]bool{"manifest.json": true, "recipe.json": true, "pages.jsonl": true, "check.json": true}}
	for i := 1; i <= maxPages; i++ {
		shape.files["images/"+strconv.Itoa(i)+".jpg"] = true
	}
	return shape
}

func agentExpectedFiles(run string, files map[string][]byte) (map[string]bool, error) {
	var batches agentBatches
	if json.Unmarshal(files["batches.json"], &batches) != nil || batches.RunID != run || len(batches.Batches) < 1 || len(batches.Batches) > 63 {
		return nil, errors.New("invalid agent batches")
	}
	expected := map[string]bool{"instruction.txt": true, "schema.json": true, "edition.json": true, "batches.json": true}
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
