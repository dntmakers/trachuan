package parse

import (
	"errors"
	"slices"
	"testing"
)

func cisWrittenText(write func(*cisBodyWriter) error) (string, error) {
	w := newCISBodyWriter()
	if err := write(w); err != nil {
		return "", err
	}
	body := w.text.String()
	if w.blocks == nil || ValidateTextBlocks(body, w.blocks) != nil {
		return "", errors.New("written blocks do not fit the body")
	}
	return body, nil
}

func (f cisText) text(lines []cisLine, m cisMain) (string, error) { return f.render(lines, m, false) }

func (f cisText) render(lines []cisLine, m cisMain, mapping bool) (string, error) {
	return cisWrittenText(func(w *cisBodyWriter) error { return f.write(w, lines, m, mapping) })
}

func (f cisText) fields(h cisBodyHeading, m cisMain, omission bool) (string, error) {
	return cisWrittenText(func(w *cisBodyWriter) error { return f.writeFields(w, h, m, omission) })
}

func cisWithoutBlocks(t *testing.T, nodes []Node) []Node {
	t.Helper()
	out := slices.Clone(nodes)
	for i := range out {
		if err := ValidateTextBlocks(out[i].Body, out[i].BodyBlocks); err != nil {
			t.Fatal(err)
		}
		out[i].BodyBlocks = nil
	}
	return out
}
