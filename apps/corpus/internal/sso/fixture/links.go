package fixture

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/url"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
	"golang.org/x/net/html"
)

func collectLinks(links map[string]bool, raw, contentType string, body []byte) {
	media, _, err := mime.ParseMediaType(contentType)
	if err != nil || (!strings.EqualFold(media, "text/html") && !strings.EqualFold(media, "application/xhtml+xml")) {
		return
	}
	base, err := url.Parse(raw)
	if err != nil {
		return
	}
	z := html.NewTokenizer(bytes.NewReader(body))
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			return
		}
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		token := z.Token()
		if token.Data != "a" {
			continue
		}
		for _, attr := range token.Attr {
			if attr.Key != "href" {
				continue
			}
			ref, e := url.Parse(attr.Val)
			if e != nil {
				continue
			}
			target := base.ResolveReference(ref).String()
			if _, e = transport.Route(target); e == nil {
				links[target] = true
			}
		}
	}
}

func recordedLinks(ctx context.Context, cfg Config, links map[string]bool) error {
	if !cfg.Resume || len(cfg.Extra) == 0 || len(cfg.Recorded) == 0 {
		return nil
	}
	reader, ok := cfg.Manifest.(io.ReadSeeker)
	if !ok {
		return nil
	}
	objects, ok := cfg.Objects.(interface {
		Read(context.Context, sgcache.Ref) ([]byte, error)
	})
	if !ok {
		return nil
	}
	if _, err := reader.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("seek manifest: %w", err)
	}
	defer func() { _, _ = reader.Seek(0, io.SeekEnd) }()
	latest := map[int]manifestLine{}
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 4096), 131072)
	for scanner.Scan() {
		var line manifestLine
		if err := json.Unmarshal(scanner.Bytes(), &line); err != nil {
			return fmt.Errorf("decode manifest: %w", err)
		}
		latest[line.Fixture] = line
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("scan manifest: %w", err)
	}
	for n, line := range latest {
		if !cfg.Recorded[n].Done || (line.Outcome != "recorded" && line.Outcome != "missing") || line.SHA256 == "" {
			continue
		}
		body, err := objects.Read(ctx, sgcache.Ref{SHA256: line.SHA256, Size: line.Size})
		if err != nil {
			return fmt.Errorf("read recorded object: %w", err)
		}
		collectLinks(links, line.URL, line.Headers["content-type"], body)
	}
	return nil
}
