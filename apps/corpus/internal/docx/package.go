package docx

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"strings"
)

const (
	maxMembers           = 4096
	maxPackageBytes      = 50_000_000
	packageRelationships = "http://schemas.openxmlformats.org/package/2006/relationships"
	contentTypesNS       = "http://schemas.openxmlformats.org/package/2006/content-types"
	officeRelationship   = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument"
	wordNamespace        = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	mainContentType      = "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"
)

type packageReader struct {
	ctx   context.Context
	files map[string]*zip.File
	total int64
}

type relationship struct {
	Type       string `xml:"Type,attr"`
	Target     string `xml:"Target,attr"`
	TargetMode string `xml:"TargetMode,attr"`
}

type relationships struct {
	XMLName xml.Name       `xml:"http://schemas.openxmlformats.org/package/2006/relationships Relationships"`
	Items   []relationship `xml:"http://schemas.openxmlformats.org/package/2006/relationships Relationship"`
}

type typeEntry struct {
	PartName    string `xml:"PartName,attr"`
	Extension   string `xml:"Extension,attr"`
	ContentType string `xml:"ContentType,attr"`
}

type contentTypes struct {
	XMLName   xml.Name    `xml:"http://schemas.openxmlformats.org/package/2006/content-types Types"`
	Defaults  []typeEntry `xml:"http://schemas.openxmlformats.org/package/2006/content-types Default"`
	Overrides []typeEntry `xml:"http://schemas.openxmlformats.org/package/2006/content-types Override"`
}

func readPackage(ctx context.Context, r io.ReaderAt, size int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	z, err := zip.NewReader(r, size)
	if err != nil {
		return nil, fmt.Errorf("open package: %w", err)
	}
	if len(z.File) > maxMembers {
		return nil, fmt.Errorf("too many package members")
	}
	p := packageReader{ctx: ctx, files: make(map[string]*zip.File, len(z.File))}
	for _, f := range z.File {
		name := f.Name
		if strings.HasSuffix(name, "/") && f.FileInfo().IsDir() {
			name = strings.TrimSuffix(name, "/")
		}
		if !canonicalName(name) || f.Flags&1 != 0 {
			return nil, fmt.Errorf("invalid package member %q", f.Name)
		}
		if _, ok := p.files[f.Name]; ok {
			return nil, fmt.Errorf("duplicate package member %q", f.Name)
		}
		p.files[f.Name] = f
	}
	typesBytes, err := p.read("[Content_Types].xml", true)
	if err != nil {
		return nil, err
	}
	var types contentTypes
	if err = decodeXML(typesBytes, &types); err != nil {
		return nil, fmt.Errorf("content types: %w", err)
	}
	relBytes, err := p.read("_rels/.rels", true)
	if err != nil {
		return nil, err
	}
	var rels relationships
	if err = decodeXML(relBytes, &rels); err != nil {
		return nil, fmt.Errorf("package relationships: %w", err)
	}
	main := ""
	for _, rel := range rels.Items {
		if rel.Type != officeRelationship {
			continue
		}
		if main != "" || rel.TargetMode != "" && rel.TargetMode != "Internal" || !canonicalName(rel.Target) {
			return nil, fmt.Errorf("invalid main document relationship")
		}
		main = rel.Target
	}
	if main == "" {
		return nil, fmt.Errorf("missing main document relationship")
	}
	if err = validateContentTypes(types, main); err != nil {
		return nil, err
	}
	body, err := p.read(main, true)
	if err != nil {
		return nil, err
	}
	decoder := xml.NewDecoder(bytes.NewReader(body))
	for {
		var token xml.Token
		token, err = decoder.Token()
		if err != nil {
			return nil, fmt.Errorf("main document: %w", err)
		}
		if start, ok := token.(xml.StartElement); ok {
			if start.Name.Space != wordNamespace || start.Name.Local != "document" {
				return nil, fmt.Errorf("unsupported main document")
			}
			break
		}
	}
	relPath := path.Join(path.Dir(main), "_rels", path.Base(main)+".rels")
	partRels, err := p.read(relPath, false)
	if err != nil {
		return nil, err
	}
	if partRels != nil {
		var parsed relationships
		if err = decodeXML(partRels, &parsed); err != nil {
			return nil, fmt.Errorf("document relationships: %w", err)
		}
	}
	return body, nil
}

func canonicalName(name string) bool {
	return name != "" && name != "." && !strings.HasPrefix(name, "/") && !strings.ContainsAny(name, "\\%?#\x00") && path.Clean(name) == name && name != ".." && !strings.HasPrefix(name, "../") && !strings.HasSuffix(name, "/")
}

func (p *packageReader) read(name string, required bool) (data []byte, err error) {
	f, ok := p.files[name]
	if !ok {
		if required {
			return nil, fmt.Errorf("missing package member %q", name)
		}
		return nil, nil
	}
	if err = p.ctx.Err(); err != nil {
		return nil, err
	}
	r, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("open %q: %w", name, err)
	}
	defer func() {
		if cerr := r.Close(); cerr != nil && err == nil {
			data, err = nil, fmt.Errorf("close %q: %w", name, cerr)
		}
	}()
	var out bytes.Buffer
	buf := make([]byte, 32*1024)
	for {
		if err = p.ctx.Err(); err != nil {
			return nil, err
		}
		var n int
		n, err = r.Read(buf)
		p.total += int64(n)
		if p.total > maxPackageBytes {
			return nil, fmt.Errorf("package decompressed size exceeds limit")
		}
		_, _ = out.Write(buf[:n])
		if err == io.EOF {
			return out.Bytes(), nil
		}
		if err != nil {
			return nil, fmt.Errorf("read %q: %w", name, err)
		}
	}
}

func decodeXML(data []byte, out any) error {
	d := xml.NewDecoder(bytes.NewReader(data))
	if err := d.Decode(out); err != nil {
		return err
	}
	for {
		token, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if text, ok := token.(xml.CharData); !ok || strings.TrimSpace(string(text)) != "" {
			return fmt.Errorf("trailing XML content")
		}
	}
}

func validateContentTypes(types contentTypes, main string) error {
	overrides := make(map[string]string)
	defaults := make(map[string]string)
	for _, entry := range append(types.Defaults, types.Overrides...) {
		if strings.Contains(strings.ToLower(entry.ContentType), "macroenabled") || strings.Contains(strings.ToLower(entry.ContentType), "vba") {
			return fmt.Errorf("macro-enabled package")
		}
	}
	for _, entry := range types.Defaults {
		key := strings.ToLower(entry.Extension)
		if key == "" || entry.ContentType == "" {
			return fmt.Errorf("invalid default content type")
		}
		if _, ok := defaults[key]; ok {
			return fmt.Errorf("duplicate default content type")
		}
		defaults[key] = entry.ContentType
	}
	for _, entry := range types.Overrides {
		if !strings.HasPrefix(entry.PartName, "/") || !canonicalName(strings.TrimPrefix(entry.PartName, "/")) || entry.ContentType == "" {
			return fmt.Errorf("invalid override content type")
		}
		if _, ok := overrides[entry.PartName]; ok {
			return fmt.Errorf("duplicate override content type")
		}
		overrides[entry.PartName] = entry.ContentType
	}
	typ, ok := overrides["/"+main]
	if !ok {
		typ = defaults[strings.ToLower(strings.TrimPrefix(path.Ext(main), "."))]
	}
	if typ != mainContentType {
		return fmt.Errorf("unsupported main document content type")
	}
	return nil
}
