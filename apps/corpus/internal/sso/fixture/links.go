package fixture

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/sanitize"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
	"golang.org/x/net/html"
)

func collectLinks(links map[string]bool, raw, contentType string, body []byte) {
	media, _, err := mime.ParseMediaType(contentType)
	if err != nil || !strings.EqualFold(media, "text/html") {
		return
	}
	if _, err := transport.Route(raw); err != nil {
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
			target := attr.Val
			if strings.HasPrefix(target, "/") && !strings.HasPrefix(target, "//") {
				target = "https://" + transport.Host + target
			}
			if _, e := transport.Route(target); e == nil {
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
	scanner.Buffer(make([]byte, 4096), manifestLineLimit+1)
	count, total := 0, 0
	for scanner.Scan() {
		count++
		total += len(scanner.Bytes()) + 1
		if count > manifestLineCount || len(scanner.Bytes())+1 > manifestLineLimit || total > manifestTotalLimit {
			return errors.New("manifest too large")
		}
		var line manifestLine
		if err := json.Unmarshal(scanner.Bytes(), &line); err != nil {
			return fmt.Errorf("decode manifest: %w", err)
		}
		latest[line.Fixture] = line
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("scan manifest: %w", err)
	}
	firstPending := len(Candidates()) + 1
	for firstPending <= len(Candidates())+len(cfg.Extra) && (cfg.Recorded[firstPending].Done || cfg.Recorded[firstPending].Attempts >= 2) {
		firstPending++
	}
	urls := append(Candidates(), cfg.Extra...)
	for n, line := range latest {
		if n < 1 || n > len(urls) || line.URL != urls[n-1] || n >= firstPending || !cfg.Recorded[n].Done || line.Outcome != "recorded" || line.Status != 200 || line.SHA256 == "" {
			continue
		}
		route, routeErr := transport.Route(line.URL)
		if routeErr != nil || route == ledger.RouteFragment || route != line.Route {
			continue
		}
		if line.MediaType != "text/html" {
			continue
		}
		body, err := objects.Read(ctx, sgcache.Ref{SHA256: line.SHA256, Size: line.Size})
		if err != nil {
			return fmt.Errorf("read recorded object: %w", err)
		}
		if !bytes.Contains(body, []byte("Singapore Statutes Online")) {
			continue
		}
		clean, _, err := sanitize.Page(line.MediaType, body)
		if err != nil || !bytes.Equal(clean, body) {
			return errors.New("invalid recorded page")
		}
		collectLinks(links, line.URL, line.MediaType, body)
	}
	return nil
}
