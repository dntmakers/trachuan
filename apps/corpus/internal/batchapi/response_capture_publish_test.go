package batchapi

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPublishResponseCapture_SyncsFileThenDirectoryThroughOSFile(t *testing.T) {
	root := t.TempDir()
	c := getCapture("13131313131313131313131313131313")
	data := mustEnvelope(t, c)
	var synced []string
	sync := func(f *os.File) error {
		info, err := f.Stat()
		if err != nil {
			return err
		}
		stage := " before install"
		if _, statErr := os.Lstat(filepath.Join(root, captureDir, c.CaptureID+".json")); statErr == nil {
			stage = " after install"
		}
		synced = append(synced, info.Name()+stage)
		return f.Sync()
	}
	if err := publishOnce(root, captureDir, c.CaptureID+".json", data, sync); err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Base(root) + " before install", ".capture-" + c.CaptureID + " before install", captureDir + " after install"}
	if strings.Join(synced, "|") != strings.Join(want, "|") {
		t.Fatalf("synced %q, want %q", synced, want)
	}
}

func TestPublishResponseCapture_SyncFailureInstallsNothing(t *testing.T) {
	root := t.TempDir()
	c := getCapture("14141414141414141414141414141414")
	syncErr := errors.New("synthetic sync failure")
	sync := func(f *os.File) error {
		if strings.HasPrefix(filepath.Base(f.Name()), ".capture-") {
			return syncErr
		}
		return f.Sync()
	}
	if err := publishOnce(root, captureDir, c.CaptureID+".json", mustEnvelope(t, c), sync); !errors.Is(err, syncErr) {
		t.Fatalf("publish error %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(root, captureDir))
	if err != nil || len(entries) != 0 {
		t.Fatalf("entries %v error %v", entries, err)
	}
}

func TestPublishResponseCapture_StaleTemporaryFailsClosed(t *testing.T) {
	root := t.TempDir()
	c := getCapture("15151515151515151515151515151515")
	temp := writeCapture(t, root, ".capture-"+c.CaptureID, []byte("partial"), 0600)
	if _, err := PublishResponseCapture(root, captureDir, c, OCRCaptures); err == nil || !errors.Is(err, os.ErrExist) {
		t.Fatalf("publish over a stale temporary: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(root, temp)); err != nil || string(data) != "partial" {
		t.Fatalf("stale temporary changed: %q %v", data, err)
	}
	if _, err := os.Lstat(filepath.Join(root, captureDir, c.CaptureID+".json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("capture installed beside a stale temporary: %v", err)
	}
}

func TestPublishResponseCapture_RefusesOversizedEnvelopeBeforeWriting(t *testing.T) {
	root := t.TempDir()
	c := getCapture("16161616161616161616161616161616")
	c.Body = []byte(strings.Repeat("x", 1024))
	data, err := encodeResponseCapture(c, OCRCaptures, 1024)
	if !errors.Is(err, ErrCaptureTooLarge) || data != nil || !strings.Contains(err.Error(), "1024") {
		t.Fatalf("encoded %d bytes error %v", len(data), err)
	}
	if _, err = encodeResponseCapture(c, OCRCaptures, maxCaptureBytes); err != nil {
		t.Fatalf("envelope under the limit refused: %v", err)
	}
	if _, err = os.Lstat(filepath.Join(root, captureDir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("capture directory created: %v", err)
	}
}

func TestReadResponseCapture_RefusesFileOverTheLimit(t *testing.T) {
	root := t.TempDir()
	const id = "17171717171717171717171717171717"
	rel := writeCapture(t, root, id+".json", nil, 0600)
	if err := os.Truncate(filepath.Join(root, rel), maxCaptureBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadResponseCapture(root, rel, OCRCaptures); !errors.Is(err, ErrCaptureTooLarge) {
		t.Fatalf("oversized capture read: %v", err)
	}
}

func TestPublishResponseCapture_NoResponsePublishesEmptyBody(t *testing.T) {
	root := t.TempDir()
	c := getCapture("18181818181818181818181818181818")
	c.Status, c.Body, c.ReadComplete, c.ReadErrorClass = 0, nil, false, ReadTransportError
	if _, err := encodeResponseCapture(c, OCRCaptures, maxCaptureBytes); err == nil {
		t.Fatal("encoder accepted a nil body")
	}
	got, err := PublishResponseCapture(root, captureDir, c, OCRCaptures)
	if err != nil || got.Body == nil || len(got.Body) != 0 || got.Status != 0 || got.ReadErrorClass != ReadTransportError {
		t.Fatalf("capture %+v error %v", got, err)
	}
	read, err := ReadResponseCapture(root, filepath.Join(captureDir, c.CaptureID+".json"), OCRCaptures)
	if err != nil || read.SHA256 != got.SHA256 || read.Body == nil || read.ReadComplete {
		t.Fatalf("read %+v error %v", read, err)
	}
}
