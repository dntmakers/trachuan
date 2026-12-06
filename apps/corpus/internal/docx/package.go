package docx

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"hash/crc32"
	"io"
	"path"
	"strings"
)

const (
	maxMembers           = 4096
	maxFileBytes         = 50_000_000
	maxPackageBytes      = 50_000_000
	maxXMLTokens         = 1_000_000
	maxXMLDepth          = 64
	packageRelationships = "http://schemas.openxmlformats.org/package/2006/relationships"
	contentTypesNS       = "http://schemas.openxmlformats.org/package/2006/content-types"
	officeRelationship   = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument"
	wordNamespace        = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	mainContentType      = "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"
)

type packageReader struct {
	ctx    context.Context
	files  map[string]*zip.File
	total  int64
	tokens int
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
	return readPackageWithBudget(ctx, r, size, nil)
}

func readPackageWithBudget(ctx context.Context, r io.ReaderAt, size int64, otherTokens *int) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if size < 0 || size > maxFileBytes {
		return nil, fmt.Errorf("package size exceeds limit")
	}
	archive, err := openDirectory(ctx, r, size)
	if err != nil {
		return nil, err
	}
	z, err := zip.NewReader(archive, archive.Size())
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
	if err = p.decodeXML(typesBytes, &types); err != nil {
		return nil, fmt.Errorf("content types: %w", err)
	}
	relBytes, err := p.read("_rels/.rels", true)
	if err != nil {
		return nil, err
	}
	var rels relationships
	if err = p.decodeXML(relBytes, &rels); err != nil {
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
	var root struct{ XMLName xml.Name }
	beforeBody := p.tokens
	if err = p.decodeXML(body, &root); err != nil {
		return nil, fmt.Errorf("main document: %w", err)
	}
	bodyTokens := p.tokens - beforeBody
	if root.XMLName.Space != wordNamespace || root.XMLName.Local != "document" {
		return nil, fmt.Errorf("unsupported main document")
	}
	relPath := path.Join(path.Dir(main), "_rels", path.Base(main)+".rels")
	partRels, err := p.read(relPath, false)
	if err != nil {
		return nil, err
	}
	var parsed relationships
	if partRels != nil {
		if err = p.decodeXML(partRels, &parsed); err != nil {
			return nil, fmt.Errorf("document relationships: %w", err)
		}
	}
	if otherTokens != nil {
		if err = p.readStyles(main, types, parsed); err != nil {
			return nil, err
		}
		*otherTokens = p.tokens - bodyTokens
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
			if crc32.ChecksumIEEE(out.Bytes()) != f.CRC32 {
				return nil, fmt.Errorf("checksum mismatch in %q", name)
			}
			return out.Bytes(), nil
		}
		if err != nil {
			return nil, fmt.Errorf("read %q: %w", name, err)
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
	typ := effectiveContentType(types, main)
	if typ != mainContentType {
		return fmt.Errorf("unsupported main document content type")
	}
	return nil
}

func effectiveContentType(types contentTypes, name string) string {
	for _, entry := range types.Overrides {
		if entry.PartName == "/"+name {
			return entry.ContentType
		}
	}
	for _, entry := range types.Defaults {
		if strings.EqualFold(entry.Extension, strings.TrimPrefix(path.Ext(name), ".")) {
			return entry.ContentType
		}
	}
	return ""
}
