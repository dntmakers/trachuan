package releasechange

import (
	"bytes"
	"io"
	"os"
	"testing"
)

type countingReaderAt struct {
	r      io.ReaderAt
	starts int
}

func (r *countingReaderAt) ReadAt(p []byte, offset int64) (int, error) {
	if offset == 0 {
		r.starts++
	}
	return r.r.ReadAt(p, offset)
}

func TestWriteChanges_PinnedPredecessor(t *testing.T) {
	c := newChangesCase(t)
	in := c.inputs()
	var expected bytes.Buffer
	if err := writeChanges(&expected, in); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(in.predecessor)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	stat, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(in.predecessor); err != nil {
		t.Fatal(err)
	}
	reader := &countingReaderAt{r: file}
	current, err := os.Open(in.current)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = current.Close() }()
	currentStat, err := current.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(in.current); err != nil {
		t.Fatal(err)
	}
	currentReader := &countingReaderAt{r: current}
	api := ChangeInputs{CurrentReader: currentReader, CurrentSize: currentStat.Size(), PredecessorReader: reader, PredecessorSize: stat.Size(), Members: in.Members, Bindings: in.bindings}
	var got bytes.Buffer
	if err = WriteChanges(&got, api); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), expected.Bytes()) {
		t.Fatal("pinned output differs from historical path output")
	}
	if reader.starts < 4 || currentReader.starts < 4 {
		t.Fatalf("reads from start: predecessor=%d current=%d, expected multiple passes", reader.starts, currentReader.starts)
	}
}

func TestWriteChanges_PinnedCurrentInvalidInputs(t *testing.T) {
	c := newChangesCase(t)
	in := c.inputs()
	data, err := os.ReadFile(in.current)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, path string
		size       int64
	}{
		{"conflicting path", in.current, int64(len(data))},
		{"negative size", "", -1},
		{"truncated", "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := ChangeInputs{Current: tc.path, CurrentReader: bytes.NewReader(data), CurrentSize: tc.size, Predecessor: in.predecessor, Members: in.Members, Bindings: in.bindings}
			if err := WriteChanges(io.Discard, api); err == nil {
				t.Fatal("accepted invalid pinned current input")
			}
		})
	}
}

func TestWriteChanges_PinnedPredecessorInvalidInputs(t *testing.T) {
	c := newChangesCase(t)
	in := c.inputs()
	data, err := os.ReadFile(in.predecessor)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, path string
		size       int64
	}{
		{"conflicting path", in.predecessor, int64(len(data))},
		{"negative size", "", -1},
		{"truncated", "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := ChangeInputs{Current: in.current, Predecessor: tc.path, PredecessorReader: bytes.NewReader(data), PredecessorSize: tc.size, Members: in.Members, Bindings: in.bindings}
			if err := WriteChanges(io.Discard, api); err == nil {
				t.Fatal("accepted invalid pinned input")
			}
		})
	}
}
