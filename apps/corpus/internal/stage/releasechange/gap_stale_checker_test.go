package releasechange

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"danny.vn/trachuan/internal/knowledge"
)

type replayCheckerReader struct {
	documents  map[string]knowledge.Document
	baseline   map[string]bool
	provisions map[int64][]knowledge.Provision
	texts      map[int64]string
}

func (r *replayCheckerReader) Documents(_ context.Context, keys []string) ([]knowledge.Document, error) {
	out := []knowledge.Document{}
	for _, key := range keys {
		if doc, ok := r.documents[key]; ok {
			out = append(out, doc)
		}
	}
	return out, nil
}

func (r *replayCheckerReader) BaselineServed(_ context.Context, keys []string) ([]string, error) {
	out := []string{}
	for _, key := range keys {
		if r.baseline[key] {
			out = append(out, key)
		}
	}
	return out, nil
}

func (*replayCheckerReader) RelationRows(context.Context, []int64) ([]knowledge.RelationRow, error) {
	return nil, nil
}
func (r *replayCheckerReader) Provisions(_ context.Context, id int64) ([]knowledge.Provision, error) {
	return r.provisions[id], nil
}
func (r *replayCheckerReader) ProvisionText(_ context.Context, id int64) (string, error) {
	text, ok := r.texts[id]
	if !ok {
		return "", fmt.Errorf("missing synthetic provision text")
	}
	return text, nil
}

func checkerDependency(value []any) knowledge.ProvisionDepends {
	ancestors := make([]knowledge.Ancestor, 0, len(value[4].([]any)))
	for _, raw := range value[4].([]any) {
		a := raw.([]any)
		ancestors = append(ancestors, knowledge.Ancestor{Anchor: a[0].(string), HeadingSHA256: a[1].(string)})
	}
	return knowledge.ProvisionDepends{NumberNorm: value[0].(string), TextSource: value[1].(string), TextSHA256: value[2].(string), HeadingSHA256: value[3].(string), Ancestors: ancestors}
}

func replayCheckerFixture(t *testing.T, entry, state []any, texts map[string]string) (*replayCheckerReader, knowledge.Claim) {
	t.Helper()
	r := &replayCheckerReader{documents: map[string]knowledge.Document{}, baseline: map[string]bool{}, provisions: map[int64][]knowledge.Provision{}, texts: map[int64]string{}}
	for i, raw := range state[2].([]any) {
		doc := raw.([]any)
		key := doc[0].(string)
		r.baseline[key] = doc[5].(bool)
		if doc[1] == "present" {
			r.documents[key] = knowledge.Document{ID: int64(i + 1), Key: key, NumberNorm: doc[2].(string), TextSource: doc[3].(string), TextComplete: doc[4].(bool)}
		}
	}
	nextID := int64(100)
	lookupText := func(digest any) string {
		t.Helper()
		text, ok := texts[digest.(string)]
		if !ok {
			t.Fatalf("missing synthetic text for digest %v", digest)
		}
		return text
	}
	for _, raw := range state[3].([]any) {
		p := raw.([]any)
		if p[2] != "present" {
			continue
		}
		docID := r.documents[p[0].(string)].ID
		var parent *int64
		for _, ancestorRaw := range p[6].([]any) {
			a := ancestorRaw.([]any)
			nextID++
			id := nextID
			r.provisions[docID] = append(r.provisions[docID], knowledge.Provision{ID: id, ParentID: parent, Anchor: a[0].(string), Heading: lookupText(a[2])})
			if a[3].(bool) {
				nextID++
				r.provisions[docID] = append(r.provisions[docID], knowledge.Provision{ID: nextID, Anchor: a[0].(string) + "~2"})
			}
			parent = &id
		}
		nextID++
		id := nextID
		r.provisions[docID] = append(r.provisions[docID], knowledge.Provision{ID: id, ParentID: parent, Anchor: p[1].(string), Heading: lookupText(p[4])})
		r.texts[id] = lookupText(p[3])
		if p[5].(bool) {
			nextID++
			r.provisions[docID] = append(r.provisions[docID], knowledge.Provision{ID: nextID, Anchor: p[1].(string) + "~2"})
		}
	}
	claim := knowledge.Claim{ID: entry[0].(string), Kind: entry[1].(string), TargetKey: entry[2].(string), ActingKey: entry[4].(string), ActingAnchor: entry[5].(string), RelationKind: entry[6].(string), Quote: entry[7].(string), Contract: int(entry[8].(int64)), ActingDepends: checkerDependency(entry[9].([]any))}
	if claim.Kind == knowledge.KindEffect {
		claim.TargetAnchor = entry[3].(string)
		claim.TargetDepends = checkerDependency(entry[10].([]any))
		claim.TargetNumberNorm = claim.TargetDepends.NumberNorm
	} else {
		claim.TargetNumberNorm = entry[10].([]any)[0].(string)
	}
	return r, claim
}

func TestStaleReasonMatchesKnowledgeChecker(t *testing.T) {
	data, err := os.ReadFile("../../../../../deploy/github/testdata/gap-policy/stale-reason-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Texts map[string]string
		Cases []struct {
			Name           string
			Entry, State   json.RawMessage
			ExpectedReason string `json:"expected_reason"`
		}
	}
	if err = json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			entry, state, parseErr := validatedObservation(tc.Entry, tc.State)
			if parseErr != nil {
				t.Fatal(parseErr)
			}
			reader, claim := replayCheckerFixture(t, entry, state, fixture.Texts)
			report, checkErr := knowledge.Check(context.Background(), reader, knowledge.File{Claims: []knowledge.Claim{claim}})
			if checkErr != nil || report.Err() != nil || len(report.Records) != 1 {
				t.Fatalf("checker report %+v, error %v", report, checkErr)
			}
			if got := report.Records[0].Reason; got != tc.ExpectedReason {
				t.Fatalf("checker reason %q, want %q", got, tc.ExpectedReason)
			}
			replayed, replayErr := KnowledgeStaleReason(tc.Entry, tc.State)
			if replayErr != nil || replayed != report.Records[0].Reason {
				t.Fatalf("replay %q, checker %q, error %v", replayed, report.Records[0].Reason, replayErr)
			}
		})
	}
}
