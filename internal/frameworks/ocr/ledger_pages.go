package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

type pageReading struct {
	Bundle  string `json:"bundle"`
	Page    int    `json:"page"`
	Image   string `json:"image_sha256"`
	Attempt string `json:"attempt"`
	Text    string `json:"text"`
}

func pageDir(work string) (string, error) {
	return ensureChildDirectory(filepath.Join(work, "ocr"), "pages")
}
func readPage(work, digest string, attempt ledgerRecord) (string, error) {
	if !validHex(digest, 64) {
		return "", errors.New("invalid OCR page digest")
	}
	path := filepath.Join(work, "ocr", "pages", digest+".json")
	data, err := releaseverify.ReadPrivateFile(path, 50_000_000)
	if err != nil || hashLine(data) != digest {
		return "", errors.New("invalid OCR page reading")
	}
	var reading pageReading
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&reading) != nil {
		return "", errors.New("invalid OCR page reading")
	}
	canonical, err := json.Marshal(reading)
	if err != nil || !bytes.Equal(canonical, data) || reading.Bundle != attempt.Bundle || reading.Page != attempt.Page || reading.Image != attempt.Image || reading.Attempt != attempt.ID || !utf8.ValidString(reading.Text) {
		return "", errors.New("invalid OCR page reading")
	}
	return reading.Text, nil
}
func savePage(l *ledger, attempt ledgerRecord, text string, now time.Time) error {
	if !utf8.ValidString(text) {
		return errors.New("invalid OCR page text")
	}
	dir, err := pageDir(l.work)
	if err != nil {
		return err
	}
	data, err := json.Marshal(pageReading{Bundle: attempt.Bundle, Page: attempt.Page, Image: attempt.Image, Attempt: attempt.ID, Text: text})
	if err != nil || len(data) > 50_000_000 {
		return errors.New("cannot encode OCR page")
	}
	digest := hashLine(data)
	if err := l.append(ledgerRecord{Kind: "page_evidence", ID: attempt.ID, At: now.UTC().Format(time.RFC3339Nano), Reading: digest}); err != nil {
		return err
	}
	if err := publishState(filepath.Join(dir, digest+".json"), data, false); err != nil {
		return err
	}
	return l.append(ledgerRecord{Kind: "page", ID: attempt.ID, At: now.UTC().Format(time.RFC3339Nano), Reading: digest})
}
func removePageTemporary(dir *os.File, name string) error {
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return errors.New("invalid OCR temporary page")
	}
	file := os.NewFile(uintptr(fd), "OCR temporary page")
	defer func() { _ = file.Close() }()
	if err := releaseverify.ValidatePrivateFile(file); err != nil {
		return err
	}
	var opened, entry unix.Stat_t
	if unix.Fstat(fd, &opened) != nil || opened.Nlink != 1 || !validHex(strings.TrimPrefix(name, ".ocr-state-"), 32) || !strings.HasPrefix(name, ".ocr-state-") || unix.Fstatat(int(dir.Fd()), name, &entry, unix.AT_SYMLINK_NOFOLLOW) != nil || opened.Dev != entry.Dev || opened.Ino != entry.Ino {
		return errors.New("changed OCR temporary page")
	}
	if err := unix.Unlinkat(int(dir.Fd()), name, 0); err != nil {
		return errors.New("cannot remove OCR temporary page")
	}
	if err := syncDirectory(dir); err != nil {
		return errors.New("cannot sync OCR page directory")
	}
	return nil
}

func recoverPageFiles(l *ledger, clock func() time.Time) error {
	path := filepath.Join(l.work, "ocr", "pages")
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return errors.New("cannot inspect OCR pages")
	}
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	names, err := dir.Readdirnames(-1)
	if err != nil || len(names) > 100_000 {
		return errors.New("invalid OCR page directory")
	}
	attempts, err := l.attempts()
	if err != nil {
		return err
	}
	for _, name := range names {
		if strings.HasPrefix(name, ".ocr-state-") {
			if err := removePageTemporary(dir, name); err != nil {
				return err
			}
			continue
		}
		if !strings.HasSuffix(name, ".json") || !validHex(strings.TrimSuffix(name, ".json"), 64) {
			return errors.New("invalid OCR page filename")
		}
		digest := strings.TrimSuffix(name, ".json")
		skip := false
		for _, attempt := range attempts {
			if attempt.pageEvidence == digest && (attempt.state == stateDamaged || attempt.superseded) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		data, readErr := releaseverify.ReadPrivateFile(filepath.Join(path, name), 50_000_000)
		if readErr != nil || hashLine(data) != digest {
			return errors.New("invalid OCR page file")
		}
		var page pageReading
		if json.Unmarshal(data, &page) != nil {
			return errors.New("invalid OCR page file")
		}
		attempt, ok := attempts[page.Attempt]
		if ok && (attempt.state == stateDamaged || attempt.superseded) {
			continue
		}
		if !ok || attempt.record.Kind != "vision" || attempt.pageEvidence != digest {
			return errors.New("OCR page has no debit")
		}
		if _, readErr = readPage(l.work, digest, attempt.record); readErr != nil {
			return readErr
		}
		if attempt.finished {
			if attempt.reading != digest {
				return errors.New("conflicting OCR page reading")
			}
			continue
		}
		if err := syncDirectory(dir); err != nil {
			return err
		}
		if err := l.append(ledgerRecord{Kind: "page", ID: page.Attempt, At: clock().UTC().Format(time.RFC3339Nano), Reading: digest}); err != nil {
			return err
		}
		attempt.finished, attempt.reading, attempt.state = true, digest, stateSucceeded
		attempts[page.Attempt] = attempt
	}
	return nil
}

func runVision(ctx context.Context, l *ledger, cap registry.OCRCap, maxRequests int, termsID, termsDigest, bundle string, images [][]byte, clock func() time.Time, provider func(context.Context, []byte) (string, error), retryFailed ...bool) ([]string, error) {
	if len(retryFailed) > 1 {
		return nil, errors.New("invalid Vision retry option")
	}
	allowRetry := len(retryFailed) == 1 && retryFailed[0]
	if !validHex(bundle, 64) || len(images) == 0 || len(images) > maxPages || clock == nil {
		return nil, errors.New("invalid OCR pages")
	}
	if maxRequests <= 0 || cap.VisionRequests <= 0 {
		return nil, errors.New("invalid Vision request cap")
	}
	if err := recoverPageFiles(l, clock); err != nil {
		return nil, err
	}
	maxUSD, err := cap.ClaudeMicroUSD()
	if err != nil {
		return nil, err
	}
	readings := make([]string, 0, len(images))
	for i, original := range images {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(original) == 0 || len(original) > maxPageBytes {
			return nil, errors.New("invalid OCR page image")
		}
		image := bytes.Clone(original)
		identity := pageIdentity{Bundle: bundle, Page: i + 1, Image: hashLine(image), MaxVision: maxRequests, RetryAllowed: allowRetry}
		attempts, err := l.attempts()
		if err != nil {
			return nil, err
		}
		var found *ledgerAttempt
		var latest attemptState
		var damagedIDs []string
		for _, record := range l.records {
			if record.Kind != "vision" || record.Bundle != bundle || record.Page != identity.Page {
				continue
			}
			attempt := attempts[record.ID]
			if attempt.record.Image != identity.Image || attempt.record.Code != cap.Code || attempt.record.Version != cap.Version || attempt.record.PDF != cap.SourceSHA256 || attempt.record.TermsID != termsID || attempt.record.TermsDigest != termsDigest {
				return nil, errors.New("OCR page identity mismatch")
			}
			latest = attempt.state
			if attempt.state == stateDamaged && !attempt.superseded {
				damagedIDs = append(damagedIDs, record.ID)
			}
			if attempt.state == stateSucceeded && !attempt.superseded {
				if found != nil {
					return nil, errors.New("duplicate OCR page reading")
				}
				copy := attempt
				found = &copy
			}
		}

		if found != nil {
			text, readErr := readPage(l.work, found.reading, found.record)
			if readErr != nil {
				return nil, readErr
			}
			readings = append(readings, text)
			continue
		}
		if latest == stateInFlight || latest == stateUncertain {
			return nil, errors.New("unresolved Vision attempt")
		}
		retryNeeded := latest == stateFailed || latest == stateAbandoned || latest == stateDamaged
		retryKey := attemptRetryKey("vision", cap, identity)
		if retryNeeded && (!allowRetry || l.retries[retryKey]) {
			return nil, errors.New("vision retry requires explicit approval")
		}
		if provider == nil {
			return nil, errors.New("missing Vision provider")
		}
		scoped := withLedgerScope(ctx, l, cap, "")
		scope := scoped.Value(ledgerScopeKey{}).(*ledgerScope)
		scope.pageImage = identity.Image
		scope.beginPaid = func(at time.Time) (string, error) {
			for _, damagedID := range damagedIDs {
				if supersedeErr := l.supersede(damagedID, at); supersedeErr != nil {
					return "", supersedeErr
				}
			}
			id, beginErr := l.begin("vision", cap, termsID, termsDigest, at, maxUSD, identity)
			return id, beginErr
		}
		text, err := provider(scoped, image)
		id := scope.parent
		if id == "" {
			return nil, errors.Join(err, errors.New("vision request not prepared"))
		}
		if !wasDelivered(scoped, "vision") {
			notSentErr := l.append(ledgerRecord{Kind: "not_sent", ID: id, Parent: scope.sendID, At: clock().UTC().Format(time.RFC3339Nano)})
			return nil, errors.Join(notSentErr, errors.New("vision request not sent"))
		}
		if err != nil {
			var failure visionFailure
			kind := "uncertain"
			failureKind := ""
			if errors.As(err, &failure) {
				kind, failureKind = "vision_failed", failure.kind
			}
			if appendErr := l.append(ledgerRecord{Kind: kind, ID: id, At: clock().UTC().Format(time.RFC3339Nano), Failure: failureKind}); appendErr != nil {
				return nil, appendErr
			}
			return nil, errors.New("vision request failed")
		}
		if hashLine(image) != identity.Image || hashLine(original) != identity.Image {
			return nil, errors.New("OCR page image changed during send")
		}
		attempts, err = l.attempts()
		if err != nil {
			return nil, err
		}
		if err := savePage(l, attempts[id].record, text, clock()); err != nil {
			return nil, err
		}
		readings = append(readings, text)
	}
	for _, text := range readings {
		if strings.TrimSpace(text) != "" {
			return readings, nil
		}
	}
	return nil, errors.New("empty OCR reading")
}
