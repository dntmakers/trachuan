package ocr

import "testing"

func TestStageShape_AgentGrammar(t *testing.T) {
	shape := agentStageShape()
	for _, path := range []string{"instruction.txt", "schema.json", "edition.json", "batches.json", "batches/1/1.jpg", "batches/63/8.txt", "batches/63/reply.json"} {
		if !shape.files[path] {
			t.Errorf("missing allowed file %s", path)
		}
	}
	for _, path := range []string{"batches", "batches/1", "batches/63"} {
		if !shape.dirs[path] {
			t.Errorf("missing allowed directory %s", path)
		}
	}
	for _, path := range []string{"batches/0", "batches/64", "batches/01", "batches/1/9.jpg", "batches/1/1.png", "batches/1/1.txt/extra"} {
		if shape.dirs[path] || shape.files[path] {
			t.Errorf("unexpected allowed path %s", path)
		}
	}
}

func TestStageNode_ExactRejectsExtraDirectory(t *testing.T) {
	root := &stageNode{dir: true, children: []*stageNode{{name: "batches", dir: true, children: []*stageNode{{name: "2", dir: true}}}}}
	if err := root.exact("", map[string]bool{}); err == nil {
		t.Fatal("accepted extra directory")
	}
}
