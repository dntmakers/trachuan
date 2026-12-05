package docx

import (
	"context"
	"errors"
	"strings"
	"testing"
)

const xmlDeclaration = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`

func xmlMembers() []member {
	return append(validMembers(), member{"word/_rels/document.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"></Relationships>`})
}

func prefix(p string) func(string) string { return func(s string) string { return p + s } }

func suffix(p string) func(string) string { return func(s string) string { return s + p } }

func beforeRootEnd(insert string) func(string) string {
	return func(s string) string {
		i := strings.LastIndex(s, "</")
		return s[:i] + insert + s[i:]
	}
}

func TestPackageXMLGuard(t *testing.T) {
	nest := func(n int) func(string) string {
		return beforeRootEnd(strings.Repeat("<x>", n) + strings.Repeat("</x>", n))
	}
	tests := []struct {
		name  string
		parts []int
		edit  func(string) string
		valid bool
	}{
		{"leading declarations", []int{0, 1, 2, 3}, prefix(xmlDeclaration + "\r\n"), true},
		{"declaration after byte order mark", []int{0, 1, 2, 3}, prefix("\ufeff" + xmlDeclaration), true},
		{"comment before root", []int{0, 2}, prefix(xmlDeclaration + "<!-- c -->"), true},
		{"doctype in content types", []int{0}, prefix(`<!DOCTYPE Types>`), false},
		{"entity in package relationships", []int{1}, prefix(xmlDeclaration + `<!DOCTYPE Relationships [<!ENTITY e "x">]>`), false},
		{"doctype in main document", []int{2}, prefix(xmlDeclaration + `<!DOCTYPE w:document>`), false},
		{"doctype in document relationships", []int{3}, prefix(`<!DOCTYPE Relationships>`), false},
		{"stylesheet instruction", []int{0}, prefix(xmlDeclaration + `<?xml-stylesheet href="a.xsl"?>`), false},
		{"instruction inside element", []int{1}, beforeRootEnd(`<?pi x?>`), false},
		{"instruction before main root", []int{2}, prefix(`<?mso-application progid="Word.Document"?>`), false},
		{"late declaration", []int{2}, prefix(`<!-- c -->` + xmlDeclaration), false},
		{"repeated declaration", []int{0}, prefix(xmlDeclaration + xmlDeclaration), false},
		{"declaration after text", []int{3}, prefix(" " + xmlDeclaration), false},
		{"depth at limit", []int{1, 2, 3}, nest(maxXMLDepth - 1), true},
		{"depth over limit in package relationships", []int{1}, nest(maxXMLDepth), false},
		{"depth over limit in main document body", []int{2}, nest(maxXMLDepth), false},
		{"depth over limit in document relationships", []int{3}, nest(maxXMLDepth), false},
		{"instruction inside main document body", []int{2}, beforeRootEnd(`<w:p><?pi x?></w:p>`), false},
		{"doctype inside main document body", []int{2}, beforeRootEnd(`<!DOCTYPE w:body>`), false},
		{"unclosed main document", []int{2}, func(s string) string { return strings.TrimSuffix(s, "</w:document>") }, false},
		{"element after main document", []int{2}, suffix("<x/>"), false},
		{"element after content types", []int{0}, suffix("<!-- note --><Types/>"), false},
		{"comments and whitespace after root", []int{0, 1, 2, 3}, suffix("\r\n<!-- note -->\n<!-- more -->\t"), true},
		{"instruction after content types", []int{0}, suffix(`<?pi x?>`), false},
		{"instruction after main document", []int{2}, suffix(`<!-- note --><?pi x?>`), false},
		{"doctype after package relationships", []int{1}, suffix(`<!DOCTYPE Relationships>`), false},
		{"text after document relationships", []int{3}, suffix("x"), false},
		{"non-XML whitespace after main document", []int{2}, suffix(string(rune(0xa0))), false},
		{"text before content types", []int{0}, prefix("x"), false},
		{"text before main document", []int{2}, prefix(xmlDeclaration + "x"), false},
		{"byte order mark and newline before root", []int{0, 1, 2, 3}, prefix(string(rune(0xfeff)) + "\n"), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := xmlMembers()
			for _, i := range tt.parts {
				m[i].text = tt.edit(m[i].text)
			}
			if _, err := admit(context.Background(), makeZIP(t, m)); (err == nil) != tt.valid {
				t.Fatalf("valid=%v, err=%v", tt.valid, err)
			}
		})
	}
}

func TestPackageXMLTokenBudget(t *testing.T) {
	fill := beforeRootEnd(strings.Repeat("<x/>", maxXMLTokens/4+1))
	tests := []struct {
		name  string
		parts []int
		valid bool
	}{
		{"one part below limit", []int{0}, true},
		{"parts together over limit", []int{0, 1}, false},
		{"content types and document relationships over limit", []int{0, 3}, false},
		{"main document body below limit", []int{2}, true},
		{"content types and main document body over limit", []int{0, 2}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := xmlMembers()
			for _, i := range tt.parts {
				m[i].text = fill(m[i].text)
			}
			if _, err := admit(context.Background(), makeZIP(t, m)); (err == nil) != tt.valid {
				t.Fatalf("valid=%v, err=%v", tt.valid, err)
			}
		})
	}
}

func TestPackageXMLCancellation(t *testing.T) {
	for _, part := range []int{0, 2} {
		m := xmlMembers()
		m[part].text = beforeRootEnd(strings.Repeat("<x/>", 10_000))(m[part].text)
		ctx := &countdownContext{Context: context.Background(), left: 1000}
		if _, err := admit(ctx, makeZIP(t, m)); !errors.Is(err, context.Canceled) {
			t.Fatalf("part %q: got %v", m[part].name, err)
		}
	}
}
