package docx

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"strings"
	"testing"
)

func document(body string) []byte {
	return []byte(`<w:document xmlns:w="` + wordNamespace + `"><w:body>` + body + `</w:body></w:document>`)
}

func TestDocumentProfile(t *testing.T) {
	cases := []struct {
		name, body string
		valid      bool
	}{
		{"hyperlink", `<w:p><w:hyperlink><w:r><w:t>visible</w:t></w:r></w:hyperlink></w:p>`, true},
		{"table", `<w:tbl><w:tr><w:tc><w:p/></w:tc></w:tr></w:tbl>`, true},
		{"tracked change", `<w:p><w:ins><w:r><w:t>x</w:t></w:r></w:ins></w:p>`, false},
		{"alternate", `<w:p><x:AlternateContent xmlns:x="urn:mc"/></w:p>`, false},
		{"nested table", `<w:tbl><w:tr><w:tc><w:tbl/></w:tc></w:tr></w:tbl>`, false},
		{"merged cell", `<w:tbl><w:tr><w:tc><w:tcPr><w:gridSpan w:val="2"/></w:tcPr></w:tc></w:tr></w:tbl>`, false},
		{"field", `<w:p><w:r><w:fldChar/></w:r></w:p>`, false},
		{"paragraph style", `<w:p><w:pPr><w:pStyle w:val="Normal"/></w:pPr></w:p>`, true},
		{"character style", `<w:p><w:r><w:rPr><w:rStyle w:val="Normal"/></w:rPr></w:r></w:p>`, true},
		{"table style", `<w:tbl><w:tblPr><w:tblStyle w:val="Normal"/></w:tblPr></w:tbl>`, true},
		{"numbering", `<w:p><w:pPr><w:numPr/></w:pPr></w:p>`, false},
		{"page break", `<w:p><w:r><w:br w:type="page"/></w:r></w:p>`, false},
		{"unknown text", `<w:p><w:r><w:unknown>text</w:unknown></w:r></w:p>`, false},
		{"instruction", `<?other x?>`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var visible string
			err := walkDocument(context.Background(), document(tc.body), 0, func(token xml.Token) error {
				if text, ok := token.(xml.CharData); ok {
					visible += string(text)
				}
				return nil
			})
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v err=%v", tc.valid, err)
			}
			if tc.name == "hyperlink" && visible != "visible" {
				t.Fatalf("visible=%q", visible)
			}
		})
	}
}

func TestDocumentLimits(t *testing.T) {
	if err := walkDocument(context.Background(), document(strings.Repeat(`<w:p/>`, 50001)), 0, nil); err == nil {
		t.Fatal("accepted too many units")
	}
	if err := walkDocument(context.Background(), document(`<w:p/>`), maxXMLTokens-1, nil); err == nil {
		t.Fatal("accepted token overflow")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := walkDocument(ctx, document(""), 0, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}

func TestPackageCarriesOtherTokens(t *testing.T) {
	b := makeZIP(t, validMembers())
	var otherTokens int
	body, err := readPackageWithBudget(context.Background(), bytes.NewReader(b), int64(len(b)), &otherTokens)
	if err != nil || otherTokens == 0 {
		t.Fatalf("tokens=%d err=%v", otherTokens, err)
	}
	if err = walkDocument(context.Background(), body, otherTokens, nil); err != nil {
		t.Fatal(err)
	}
}

func TestPackageAndWalkerShareTokens(t *testing.T) {
	m := validMembers()
	m[0].text = strings.Replace(m[0].text, `</Types>`, strings.Repeat(`<!--x-->`, 499995)+`</Types>`, 1)
	m[2].text = string(document(strings.Repeat(`<w:p/>`, 300000)))
	b := makeZIP(t, m)
	_, err := readPackageWithBudget(context.Background(), bytes.NewReader(b), int64(len(b)), new(int))
	if err == nil || !strings.Contains(err.Error(), "token count") {
		t.Fatalf("expected shared token limit, got %v", err)
	}
}
