package ocr

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func (l *ledger) append(record ledgerRecord) error {
	if l.failed {
		return errors.New("OCR ledger requires reopening")
	}
	if verifyErr := l.verifyState(l.head, len(l.records), l.head, uint64(len(l.records)-1)); verifyErr != nil {
		l.failed = true
		return verifyErr
	}
	record.RunID = l.runID
	record.Previous = l.head
	record.Sequence = uint64(len(l.records))
	records := append(append([]ledgerRecord(nil), l.records...), record)
	if _, err := replayLedger(records); err != nil {
		return err
	}
	if err := verifyOverrunRecords(l.work, records); err != nil {
		return err
	}
	data, err := json.Marshal(record)
	if err != nil {
		return errors.New("cannot encode OCR ledger record")
	}
	line := append(bytes.Clone(data), '\n')
	if capacityErr := l.checkCapacity(record, records, len(line)); capacityErr != nil {
		return capacityErr
	}
	n, err := l.file.Write(line)
	if err != nil || n != len(line) {
		l.failed = true
		return errors.New("cannot write OCR ledger")
	}
	if err = syncFile(l.file); err != nil {
		l.failed = true
		return errors.New("cannot sync OCR ledger")
	}
	newHead := hashLine(data)
	if verifyErr := l.verifyState(newHead, len(records), l.head, uint64(len(l.records)-1)); verifyErr != nil {
		l.failed = true
		return verifyErr
	}
	if err = writeCheckpointAt(l.lock.dir, l.id, record.Sequence, newHead); err != nil {
		l.failed = true
		return err
	}
	if verifyErr := l.verifyState(newHead, len(records), newHead, record.Sequence); verifyErr != nil {
		l.failed = true
		return verifyErr
	}
	l.head = newHead
	l.records = records
	return nil
}
func (l *ledger) markUncertain(now time.Time) error {
	attempts, err := l.attempts()
	if err != nil {
		return err
	}
	for _, record := range l.records {
		attempt, ok := attempts[record.ID]
		if !ok || (record.Kind != "claude" && record.Kind != "vision") || attempt.finished || attempt.abandoned || attempt.uncertain || attempt.state == stateDamaged {
			continue
		}
		if attempt.evidence != "" {
			path := filepath.Join(l.work, "ocr", "calls", record.ID+".json")
			if _, statErr := os.Lstat(path); statErr == nil {
				continue
			} else if !errors.Is(statErr, os.ErrNotExist) {
				return errors.New("cannot inspect checker evidence")
			}
		}
		started, parseErr := utcTime(record.At)
		if parseErr != nil {
			return parseErr
		}
		if !now.UTC().Before(started.Add(10 * time.Minute)) {
			if err := l.append(ledgerRecord{Kind: "uncertain", ID: record.ID, At: now.UTC().Format(time.RFC3339Nano)}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (l *ledger) begin(kind string, cap registry.OCRCap, termsID, termsDigest string, now time.Time, maxUSD int64, pageKeys ...pageIdentity) (string, error) {
	if err := l.markUncertain(now); err != nil {
		return "", err
	}
	account, accountErr := user.LookupId(strconv.Itoa(os.Getuid()))
	if accountErr != nil || account.Username == "" || len(account.Username) > 256 {
		return "", errors.New("cannot bound OCR operator identity")
	}
	if kind != "vision" && kind != "claude" {
		return "", errors.New("invalid OCR attempt kind")
	}
	if kind == "vision" && (len(pageKeys) != 1 || !validHex(pageKeys[0].Bundle, 64) || pageKeys[0].Page <= 0 || !validHex(pageKeys[0].Image, 64) || pageKeys[0].CheckKey != "" || pageKeys[0].InputDigest != "") {
		return "", errors.New("invalid Vision page identity")
	}
	if kind == "claude" && (len(pageKeys) != 1 || !validHex(pageKeys[0].CheckKey, 64) || !validHex(pageKeys[0].InputDigest, 64) || pageKeys[0].Bundle != "" || pageKeys[0].Page != 0 || pageKeys[0].Image != "") {
		return "", errors.New("invalid checker identity")
	}
	attempts, err := l.attempts()
	if err != nil {
		return "", err
	}
	retryNeeded, err := debitRetryNeeded(l, attempts, kind, cap, pageKeys[0])
	if err != nil {
		return "", err
	}
	retryKey := attemptRetryKey(kind, cap, pageKeys[0])
	if retryNeeded && (!pageKeys[0].RetryAllowed || l.retries[retryKey]) {
		return "", errors.New("OCR retry requires explicit approval")
	}
	if !validHex(cap.SourceSHA256, 64) || cap.Code == "" || cap.Version == "" || !validHex(termsDigest, 64) || termsID == "" {
		return "", errors.New("invalid OCR attempt input")
	}
	approved, err := time.Parse("2006-01-02", cap.ApprovedOn)
	if err != nil || now.UTC().Before(approved) {
		return "", errors.New("OCR cap is not approved")
	}
	approvedUSD, err := cap.ClaudeMicroUSD()
	if err != nil || maxUSD < 0 {
		return "", errors.New("invalid OCR cap")
	}
	if maxUSD > approvedUSD {
		maxUSD = approvedUSD
	}
	pages := 0
	spent := int64(0)
	for _, attempt := range attempts {
		if attempt.record.Code != cap.Code || attempt.record.Version != cap.Version || attempt.record.PDF != cap.SourceSHA256 {
			continue
		}
		if attempt.record.Kind == "vision" {
			if !attempt.cancelled {
				pages += attempt.record.Units
			}
		} else {
			if attempt.cost > math.MaxInt64-spent {
				return "", errors.New("OCR cost overflow")
			}
			spent += attempt.cost
		}
	}
	visionCap := cap.VisionRequests
	if kind == "vision" && pageKeys[0].MaxVision > 0 && pageKeys[0].MaxVision < visionCap {
		visionCap = pageKeys[0].MaxVision
	}
	if visionCap <= 0 || pages > visionCap || spent > maxUSD {
		return "", errors.New("OCR cumulative cap exceeded")
	}
	switch kind {
	case "vision":
		if visionCap <= 0 || pages >= visionCap {
			return "", errors.New("vision request cap reached")
		}
	case "claude":
		if spent > maxUSD || claudeReservation > maxUSD-spent {
			return "", errors.New("checker reservation exceeds cap")
		}
	default:
		return "", errors.New("invalid OCR attempt kind")
	}
	approval := ""
	if overrun := latestOverrun(l.records, cap); overrun != "" {
		approval, err = findOverrunApproval(l.work, cap, overrun)
		if err != nil {
			return "", err
		}
	}
	random := make([]byte, 16)
	if _, err = rand.Read(random); err != nil {
		return "", errors.New("cannot generate OCR attempt ID")
	}
	id := hex.EncodeToString(random)
	record := ledgerRecord{Kind: kind, ID: id, OverrunApproval: approval, Code: cap.Code, Version: cap.Version, PDF: cap.SourceSHA256, TermsID: termsID, TermsDigest: termsDigest, At: now.UTC().Format(time.RFC3339Nano)}
	if kind == "vision" {
		record.Bundle, record.Page, record.Image = pageKeys[0].Bundle, pageKeys[0].Page, pageKeys[0].Image
		record.Units = 1
	}
	if kind == "claude" {
		record.CheckKey = pageKeys[0].CheckKey
		record.InputDigest = pageKeys[0].InputDigest
		record.PreflightID = pageKeys[0].PreflightID
		record.Reserved = claudeReservation
	}
	if err = l.append(record); err != nil {
		return "", err
	}
	if retryNeeded {
		if l.retries == nil {
			l.retries = map[string]bool{}
		}
		l.retries[retryKey] = true
	}
	return id, nil
}
func (l *ledger) abandon(id string, now time.Time) error {
	if err := l.reconcilePublishedEvidence(now); err != nil {
		return err
	}
	if err := recoverPageFiles(l, func() time.Time { return now }); err != nil {
		return err
	}
	if err := l.markUncertain(now); err != nil {
		return err
	}
	attempts, err := l.attempts()
	if err != nil {
		return err
	}
	attempt, ok := attempts[id]
	if !ok || attempt.finished || attempt.abandoned || attempt.state == stateDamaged {
		return errors.New("invalid OCR attempt")
	}
	hasFile, err := hasAttemptFile(l.work, attempt.record)
	if err != nil {
		return err
	}
	if hasFile {
		return errors.New("published OCR evidence cannot be abandoned")
	}
	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil || account.Username == "" {
		return errors.New("cannot identify OCR operator")
	}
	return l.append(ledgerRecord{Kind: "abandon", ID: id, Account: account.Username, At: now.UTC().Format(time.RFC3339Nano)})
}
func checkerCost(input, output int64) (int64, error) {
	if input < 0 || output < 0 || output > math.MaxInt64/20 || input > (math.MaxInt64-output*20)/4 {
		return 0, errors.New("invalid checker usage")
	}
	return input*4 + output*20, nil
}
func (l *ledger) complete(id string, input, output int64, now time.Time) error {
	cost, err := checkerCost(input, output)
	if err != nil {
		return err
	}
	attempts, err := l.attempts()
	if err != nil {
		return err
	}
	attempt, ok := attempts[id]
	if !ok || attempt.record.Kind != "claude" || attempt.finished || attempt.abandoned {
		return errors.New("invalid checker reconciliation")
	}
	evidence, digest, err := readCheckEvidence(l.work, attempt.record)
	if err != nil || attempt.evidence == "" || digest != attempt.evidence || evidence.Usage.Input != input || evidence.Usage.Output != output || evidence.Usage.CacheRead != 0 || evidence.Usage.CacheCreation != 0 {
		return errors.New("missing or invalid checker evidence")
	}
	if err := l.append(ledgerRecord{Kind: "complete", ID: id, At: now.UTC().Format(time.RFC3339Nano), Cost: cost, Input: input, Output: output, Evidence: digest, Failure: evidence.Failure}); err != nil {
		return err
	}
	if cost > claudeReservation {
		return errors.New("checker usage exceeded reservation")
	}
	return nil
}

func (l *ledger) unpriced(id string, now time.Time) error {
	attempts, err := l.attempts()
	if err != nil {
		return err
	}
	attempt, ok := attempts[id]
	if !ok || attempt.record.Kind != "claude" || attempt.finished || attempt.abandoned || attempt.evidence == "" {
		return errors.New("invalid unpriced OCR attempt")
	}
	evidence, digest, err := readCheckEvidence(l.work, attempt.record)
	_, costErr := checkerCost(evidence.Usage.Input, evidence.Usage.Output)
	if err != nil || digest != attempt.evidence || (evidence.Usage.CacheRead == 0 && evidence.Usage.CacheCreation == 0 && costErr == nil) {
		return errors.New("missing unpriced OCR evidence")
	}
	return l.append(ledgerRecord{Kind: "unpriced", ID: id, At: now.UTC().Format(time.RFC3339Nano), Evidence: digest})
}
