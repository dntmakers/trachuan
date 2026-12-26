package parse

import "strings"

type cisBodyWriter struct {
	text   strings.Builder
	line   int
	blocks []TextBlock
}

func newCISBodyWriter() *cisBodyWriter { return &cisBodyWriter{blocks: []TextBlock{}} }

func (w *cisBodyWriter) write(text string) {
	w.text.WriteString(text)
	w.line += strings.Count(text, "\n")
}

func (w *cisBodyWriter) block(format, text string, opens bool) {
	first := w.line
	w.write(text)
	if last := len(w.blocks) - 1; !opens && last >= 0 && w.blocks[last].Format == format {
		w.blocks[last].Last = w.line
		return
	}
	w.blocks = append(w.blocks, TextBlock{Format: format, First: first, Last: w.line})
}

func (w *cisBodyWriter) label(text string) {
	if w.text.Len() > 0 {
		w.write("\n\n")
	}
	w.block(BlockLabel, text, true)
	w.write("\n")
}

func (l cisLine) blockFormat() string {
	switch l.kind {
	case cisLiteral:
		return BlockLiteral
	case cisTableRow, cisMappingRow:
		return BlockTable
	default:
		return BlockText
	}
}

func (l cisLine) opensTable(prev cisLine) bool {
	return l.role == cisHeader && (l.kind == cisTableRow || prev.role != cisHeader)
}
