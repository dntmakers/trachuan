package docx

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func styledPackage(t *testing.T, styles, body string) []byte {
	t.Helper()
	m := validMembers()
	m[0].text = strings.Replace(m[0].text, `</Types>`, `<Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/></Types>`, 1)
	m[2].text = string(document(body))
	m = append(m, member{"word/_rels/document.xml.rels", `<Relationships xmlns="` + packageRelationships + `"><Relationship Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`}, member{"word/styles.xml", styles})
	return makeZIP(t, m)
}

func TestStylesProfile(t *testing.T) {
	cases := []struct {
		name, contents string
		valid          bool
	}{
		{"harmless", `<w:docDefaults><w:rPrDefault><w:rPr><w:rFonts/><w:sz w:val="24"/><w:b/></w:rPr></w:rPrDefault></w:docDefaults><w:style><w:basedOn w:val="base"/><w:pPr><w:spacing/></w:pPr></w:style>`, true},
		{"ancestor hidden", `<w:style w:styleId="base"><w:rPr><w:vanish/></w:rPr></w:style><w:style><w:basedOn w:val="base"/></w:style>`, false},
		{"paragraph numbering", `<w:style><w:pPr><w:numPr/></w:pPr></w:style>`, false},
		{"default hidden", `<w:docDefaults><w:rPrDefault><w:rPr><w:vanish/></w:rPr></w:rPrDefault></w:docDefaults>`, false},
		{"table conditional hidden", `<w:style><w:tblStylePr><w:rPr><w:webHidden/></w:rPr></w:tblStylePr></w:style>`, false},
		{"spec hidden", `<w:style><w:rPr><w:specVanish/></w:rPr></w:style>`, false},
		{"unknown run property", `<w:style><w:rPr><w:unknown/></w:rPr></w:style>`, false},
		{"unknown paragraph property", `<w:style><w:pPr><w:unknown/></w:pPr></w:style>`, false},
		{"instruction", `<?bad x?>`, false},
		{"doctype", `<!DOCTYPE x>`, false},
		{"malformed", `<w:style>`, false},
	}
	body := `<w:p><w:pPr><w:pStyle w:val="a"/></w:pPr><w:r><w:rPr><w:rStyle w:val="b"/></w:rPr><w:t>x</w:t></w:r></w:p><w:tbl><w:tblPr><w:tblStyle w:val="c"/></w:tblPr></w:tbl>`
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			styles := `<w:styles xmlns:w="` + wordNamespace + `">` + tc.contents + `</w:styles>`
			b := styledPackage(t, styles, body)
			var n int
			data, err := readPackageWithBudget(context.Background(), bytes.NewReader(b), int64(len(b)), &n)
			if err == nil {
				err = walkDocument(context.Background(), data, n, nil)
			}
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v err=%v", tc.valid, err)
			}
		})
	}
}

func TestStylesRejectUnsupportedVariant(t *testing.T) {
	m := validMembers()
	m[0].text = strings.Replace(m[0].text, `</Types>`, `<Override PartName="/word/styles.xml" ContentType="`+stylesContentType+`"/></Types>`, 1)
	m = append(m, member{"word/_rels/document.xml.rels", `<Relationships xmlns="` + packageRelationships + `"><Relationship Type="` + stylesRelationship + `" Target="styles.xml"/><Relationship Type="http://schemas.microsoft.com/office/2007/relationships/stylesWithEffects" Target="stylesWithEffects.xml"/></Relationships>`}, member{"word/styles.xml", `<w:styles xmlns:w="` + wordNamespace + `"/>`}, member{"word/stylesWithEffects.xml", `<w:styles xmlns:w="` + wordNamespace + `"><w:style><w:rPr><w:vanish/></w:rPr></w:style></w:styles>`})
	b := makeZIP(t, m)
	if _, err := readPackageWithBudget(context.Background(), bytes.NewReader(b), int64(len(b)), new(int)); err == nil {
		t.Fatal("accepted unsupported styles variant")
	}
}

func TestStylesContentTypeOverrideWins(t *testing.T) {
	m := validMembers()
	m[0].text = strings.Replace(m[0].text, `</Types>`, `<Default Extension="xml" ContentType="`+stylesContentType+`"/><Override PartName="/word/styles.xml" ContentType="text/xml"/></Types>`, 1)
	m = append(m, member{"word/_rels/document.xml.rels", `<Relationships xmlns="` + packageRelationships + `"><Relationship Type="` + stylesRelationship + `" Target="styles.xml"/></Relationships>`}, member{"word/styles.xml", `<w:styles xmlns:w="` + wordNamespace + `"/>`})
	b := makeZIP(t, m)
	if _, err := readPackageWithBudget(context.Background(), bytes.NewReader(b), int64(len(b)), new(int)); err == nil {
		t.Fatal("accepted overridden styles content type")
	}
}

func TestStylesSharePackageTokenBudget(t *testing.T) {
	styles := `<w:styles xmlns:w="` + wordNamespace + `">` + strings.Repeat(`<!--x-->`, 499995) + `</w:styles>`
	b := styledPackage(t, styles, strings.Repeat(`<w:p/>`, 300000))
	_, err := readPackageWithBudget(context.Background(), bytes.NewReader(b), int64(len(b)), new(int))
	if err == nil || !strings.Contains(err.Error(), "token count") {
		t.Fatalf("expected shared token limit, got %v", err)
	}
}

func TestPackageWalkerBOM(t *testing.T) {
	m := validMembers()
	m[2].text = string(rune(0xfeff)) + m[2].text
	b := makeZIP(t, m)
	var n int
	body, err := readPackageWithBudget(context.Background(), bytes.NewReader(b), int64(len(b)), &n)
	if err != nil {
		t.Fatal(err)
	}
	if err = walkDocument(context.Background(), body, n, nil); err != nil {
		t.Fatalf("BOM: %v", err)
	}
}
