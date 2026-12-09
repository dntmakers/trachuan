//go:build integration

package retrieval

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestLoadWarnings_RelationOrder(t *testing.T) {
	db, _, _ := fixture(t)
	ctx := context.Background()
	_, err := db.Exec(ctx, `INSERT INTO relation (id,target_document_id,target_provision_id,source_key,target_key,source_number,target_number,kind,raw_code,raw_label,target_node_id,evidence,method,artifact_sha256,ordinal) VALUES
 (1,1,11,'vn:z','vn:1','n','n','suspends','','','p11','','text_rule/1',repeat('a',64),1),
 (2,1,11,'vn:a','vn:1','n','n','cites','','','p11','','text_rule/1',repeat('a',64),2),
 (3,1,11,'vn:b','vn:1','n','n','repeals','','','p11','','text_rule/1',repeat('a',64),3),
 (4,1,11,'vn:a','vn:1','n','n','repeals','','','p11','','text_rule/1',repeat('a',64),4)`)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	sets, err := loadWarnings(ctx, tx, []int64{11})
	if err != nil {
		t.Fatal(err)
	}
	got := sets[11]
	if got.omitted != 0 || len(got.warnings) != 3 || got.warnings[0].Key != "vn:a" || got.warnings[1].Key != "vn:b" || got.warnings[2].Kind != "suspends" {
		t.Fatalf("warnings: %+v", got)
	}
}

func TestLoadWarnings_StableOrderKeys(t *testing.T) {
	db, _, _ := fixture(t)
	ctx := context.Background()
	rows := []struct {
		key          string
		targetKey    any
		number, kind string
		method       string
		digit        string
		ordinal      int
		rebuiltDigit string
	}{
		{"vn:S", "vn:1", "S3", "suspends", "text_rule/1", "0", 3, "f"},
		{"vn:b", "vn:1", "B5", "amends_supplements", "text_rule/1", "f", 5, "0"},
		{"vn:Z", nil, "Z3", "repeals", "text_rule/1", "f", 3, "0"},
		{"vn:Z", "vn:1", "Z9", "repeals", "reviewed", "f", 9, "0"},
		{"vn:Z", "vn:1", "Z2", "repeals", "text_rule/1", "3", 2, "c"},
		{"vn:Z", "vn:1", "Z10", "repeals", "text_rule/1,vbpl_diagram", "1", 10, "e"},
		{"vn:Z", "vn:1", "Z10", "repeals", "text_rule/1", "2", 11, "d"},
		{"vn:a", "vn:1", "A1", "repeals", "reviewed,vbpl_diagram", "0", 1, "f"},
		{"vn:a", "vn:1", "R4", "replaces", "text_rule/1", "0", 4, "f"},
		{"vn:S", "vn:1", "S0", "suspends", "text_rule/1", "f", 0, "0"},
		{"vn:S", "vn:1", "S1", "suspends", "text_rule/1", "e", 1, "1"},
		{"vn:S", "vn:1", "S2", "suspends", "text_rule/1", "1", 2, "e"},
	}
	insert := func(firstID, step int, rebuilt bool) {
		for i, r := range rows {
			digit := r.digit
			if rebuilt {
				digit = r.rebuiltDigit
			}
			_, err := db.Exec(ctx, `INSERT INTO relation(id,target_document_id,target_provision_id,source_key,target_key,source_number,target_number,kind,raw_code,raw_label,target_node_id,evidence,method,artifact_sha256,ordinal) VALUES($1,1,11,$2,$3,$4,'n',$5,'','','p11','',$6,$7,$8)`, firstID+step*i, r.key, r.targetKey, r.number, r.kind, r.method, strings.Repeat(digit, 64), r.ordinal)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	load := func() map[int64]warningSet {
		tx, err := db.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		sets, err := loadWarnings(ctx, tx, []int64{12, 11})
		if err != nil {
			t.Fatal(err)
		}
		return sets
	}
	want := []string{"amends_supplements vn:b B5", "repeals vn:Z Z3", "repeals vn:Z Z9", "repeals vn:Z Z2", "repeals vn:Z Z10", "repeals vn:Z Z10", "repeals vn:a A1", "replaces vn:a R4", "suspends vn:S S0", "suspends vn:S S1"}
	insert(1, 1, false)
	first := load()
	for _, id := range []int64{11, 12} {
		var got []string
		for _, w := range first[id].warnings {
			got = append(got, w.Kind+" "+w.Key+" "+w.Number)
		}
		if !reflect.DeepEqual(got, want) || first[id].omitted != 2 {
			t.Fatalf("unit %d warnings = %q omitted %d, want %q omitted 2", id, got, first[id].omitted, want)
		}
	}
	again := load()
	if _, err := db.Exec(ctx, `DELETE FROM relation`); err != nil {
		t.Fatal(err)
	}
	insert(500, -1, true)
	if rebuilt := load(); !reflect.DeepEqual(first, again) || !reflect.DeepEqual(first, rebuilt) {
		t.Fatalf("warnings changed: %+v / %+v / %+v", first, again, rebuilt)
	}
}

func TestWarnings_AttachmentAndRecovery(t *testing.T) {
	db, engine, _ := fixture(t)
	ctx := context.Background()
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for i := 0; i < 25; i++ {
		target, named := 11, "p11"
		if i%2 == 0 {
			target, named = 12, "p12"
		}
		_, err = tx.Exec(ctx, `INSERT INTO relation(id,source_document_id,target_document_id,source_provision_id,target_provision_id,source_key,target_key,source_number,target_number,kind,raw_code,raw_label,target_node_id,evidence,method,artifact_sha256,ordinal) VALUES($1::bigint,2,1,21,$2,'vn:2','vn:1','n','n','repeals','','',$3,$4,'text_rule/1',$5,($1::bigint)::integer)`, i+1, target, named, fmt.Sprintf("evidence-%d", i), strings.Repeat("a", 64))
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO relation(id,source_document_id,target_document_id,source_key,target_key,source_number,target_number,kind,raw_code,raw_label,target_provision_id,target_node_id,evidence,method,artifact_sha256,ordinal) VALUES(26,2,1,'vn:2','vn:1','n','n','suspends','','',11,'p11/missing','inexact','text_rule/1',$1,26)`, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	bounded, err := loadWarnings(ctx, tx, []int64{11, 12, 13})
	if err != nil {
		t.Fatal(err)
	}
	article, omitted := bounded[11].warnings, bounded[11].omitted
	if len(article) != 10 || omitted != 16 || article[0].Target != "vn:1#p12" || article[0].Citation != "p11, p12" {
		t.Fatalf("article warnings %+v omitted %d", article, omitted)
	}
	hit := presentationHit("vn:1", "p11")
	hit.Warnings = article
	presented := present(Response{Hits: []Hit{hit}}, nil, DetailCompact).Hits[0]
	if presented.Warnings[0].Target != "vn:1#p12" || presented.Warnings[0].Citation != "p11, p12" {
		t.Fatalf("article hit warnings %+v", presented.Warnings)
	}
	clause, omitted := bounded[12].warnings, bounded[12].omitted
	if len(clause) != 10 || omitted != 15 {
		t.Fatalf("clause warnings %+v omitted %d", clause, omitted)
	}
	point, omitted := bounded[13].warnings, bounded[13].omitted
	if len(point) != 10 || omitted != 15 {
		t.Fatalf("point warnings %+v omitted %d", point, omitted)
	}
	nodes, err := readNodes(ctx, tx, 1, "vn:1")
	if err != nil {
		t.Fatal(err)
	}
	units := []Unit{{Kind: "provision", Anchor: "p12"}}
	if err = attachReadWarnings(ctx, tx, nodes, units); err != nil {
		t.Fatal(err)
	}
	if len(units[0].Warnings) != 10 || units[0].WarningsOmitted != 15 {
		t.Fatalf("read unit %+v", units[0])
	}
	var all []Unit
	for offset := 0; ; {
		seq, readErr := readRelations(ctx, tx, "vn:1", []int64{12, 13}, []int64{11, 12}, true, offset, 1000)
		if readErr != nil {
			t.Fatal(readErr)
		}
		all = append(all, seq.units...)
		if !seq.more {
			break
		}
		offset += len(seq.units)
	}
	if len(all) != 25 {
		t.Fatalf("recovered %d relations, want 25", len(all))
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	result := readItems(t, engine, ReadItem{Handle: "vn:1#p12"}, ReadItem{Handle: "vn:1#p12", Relations: true})
	found := false
	for _, unit := range result.Items[0].Units {
		if unit.Anchor == "p12" {
			found = true
			if len(unit.Warnings) != 10 || unit.WarningsOmitted != 15 {
				t.Fatalf("read unit: %+v", unit)
			}
		}
	}
	if !found {
		t.Fatal("missing clause unit")
	}
	count, next := len(result.Items[1].Units), result.Items[1].Next
	for next != "" {
		page := readItems(t, engine, ReadItem{Next: next})
		count += len(page.Items[0].Units)
		next = page.Items[0].Next
	}
	if count != 25 {
		t.Fatalf("recovered %d paged relations, want 25", count)
	}
}
