package docx

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

type Unit struct {
	ID, Anchor, ParentID, Label, Heading, Text, Locator string
	Cells                                               []string
}

func ReadAppendix(ctx context.Context, r io.ReaderAt, size int64, id, title, fileSHA256 string) ([]Unit, error) {
	if !validID(id) || !utf8.ValidString(title) || len(fileSHA256) != 64 {
		return nil, fmt.Errorf("invalid appendix identity")
	}
	digest, err := hex.DecodeString(fileSHA256)
	if err != nil || hex.EncodeToString(digest) != fileSHA256 {
		return nil, fmt.Errorf("invalid appendix digest")
	}
	if size < 0 || size > maxFileBytes {
		return nil, fmt.Errorf("package size exceeds limit")
	}
	h := sha256.New()
	section := io.NewSectionReader(r, 0, size)
	buf := make([]byte, 32768)
	var verified bytes.Buffer
	for {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		n, readErr := section.Read(buf)
		if n > 0 {
			_, _ = h.Write(buf[:n])
			_, _ = verified.Write(buf[:n])
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, fmt.Errorf("hash package: %w", readErr)
		}
		if n == 0 {
			return nil, io.ErrNoProgress
		}
	}
	if int64(verified.Len()) != size {
		return nil, io.ErrUnexpectedEOF
	}
	if hex.EncodeToString(h.Sum(nil)) != fileSHA256 {
		return nil, fmt.Errorf("appendix digest mismatch")
	}
	var otherTokens int
	body, err := readPackageWithBudget(ctx, bytes.NewReader(verified.Bytes()), size, &otherTokens)
	if err != nil {
		return nil, err
	}
	title = normalize(title)
	anchor := "appendix-" + id
	root := Unit{Anchor: anchor, Label: "Phụ lục " + id, Heading: title, Text: title, Locator: "file:" + fileSHA256}
	root.ID = nodeID(root.Anchor, fileSHA256, root.Text)
	state := unitWalker{hash: fileSHA256, root: root, units: []Unit{root}}
	if err = walkDocument(ctx, body, otherTokens, state.accept); err != nil {
		return nil, err
	}
	return state.units, nil
}

func validID(id string) bool {
	if id == "" || id == "body" || id[0] == '-' || id[len(id)-1] == '-' {
		return false
	}
	for i, c := range id {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && (c != '-' || i == 0 || id[i-1] == '-') {
			return false
		}
	}
	return true
}

func normalize(s string) string {
	return strings.Join(strings.FieldsFunc(norm.NFC.String(s), unicode.IsSpace), " ")
}

type unitWalker struct {
	hash              string
	root              Unit
	units             []Unit
	stack             []string
	block, table, row int
	text              strings.Builder
	paragraphs, cells []string
}

func (w *unitWalker) accept(token xml.Token) error {
	switch t := token.(type) {
	case xml.StartElement:
		parent := ""
		if len(w.stack) > 0 {
			parent = w.stack[len(w.stack)-1]
		}
		switch t.Name.Local {
		case "p":
			w.text.Reset()
			if parent == "body" {
				w.block++
			}
		case "tbl":
			w.block++
			w.table++
			w.row = 0
		case "tr":
			w.row++
			w.cells = nil
		case "tc":
			w.paragraphs = nil
		case "tab":
			w.text.WriteByte('\t')
		case "br":
			w.text.WriteByte('\n')
		}
		w.stack = append(w.stack, t.Name.Local)
	case xml.CharData:
		if len(w.stack) > 0 && w.stack[len(w.stack)-1] == "t" {
			w.text.Write([]byte(t))
		}
	case xml.EndElement:
		name := t.Name.Local
		w.stack = w.stack[:len(w.stack)-1]
		parent := ""
		if len(w.stack) > 0 {
			parent = w.stack[len(w.stack)-1]
		}
		switch name {
		case "p":
			text := normalize(w.text.String())
			if parent == "tc" {
				w.paragraphs = append(w.paragraphs, text)
			} else if text != "" {
				w.add(fmt.Sprintf("%s/doan-%d", w.root.Anchor, w.block), fmt.Sprintf("Đoạn %d", w.block), text, fmt.Sprintf("file:%s:block:%d", w.hash, w.block), nil)
			}
		case "tc":
			w.cells = append(w.cells, strings.Join(w.paragraphs, "\n"))
		case "tr":
			nonempty := false
			for _, cell := range w.cells {
				if strings.TrimSpace(cell) != "" {
					nonempty = true
					break
				}
			}
			if nonempty {
				w.add(fmt.Sprintf("%s/bang-%d/hang-%d", w.root.Anchor, w.table, w.row), fmt.Sprintf("Bảng %d, hàng %d", w.table, w.row), strings.Join(w.cells, " | "), fmt.Sprintf("file:%s:table:%d:row:%d", w.hash, w.table, w.row), w.cells)
			}
		}
	}
	return nil
}

func (w *unitWalker) add(anchor, label, text, locator string, cells []string) {
	w.units = append(w.units, Unit{ID: nodeID(anchor, w.hash, text), Anchor: anchor, ParentID: w.root.ID, Label: label, Text: text, Locator: locator, Cells: cells})
}
