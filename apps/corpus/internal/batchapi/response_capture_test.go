package batchapi

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

const captureDir = "ocr-check-batch-responses"

func mustEnvelope(t *testing.T, c ResponseCapture) []byte {
	t.Helper()
	data, err := encodeResponseCapture(c, OCRCaptures, maxCaptureBytes)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func getCapture(captureID string) ResponseCapture {
	return ResponseCapture{IntentID: receiptIntentID, CaptureID: captureID, Operation: "get", AccountFingerprint: receiptAccount, Status: 200, Body: []byte(`{"id":"batch_synthetic","processing_status":"ended"}`), ReadComplete: true, ReadErrorClass: ReadNone, ProviderJobID: "batch_synthetic", GetSequence: 1}
}

func writeCapture(t *testing.T, root, name string, data []byte, mode os.FileMode) string {
	t.Helper()
	dir := filepath.Join(root, captureDir)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, name), mode); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(captureDir, name)
}

func TestResponseCapture_PublishesOncePrivately(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		capture ResponseCapture
		profile CaptureProfile
	}{
		{getCapture("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"), OCRCaptures},
		{createCapture("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", ""), OCRCaptures},
	} {
		got, err := PublishResponseCapture(root, captureDir, tc.capture, tc.profile)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, captureDir, tc.capture.CaptureID+".json")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(data)
		info, err := os.Lstat(path)
		if err != nil || info.Mode().Perm() != 0600 || got.SHA256 != hex.EncodeToString(digest[:]) || string(got.Body) != string(tc.capture.Body) || got.Body == nil {
			t.Fatalf("capture %+v mode %v error %v", got, info.Mode(), err)
		}
		if _, err = PublishResponseCapture(root, captureDir, tc.capture, tc.profile); err != nil {
			t.Fatalf("identical republish refused: %v", err)
		}
		changed := tc.capture
		changed.RequestID = "req_changed"
		if _, err = PublishResponseCapture(root, captureDir, changed, tc.profile); err == nil {
			t.Fatal("different bytes replaced a capture")
		}
	}
	entries, err := os.ReadDir(filepath.Join(root, captureDir))
	if err != nil || len(entries) != 2 {
		t.Fatalf("entries %v error %v", entries, err)
	}
	info, err := os.Lstat(filepath.Join(root, captureDir))
	if err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("directory mode %v error %v", info.Mode(), err)
	}
}

func TestResponseCapture_RefusesInvalidRecordsBeforeWriting(t *testing.T) {
	for name, change := range map[string]func(*ResponseCapture){
		"no account":         func(c *ResponseCapture) { c.AccountFingerprint = "" },
		"complete with read": func(c *ResponseCapture) { c.ReadErrorClass = ReadError },
		"partial as none":    func(c *ResponseCapture) { c.ReadComplete = false },
		"no response body":   func(c *ResponseCapture) { c.Status = 0 },
		"no response class": func(c *ResponseCapture) {
			c.Status, c.Body, c.ReadComplete, c.ReadErrorClass = 0, []byte{}, false, ReadMissingBody
		},
		"status range":      func(c *ResponseCapture) { c.Status = 600 },
		"header dump":       func(c *ResponseCapture) { c.RequestID = "req synthetic" },
		"missing sequence":  func(c *ResponseCapture) { c.GetSequence = 0 },
		"get with requests": func(c *ResponseCapture) { c.Requests = []CapturedRequest{{CustomID: "x"}} },
		"create with job":   func(c *ResponseCapture) { c.Operation = "create"; c.Requests = []CapturedRequest{{CustomID: "x"}} },
		"historical":        func(c *ResponseCapture) { c.Historical = true },
	} {
		t.Run(name, func(t *testing.T) {
			c := getCapture("cccccccccccccccccccccccccccccccc")
			change(&c)
			if _, err := PublishResponseCapture(t.TempDir(), captureDir, c, OCRCaptures); err == nil {
				t.Fatal("invalid capture published")
			}
		})
	}
}

func TestReadResponseCapture_StrictVersion2Envelope(t *testing.T) {
	const id = "dddddddddddddddddddddddddddddddd"
	valid := string(mustEnvelope(t, getCapture(id)))
	for name, data := range map[string]string{
		"unknown field":      strings.Replace(valid, `{`, `{"note":"x",`, 1),
		"case variant":       strings.Replace(valid, `{`, `{"Operation":"get",`, 1),
		"duplicate field":    strings.Replace(valid, `{`, `{"operation":"get",`, 1),
		"null field":         strings.Replace(valid, `"request_id":""`, `"request_id":null`, 1),
		"missing field":      strings.Replace(valid, `"request_id":"",`, ``, 1),
		"missing sequence":   strings.Replace(valid, `,"get_sequence":1`, ``, 1),
		"future version":     strings.Replace(valid, `"format_version":2`, `"format_version":3`, 1),
		"body length":        strings.Replace(valid, `"body_bytes":52`, `"body_bytes":51`, 1),
		"string status":      strings.Replace(valid, `"http_status":200`, `"http_status":"200"`, 1),
		"padded body":        strings.Replace(valid, `"body":"`, `"body":" `, 1),
		"other capture":      strings.Replace(valid, id, strings.Repeat("e", 32), 1),
		"inapplicable field": strings.Replace(valid, `{`, `{"requests":[{"custom_id":"x"}],`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if data == valid {
				t.Fatal("fixture did not change")
			}
			root := t.TempDir()
			rel := writeCapture(t, root, id+".json", []byte(data), 0600)
			if c, err := ReadResponseCapture(root, rel, OCRCaptures); err == nil {
				t.Fatalf("read %+v", c)
			}
		})
	}
	root := t.TempDir()
	if c, err := ReadResponseCapture(root, writeCapture(t, root, id+".json", []byte(valid), 0600), OCRCaptures); err != nil || c.GetSequence != 1 || c.ProviderJobID != "batch_synthetic" || !c.ReadComplete {
		t.Fatalf("valid capture %+v error %v", c, err)
	}
	if _, err := ReadResponseCapture(root, filepath.Join(captureDir, id+".json"), ClassificationCaptures); err == nil {
		t.Fatal("OCR Get sequence accepted for classification")
	}
}

func TestReadResponseCapture_ClassificationRequiresRequestHashes(t *testing.T) {
	root := t.TempDir()
	c := createCapture("ffffffffffffffffffffffffffffffff", "")
	c.Requests = []CapturedRequest{{CustomID: receiptIntentID + "-000000", RequestHash: strings.Repeat("a", 64)}}
	if _, err := PublishResponseCapture(root, captureDir, c, OCRCaptures); err == nil {
		t.Fatal("OCR capture with request hash published")
	}
	got, err := PublishResponseCapture(root, captureDir, c, ClassificationCaptures)
	if err != nil || got.Requests[0].RequestHash != c.Requests[0].RequestHash {
		t.Fatalf("capture %+v error %v", got, err)
	}
	if _, err = ReadResponseCapture(root, filepath.Join(captureDir, c.CaptureID+".json"), OCRCaptures); err == nil {
		t.Fatal("classification capture read as OCR")
	}
}

func TestReadResponseCapture_PathMustBePrivateWithoutLinks(t *testing.T) {
	const id = "12121212121212121212121212121212"
	data := mustEnvelope(t, getCapture(id))
	t.Run("readable by group", func(t *testing.T) {
		root := t.TempDir()
		if _, err := ReadResponseCapture(root, writeCapture(t, root, id+".json", data, 0640), OCRCaptures); err == nil {
			t.Fatal("group-readable capture accepted")
		}
	})
	t.Run("file link", func(t *testing.T) {
		root := t.TempDir()
		rel := writeCapture(t, root, "34343434343434343434343434343434.json", data, 0600)
		if err := os.Symlink(filepath.Join(root, rel), filepath.Join(root, captureDir, id+".json")); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadResponseCapture(root, filepath.Join(captureDir, id+".json"), OCRCaptures); err == nil {
			t.Fatal("linked capture accepted")
		}
	})
	t.Run("directory link", func(t *testing.T) {
		root, other := t.TempDir(), t.TempDir()
		writeCapture(t, other, id+".json", data, 0600)
		if err := os.Symlink(filepath.Join(other, captureDir), filepath.Join(root, captureDir)); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadResponseCapture(root, filepath.Join(captureDir, id+".json"), OCRCaptures); err == nil {
			t.Fatal("capture behind linked directory accepted")
		}
		if _, err := PublishResponseCapture(root, captureDir, getCapture("56565656565656565656565656565656"), OCRCaptures); err == nil {
			t.Fatal("capture published through linked directory")
		}
	})
	t.Run("shared directory", func(t *testing.T) {
		root := t.TempDir()
		rel := writeCapture(t, root, id+".json", data, 0600)
		if err := os.Chmod(filepath.Join(root, captureDir), 0750); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadResponseCapture(root, rel, OCRCaptures); err == nil {
			t.Fatal("capture in shared directory accepted")
		}
	})
	t.Run("not regular", func(t *testing.T) {
		root := t.TempDir()
		writeCapture(t, root, "78787878787878787878787878787878.json", data, 0600)
		if err := syscall.Mkfifo(filepath.Join(root, captureDir, id+".json"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadResponseCapture(root, filepath.Join(captureDir, id+".json"), OCRCaptures); err == nil {
			t.Fatal("named pipe accepted")
		}
	})
	t.Run("escaping path", func(t *testing.T) {
		root := t.TempDir()
		writeCapture(t, root, id+".json", data, 0600)
		for _, rel := range []string{filepath.Join("..", filepath.Base(root), captureDir, id+".json"), filepath.Join(root, captureDir, id+".json"), filepath.Join(captureDir, "capture.json")} {
			if _, err := ReadResponseCapture(root, rel, OCRCaptures); err == nil {
				t.Fatalf("path %s accepted", rel)
			}
		}
	})
}

func TestReadResponseCapture_HistoricalRecordsAreEvidenceOnly(t *testing.T) {
	const id = "9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a"
	for _, tc := range []struct {
		name, data string
		profile    CaptureProfile
		valid      bool
	}{
		{"ocr create", `{"operation":"create","submission_id":"` + receiptIntentID + `","custom_ids":["` + receiptIntentID + `-1"],"http_status":200,"body":"e30="}`, OCRCaptures, true},
		{"ocr get", `{"operation":"get","submission_id":"` + receiptIntentID + `","batch_id":"batch_synthetic","http_status":500,"body":""}`, OCRCaptures, true},
		{"ocr get without batch", `{"operation":"get","submission_id":"` + receiptIntentID + `","http_status":200,"body":""}`, OCRCaptures, false},
		{"ocr create with batch", `{"operation":"create","submission_id":"` + receiptIntentID + `","batch_id":"batch_synthetic","custom_ids":["x"],"http_status":200,"body":""}`, OCRCaptures, false},
		{"ocr unknown field", `{"operation":"get","submission_id":"` + receiptIntentID + `","batch_id":"b","http_status":200,"body":"","note":1}`, OCRCaptures, false},
		{"ocr duplicate members", `{"operation":"create","submission_id":"` + receiptIntentID + `","custom_ids":["x","x"],"http_status":200,"body":""}`, OCRCaptures, false},
		{"classification create", `{"intent_id":"` + receiptIntentID + `","capture_id":"` + id + `","operation":"create","account_fingerprint":"` + receiptAccount + `","http_status":200,"requests":[{"custom_id":"x","request_hash":"` + strings.Repeat("a", 64) + `"}],"body":""}`, ClassificationCaptures, true},
		{"classification other capture", `{"intent_id":"` + receiptIntentID + `","capture_id":"` + strings.Repeat("1", 32) + `","operation":"get","provider_job_id":"b","account_fingerprint":"` + receiptAccount + `","http_status":200,"body":""}`, ClassificationCaptures, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			c, err := ReadResponseCapture(root, writeCapture(t, root, id+".json", []byte(tc.data), 0600), tc.profile)
			if (err == nil) != tc.valid {
				t.Fatalf("capture %+v error %v", c, err)
			}
			if tc.valid && (!c.Historical || c.IntentID != receiptIntentID || c.ReadComplete || c.CaptureID != id || c.Body == nil) {
				t.Fatalf("historical capture %+v", c)
			}
		})
	}
}

func TestReadResponseCapture_RejectsNonCanonicalBase64(t *testing.T) {
	const id = "23232323232323232323232323232323"
	c := getCapture(id)
	c.Body = []byte("{}")
	valid := string(mustEnvelope(t, c))
	if !strings.Contains(valid, `"body":"e30="`) {
		t.Fatalf("fixture body changed: %s", valid)
	}
	for name, body := range map[string]string{
		"missing padding": `e30`,
		"trailing bits":   `e31=`,
		"line break":      `e3\n0=`,
		"url alphabet":    `e30-`,
		"extra padding":   `e30==`,
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			rel := writeCapture(t, root, id+".json", []byte(strings.Replace(valid, `"body":"e30="`, `"body":"`+body+`"`, 1)), 0600)
			if got, err := ReadResponseCapture(root, rel, OCRCaptures); err == nil {
				t.Fatalf("read %+v", got)
			}
		})
	}
}
