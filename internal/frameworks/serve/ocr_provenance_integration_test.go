//go:build integration

package serve

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const schemaTwoConversion = `CREATE TABLE mapping_law_basis (
 country text COLLATE "C" PRIMARY KEY CONSTRAINT mapping_law_basis_country_check CHECK (country ~ '^[a-z]{2}$'),
 rel text COLLATE "C" NOT NULL CONSTRAINT mapping_law_basis_rel_check CHECK (rel ~ '^[0-9]{8}(_[0-9]{1,2})?$')
);
 ALTER TABLE source_file DROP CONSTRAINT source_file_text_source_check;
 ALTER TABLE source_file ADD CONSTRAINT source_file_text_source_check CHECK (text_source IN ('structured','pdf_text','ocr','ocr_agent_corrected'));
 ALTER TABLE control_mapping ADD COLUMN kind text COLLATE "C" NOT NULL DEFAULT 'cross_version';
 ALTER TABLE control_mapping ALTER COLUMN kind DROP DEFAULT;
 ALTER TABLE control_mapping ADD COLUMN law_country text COLLATE "C" REFERENCES mapping_law_basis(country);
 ALTER TABLE control_mapping ADD COLUMN law_document_key text COLLATE "C";
 ALTER TABLE control_mapping ADD COLUMN law_anchor text COLLATE "C";
 ALTER TABLE control_mapping ALTER COLUMN to_code DROP NOT NULL, ALTER COLUMN to_version DROP NOT NULL, ALTER COLUMN to_citation DROP NOT NULL;
 ALTER TABLE mapping_evidence ADD COLUMN text_source text CONSTRAINT mapping_evidence_text_source_check CHECK (text_source IN ('ocr','ocr_agent_corrected'));
 ALTER TABLE release DROP CONSTRAINT release_schema_version_check; UPDATE release SET schema_version=2;
 ALTER TABLE release ADD CONSTRAINT release_schema_version_check CHECK (schema_version = 2)`

func setTextSource(t *testing.T, e *Engine, code, version, source string) {
	t.Helper()
	_, err := e.db.Exec(context.Background(), `UPDATE source_file SET text_source=$3 WHERE version_id=(SELECT id FROM framework_version WHERE framework_code=$1 AND version=$2)`, code, version, source)
	require.NoError(t, err)
}

func readAll(t *testing.T, e *Engine, handle string, caller Caller) []ReadUnit {
	t.Helper()
	var units []ReadUnit
	item := ReadItem{Handle: handle}
	for {
		response, err := e.Read(context.Background(), ReadRequest{Items: []ReadItem{item}}, caller)
		require.NoError(t, err)
		require.Len(t, response.Items, 1)
		require.Empty(t, response.Items[0].Error)
		units = append(units, response.Items[0].Units...)
		if response.Items[0].Complete {
			return units
		}
		item = ReadItem{Next: response.Items[0].Next}
	}
}

func requireUnitLabels(t *testing.T, units []ReadUnit, text, evidence string) {
	t.Helper()
	texts, edges := 0, 0
	for _, unit := range units {
		switch unit.Kind {
		case "title_original", "body", "note", "table":
			if unit.Text == "" {
				require.Empty(t, unit.TextSource, unit.Kind)
				continue
			}
			texts++
			require.Equal(t, text, unit.TextSource, unit.Kind)
		case "mapping":
			require.Empty(t, unit.TextSource)
			if unit.Edge.Evidence == "" {
				require.Empty(t, unit.Edge.TextSource)
				continue
			}
			require.Contains(t, []string{evidence, ""}, unit.Edge.TextSource)
			if unit.Edge.TextSource != "" {
				edges++
			}
		default:
			require.Empty(t, unit.TextSource, unit.Kind)
		}
	}
	if text != "" {
		require.NotZero(t, texts)
	}
	if evidence != "" {
		require.NotZero(t, edges)
	}
}

func requireHitLabels(t *testing.T, hits []Hit, want map[string]string) {
	t.Helper()
	require.NotEmpty(t, hits)
	labeled := 0
	for _, hit := range hits {
		version := hit.Handle[:strings.Index(hit.Handle, "#")]
		require.Equal(t, want[version], hit.TextSource, hit.Handle)
		if hit.TextWithheld {
			require.Empty(t, hit.TextSource, hit.Handle)
		}
		if hit.TextSource != "" {
			labeled++
		}
	}
	require.Equal(t, len(want) > 0, labeled > 0)
}

func TestOCRProvenance_LabelsOnlyReadableOCRText(t *testing.T) {
	e, _ := buildOperationsFixture(t, false)
	ctx := context.Background()
	full, reduced := fakeCaller("*"), fakeCaller()
	setTextSource(t, e, "fw-gamma", "1", "ocr")
	setTextSource(t, e, "fw-beta", "1", "pdf_text")

	t.Run("schema 1", func(t *testing.T) {
		search, err := e.Search(ctx, Request{Query: "quartz", Limit: 50}, full)
		require.NoError(t, err)
		requireHitLabels(t, search.Hits, map[string]string{"fw:fw-gamma:1": "ocr"})
		search, err = e.Search(ctx, Request{Query: "quartz", Limit: 50}, reduced)
		require.NoError(t, err)
		requireHitLabels(t, search.Hits, nil)
		lookup, err := e.Search(ctx, Request{Query: "fw-gamma A-1", Limit: 10}, full)
		require.NoError(t, err)
		require.NotNil(t, lookup.Hits[0].Lookup)
		requireHitLabels(t, lookup.Hits, map[string]string{"fw:fw-gamma:1": "ocr"})
		lookup, err = e.Search(ctx, Request{Query: "fw-gamma A-1", Limit: 10}, reduced)
		require.NoError(t, err)
		requireHitLabels(t, lookup.Hits, nil)
		requireUnitLabels(t, readAll(t, e, "fw:fw-gamma:1#A-1", full), "ocr", "")
		requireUnitLabels(t, readAll(t, e, "fw:fw-gamma:1#A-1", reduced), "", "")
		requireUnitLabels(t, readAll(t, e, "fw:fw-beta:1#A-1", full), "", "")
		requireUnitLabels(t, readAll(t, e, "fw:fw-alpha:2#A-1", full), "", "")
	})

	_, err := e.db.Exec(ctx, schemaTwoConversion)
	require.NoError(t, err)
	two, err := Open(ctx, e.db, syntheticQuery{}, Options{CursorKey: e.key})
	require.NoError(t, err)
	setTextSource(t, two, "fw-alpha", "2", "ocr_agent_corrected")
	_, err = two.db.Exec(ctx, `UPDATE mapping_evidence SET text_source='ocr_agent_corrected' WHERE mapping_id=1`)
	require.NoError(t, err)

	t.Run("schema 2", func(t *testing.T) {
		labels := map[string]string{"fw:fw-gamma:1": "ocr", "fw:fw-alpha:2": "ocr_agent_corrected"}
		search, err := two.Search(ctx, Request{Query: "quartz", Limit: 50}, full)
		require.NoError(t, err)
		requireHitLabels(t, search.Hits, labels)
		lookup, err := two.Search(ctx, Request{Query: "fw-alpha A-1", Limit: 10}, full)
		require.NoError(t, err)
		require.Len(t, lookup.Hits, 2)
		require.Equal(t, "ocr_agent_corrected", lookup.Hits[0].TextSource)
		require.Empty(t, lookup.Hits[1].TextSource)
		lookup, err = two.Search(ctx, Request{Query: "fw-alpha A-1", Limit: 10}, reduced)
		require.NoError(t, err)
		requireHitLabels(t, lookup.Hits, nil)
		requireUnitLabels(t, readAll(t, two, "fw:fw-alpha:2#A-1", full), "ocr_agent_corrected", "ocr_agent_corrected")
		requireUnitLabels(t, readAll(t, two, "fw:fw-alpha:2#A-1", reduced), "", "")
		requireUnitLabels(t, readAll(t, two, "fw:fw-alpha:1#A-1", full), "", "")
		for _, tc := range []struct {
			caller Caller
			want   string
		}{{full, "ocr_agent_corrected"}, {reduced, ""}} {
			labeled, cursor := 0, ""
			for {
				mappings, mappingsErr := two.Mappings(ctx, MappingsRequest{Handle: "fw:fw-alpha:2#A-1", Limit: 200, Cursor: cursor}, tc.caller)
				require.NoError(t, mappingsErr)
				for _, edge := range mappings.Edges {
					if edge.Evidence == "" {
						require.Empty(t, edge.TextSource)
						continue
					}
					if edge.TextSource != "" {
						labeled++
					}
					require.Contains(t, []string{tc.want, ""}, edge.TextSource)
				}
				if cursor = mappings.NextCursor; cursor == "" {
					break
				}
			}
			require.Equal(t, map[bool]int{true: 1, false: 0}[tc.want != ""], labeled)
		}
	})
}
