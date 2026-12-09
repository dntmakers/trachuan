//go:build integration

package webapi

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/server/internal/limits"
	"danny.vn/trachuan/apps/server/internal/mcpapi"
	"danny.vn/trachuan/apps/server/internal/websession"
	"danny.vn/trachuan/internal/retrieval"
)

func readTokenVersion(t *testing.T, token string) (map[string]any, float64) {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err = json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	version, _ := fields["V"].(float64)
	return fields, version
}

func TestReadToken_SameReleaseUpgradeAndRollback(t *testing.T) {
	long := strings.Repeat("á ", 29999) + "á"
	engine := taxonomyIntegrationEngine(t, `UPDATE provision SET text=repeat('á ',29999)||'á' WHERE id=1`,
		`INSERT INTO relation(id,source_document_id,target_document_id,source_key,target_key,source_number,target_number,kind,raw_code,raw_label,evidence,method,artifact_sha256,ordinal)
	 SELECT n,NULL,1,'vn:actor'||lpad(n::text,3,'0'),'vn:1','N','n','repeals','','','','text_rule/1',repeat('b',64),n FROM generate_series(1,45) n`)
	now := time.Date(2099, 11, 10, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	cfg := mcpapi.Config{Resolver: &testResolver{engine: engine}, Limiter: limits.New(clock), Clock: clock}
	sessions := &websession.Manager{Store: sessionStore{now: now}, Clock: clock, PublicURL: "https://example.test"}
	h := &harness{web: New(Config{Tools: cfg, Sessions: sessions})}
	read := func(item string) retrieval.ItemResult {
		t.Helper()
		w := webCall(h, "POST", "/api/v1/read", fmt.Sprintf(`{"country":"vn","release":"20991110_1","items":[%s]}`, item))
		var result retrieval.ReadResult
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Items) != 1 {
			t.Fatalf("read %s: %d %s", item, w.Code, w.Body.String())
		}
		return result.Items[0]
	}
	chain := func(start string) ([]retrieval.Unit, []string) {
		t.Helper()
		page := read(start)
		units := append([]retrieval.Unit(nil), page.Units...)
		var tokens []string
		for page.Next != "" {
			tokens = append(tokens, page.Next)
			page = read(fmt.Sprintf(`{"next":%q}`, page.Next))
			if page.Error != "" {
				t.Fatalf("continuation of %s: %s", start, page.Error)
			}
			units = append(units, page.Units...)
		}
		if !page.Complete {
			t.Fatalf("incomplete chain for %s: %+v", start, page)
		}
		return units, tokens
	}
	for _, tc := range []struct {
		name, start string
		check       func([]retrieval.Unit) error
	}{
		{"long provision", `{"handle":"vn:1#p"}`, func(units []retrieval.Unit) error {
			var text strings.Builder
			for _, unit := range units {
				if unit.Kind == "provision" && unit.Anchor == "p" {
					text.WriteString(unit.Text)
				}
			}
			if text.String() != long {
				return fmt.Errorf("joined text has %d bytes, want %d", text.Len(), len(long))
			}
			return nil
		}},
		{"timeline", `{"handle":"vn:1","timeline":true}`, func(units []retrieval.Unit) error {
			seen := map[string]int{}
			for _, unit := range units {
				if unit.Event != nil && unit.Event.Actor != nil {
					seen[unit.Event.Actor.Key]++
				}
			}
			for n := 1; n <= 45; n++ {
				if key := fmt.Sprintf("vn:actor%03d", n); seen[key] != 1 {
					return fmt.Errorf("%s read %d times", key, seen[key])
				}
			}
			if len(seen) != 45 {
				return fmt.Errorf("%d actors, want 45", len(seen))
			}
			return nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			units, tokens := chain(tc.start)
			if len(tokens) == 0 {
				t.Fatal("chain fits one page")
			}
			if err := tc.check(units); err != nil {
				t.Fatal(err)
			}
			for _, token := range tokens {
				fields, version := readTokenVersion(t, token)
				if version != 2 {
					t.Fatalf("issued token version %v, want 2: %v", version, fields)
				}
				fields["V"] = 1
				old, err := json.Marshal(fields)
				if err != nil {
					t.Fatal(err)
				}
				page := read(fmt.Sprintf(`{"next":%q}`, base64.RawURLEncoding.EncodeToString(old)))
				if page.Error != "invalid_next" || len(page.Units) != 0 || page.Next != "" || page.Complete {
					t.Fatalf("version 1 token after upgrade = %+v", page)
				}
			}
			restarted, _ := chain(tc.start)
			if !reflect.DeepEqual(restarted, units) {
				t.Fatal("restarted chain differs from the first chain")
			}
			if err := tc.check(restarted); err != nil {
				t.Fatal(err)
			}
		})
	}
}
