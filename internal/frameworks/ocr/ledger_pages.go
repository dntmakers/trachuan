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

func (s *ledgerSequence) pageDir(work string) (string, error) {
	return s.ensureChildDirectory(filepath.Join(work, "ocr"), "pages")
}
func readPage(work, digest string, attempt ledgerRecord) (string, error) {
	if !validHex(digest, 64) {
		return "", errors.New("invalid OCR page digest")
	}
	path := filepath.Join(work, "ocr", "pages", digest+".json")
	data, err := readOCRPrivateFile(path, 50_000_000)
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
	if err != nil || !bytes.Equal(canonical, data) || reading.Bundle != attempt.Bundle || reading.Page != attempt.Page || reading.Image != attempt.Image || reading.Attempt != attempt.ID || !validPageText(reading.Text) {
		return "", errors.New("invalid OCR page reading")
	}
	return reading.Text, nil
}
func savePage(l *ledger, attempt ledgerRecord, text string, now time.Time) error {
	if !validPageText(text) {
		return errors.New("invalid OCR page text")
	}
	data, err := json.Marshal(pageReading{Bundle: attempt.Bundle, Page: attempt.Page, Image: attempt.Image, Attempt: attempt.ID, Text: text})
	if err != nil || len(data) > 50_000_000 {
		return errors.New("cannot encode OCR page")
	}
	sequence, err := l.beginWriteSequence()
	if err != nil {
		return err
	}
	dir, err := sequence.pageDir(l.work)
	if err != nil {
		return err
	}
	digest := hashLine(data)
	if err := sequence.append(ledgerRecord{Kind: "page_evidence", ID: attempt.ID, At: now.UTC().Format(time.RFC3339Nano), Reading: digest}); err != nil {
		return err
	}
	if err := sequence.publishState(filepath.Join(dir, digest+".json"), data, false); err != nil {
		return err
	}
	return sequence.append(ledgerRecord{Kind: "page", ID: attempt.ID, At: now.UTC().Format(time.RFC3339Nano), Reading: digest})
}
func (s *ledgerSequence) removePageTemporary(dir *os.File, name string) error {
	if !strings.HasPrefix(name, ".ocr-state-") || !validHex(strings.TrimPrefix(name, ".ocr-state-"), 32) {
		return nil
	}
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil
	}
	file := os.NewFile(uintptr(fd), "OCR temporary page")
	defer func() { _ = file.Close() }()
	if err := releaseverify.ValidatePrivateFile(file); err != nil {
		return nil
	}
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
			return nil
		}
		return errors.New("cannot lock OCR temporary page")
	}
	var opened, entry unix.Stat_t
	if unix.Fstat(fd, &opened) != nil || opened.Nlink != 1 || !validHex(strings.TrimPrefix(name, ".ocr-state-"), 32) || !strings.HasPrefix(name, ".ocr-state-") || unix.Fstatat(int(dir.Fd()), name, &entry, unix.AT_SYMLINK_NOFOLLOW) != nil || opened.Dev != entry.Dev || opened.Ino != entry.Ino {
		return nil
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
	return l.reconcilePublishedEvidence(clock())
}

func hasPageReading(text string) bool { return strings.TrimSpace(text) != "" }

func runVision(ctx context.Context, l *ledger, cap registry.OCRCap, maxRequests int, termsID, termsDigest, bundle string, images [][]byte, clock func() time.Time, provider func(context.Context, []byte) (string, error), retryFailed ...bool) ([]string, error) {
	return runVisionSource(ctx, l, cap, maxRequests, termsID, termsDigest, bundle, memoryVisionPages(images), clock, provider, retryFailed...)
}

func runVisionSource(ctx context.Context, l *ledger, cap registry.OCRCap, maxRequests int, termsID, termsDigest, bundle string, images visionPages, clock func() time.Time, provider func(context.Context, []byte) (string, error), retryFailed ...bool) ([]string, error) {
	if len(retryFailed) > 1 {
		return nil, errors.New("invalid Vision retry option")
	}
	allowRetry := len(retryFailed) == 1 && retryFailed[0]
	if !validHex(bundle, 64) || images.count() == 0 || images.count() > maxPages || clock == nil {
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
	limits, err := resolveDebitLimits(ctx, maxRequests, maxUSD)
	if err != nil {
		return nil, err
	}
	readings := make([]string, 0, images.count())
	for i := 0; i < images.count(); i++ {
		if pageErr := func() error {
			original, release, readErr := images.read(i)
			if readErr != nil {
				return readErr
			}
			defer release()
			if err := ctx.Err(); err != nil {
				return err
			}
			if len(original) == 0 || len(original) > maxPageBytes {
				return errors.New("invalid OCR page image")
			}
			image := bytes.Clone(original)
			identity := pageIdentity{Bundle: bundle, Page: i + 1, Image: hashLine(image), MaxVision: limits.maxPages, RetryAllowed: allowRetry}
			attempts, err := l.attempts()
			if err != nil {
				return err
			}
			decision, err := inspectAdmission(l.records, attempts, "vision", cap, identity, termsID, termsDigest)
			if err != nil {
				return err
			}
			if decision.success != nil {
				text, readErr := readPage(l.work, decision.success.reading, decision.success.record)
				if readErr != nil {
					return readErr
				}
				readings = append(readings, text)
				return nil
			}
			if decision.retry && (!allowRetry || l.retries[decision.token]) {
				return errors.New("vision retry requires explicit approval")
			}
			if provider == nil {
				return errors.New("missing Vision provider")
			}
			scoped := withLedgerScope(ctx, l, cap, "")
			scope := scoped.Value(ledgerScopeKey{}).(*ledgerScope)
			scope.pageImage = identity.Image
			scope.beginPaid = func(at time.Time) (string, error) {
				for _, damagedID := range decision.damaged {
					if supersedeErr := l.supersede(damagedID, at); supersedeErr != nil {
						return "", supersedeErr
					}
				}
				id, beginErr := l.begin("vision", cap, termsID, termsDigest, at, limits.maxUSD, identity)
				return id, beginErr
			}
			text, err := provider(scoped, image)
			id := scope.parent
			if id == "" {
				return errors.Join(err, errors.New("vision request not prepared"))
			}
			if !wasDelivered(scoped, "vision") {
				notSentErr := l.appendOne(ledgerRecord{Kind: "not_sent", ID: id, Parent: scope.sendID, At: clock().UTC().Format(time.RFC3339Nano)})
				return errors.Join(notSentErr, errors.New("vision request not sent"))
			}
			if err != nil {
				var failure visionFailure
				kind := "uncertain"
				failureKind := ""
				if errors.As(err, &failure) {
					kind, failureKind = "vision_failed", failure.kind
				}
				if appendErr := l.appendOne(ledgerRecord{Kind: kind, ID: id, At: clock().UTC().Format(time.RFC3339Nano), Failure: failureKind}); appendErr != nil {
					return appendErr
				}
				return errors.New("vision request failed")
			}
			if hashLine(image) != identity.Image || hashLine(original) != identity.Image {
				return errors.New("OCR page image changed during send")
			}
			attempts, err = l.attempts()
			if err != nil {
				return err
			}
			if err := savePage(l, attempts[id].record, text, clock()); err != nil {
				return err
			}
			readings = append(readings, text)
			return nil
		}(); pageErr != nil {
			return nil, pageErr
		}
	}
	for _, text := range readings {
		if hasPageReading(text) {
			return readings, nil
		}
	}
	return nil, errors.New("empty OCR reading")
}
