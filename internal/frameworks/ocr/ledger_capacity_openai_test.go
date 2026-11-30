package ocr

import "testing"

func TestReservedLedgerBytes_OpenAIPreflight(t *testing.T) {
	send := ledgerRecord{Kind: "send", ID: "get", RunID: "one", Operation: "preflight", TermsID: openAITermsID}
	for _, tc := range []struct {
		name    string
		records []ledgerRecord
		want    int64
	}{
		{"pending", []ledgerRecord{send}, freeSendReserve},
		{"completed", []ledgerRecord{send, {Kind: "preflight_ok", Parent: "get", RunID: "one"}}, 0},
		{"next run", []ledgerRecord{send, {Kind: "send", ID: "other", RunID: "two", Operation: "oauth"}}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := reservedLedgerBytes(tc.records)
			if err != nil || got != tc.want {
				t.Fatalf("reserved=%d want=%d error=%v", got, tc.want, err)
			}
		})
	}
}

func TestReservedLedgerBytes_ClaudePreflightRefusal(t *testing.T) {
	send := ledgerRecord{Kind: "send", ID: "post", RunID: "one", Operation: "preflight", TermsID: claudeTermsID}
	approval := ledgerRecord{Kind: "body_approved", Parent: "post", RunID: "one"}
	got, err := reservedLedgerBytes([]ledgerRecord{send, approval})
	if err != nil || got <= 0 || got >= freeSendReserve {
		t.Fatalf("reserved=%d error=%v", got, err)
	}
}
