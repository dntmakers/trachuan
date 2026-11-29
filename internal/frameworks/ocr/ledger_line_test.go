package ocr

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestLedgerLine_RejectsEmptyAndOversized(t *testing.T) {
	for _, data := range [][]byte{[]byte("\nnext\n"), append(bytes.Repeat([]byte("x"), maxLedgerRecordBytes+1), '\n')} {
		if _, _, err := nextLedgerLine(data); err == nil {
			t.Fatal("accepted empty or oversized record")
		}
	}
}

func TestLedgerLine_EmptySuffixHasBoundedAllocation(t *testing.T) {
	id := strings.Repeat("a", 32)
	work := "/invented/work"
	genesis := ledgerRecord{Kind: "init", Protocol: "body_approval_v1", RunID: id, LedgerID: id, WorkRoot: work, At: "2026-12-01T00:00:00Z"}
	data, err := json.Marshal(genesis)
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, bytes.Repeat([]byte{'\n'}, 1024*1024)...)
	result := testing.Benchmark(func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, _, readErr := readLedger(data, id, work, liveApprovalReader(work)); readErr == nil {
				b.Fatal("accepted empty ledger record")
			}
		}
	})
	if result.AllocedBytesPerOp() > 1024*1024 {
		t.Fatalf("empty record allocated %d bytes", result.AllocedBytesPerOp())
	}
}

func TestLedgerLine_MaximumAppendFieldsReadBack(t *testing.T) {
	var record ledgerRecord
	value := reflect.ValueOf(&record).Elem()
	for i := 0; i < value.NumField(); i++ {
		field := value.Field(i)
		switch field.Kind() {
		case reflect.String:
			size := 256
			if value.Type().Field(i).Name == "WorkRoot" {
				size = 4096
			}
			field.SetString(strings.Repeat("\x00", size))
		case reflect.Int, reflect.Int64:
			field.SetInt(-1 << (field.Type().Bits() - 1))
		case reflect.Uint64:
			field.SetUint(^uint64(0))
		}
	}
	if err := validateRecordBounds(record); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	line, rest, err := nextLedgerLine(append(encoded, '\n'))
	if err != nil || len(rest) != 0 {
		t.Fatalf("read maximum append fields: %v", err)
	}
	var decoded ledgerRecord
	if err = json.Unmarshal(line, &decoded); err != nil || decoded != record {
		t.Fatalf("record round trip: %v", err)
	}
	id := strings.Repeat("a", 32)
	work := strings.Repeat("\x00", 4096)
	genesis := ledgerRecord{Kind: "init", Protocol: "body_approval_v1", RunID: id, LedgerID: id, WorkRoot: work, At: "2026-12-01T00:00:00Z"}
	data, err := json.Marshal(genesis)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = readLedger(append(data, '\n'), id, work, liveApprovalReader(work)); err != nil {
		t.Fatalf("read maximum genesis: %v", err)
	}
	maxLine := append(bytes.Repeat([]byte("x"), maxLedgerRecordBytes), '\n')
	if _, _, err = nextLedgerLine(maxLine); err != nil {
		t.Fatalf("read maximum line bound: %v", err)
	}
}
