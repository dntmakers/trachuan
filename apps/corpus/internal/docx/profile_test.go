package docx

import (
	"context"
	"testing"
)

func TestProfileRejectsHiddenText(t *testing.T) {
	data := []byte(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:rPr><w:vanish/></w:rPr><w:t>hidden</w:t></w:r></w:p></w:body></w:document>`)
	if err := walkDocument(context.Background(), data, 0, nil); err == nil {
		t.Fatal("accepted hidden text")
	}
}
