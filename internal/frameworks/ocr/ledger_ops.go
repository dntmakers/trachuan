package ocr

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/user"
	"strconv"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

type ledgerAppendUncertainError struct{ err error }

func (e *ledgerAppendUncertainError) Error() string { return e.err.Error() }
func (e *ledgerAppendUncertainError) Unwrap() error { return e.err }

func (sequence *ledgerSequence) append(record ledgerRecord) error {
	l := sequence.ledger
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
	if err := verifyOverrunRecords(liveApprovalReader(l.work), records); err != nil {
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
		return &ledgerAppendUncertainError{errors.New("cannot write OCR ledger")}
	}
	if err = syncFile(l.file); err != nil {
		l.failed = true
		return &ledgerAppendUncertainError{errors.New("cannot sync OCR ledger")}
	}
	newHead := hashLine(data)
	if verifyErr := l.verifyState(newHead, len(records), l.head, uint64(len(l.records)-1)); verifyErr != nil {
		l.failed = true
		return &ledgerAppendUncertainError{verifyErr}
	}
	if err = sequence.writeCheckpointAt(l.lock.dir, l.id, record.Sequence, newHead); err != nil {
		l.failed = true
		return &ledgerAppendUncertainError{err}
	}
	if verifyErr := l.verifyState(newHead, len(records), newHead, record.Sequence); verifyErr != nil {
		l.failed = true
		return &ledgerAppendUncertainError{verifyErr}
	}
	l.head = newHead
	l.records = records
	return nil
}

func (l *ledger) begin(kind string, cap registry.OCRCap, termsID, termsDigest string, now time.Time, maxUSD int64, pageKeys ...pageIdentity) (string, error) {
	if err := l.reconcilePublishedEvidence(now); err != nil {
		return "", err
	}
	account, accountErr := user.LookupId(strconv.Itoa(os.Getuid()))
	if accountErr != nil || account.Username == "" || len(account.Username) > 256 {
		return "", errors.New("cannot bound OCR operator identity")
	}
	if kind != "vision" && kind != "claude" && kind != "openai" {
		return "", errors.New("invalid OCR attempt kind")
	}
	if kind == "vision" && (len(pageKeys) != 1 || !validHex(pageKeys[0].Bundle, 64) || pageKeys[0].Page <= 0 || !validHex(pageKeys[0].Image, 64) || pageKeys[0].CheckKey != "" || pageKeys[0].InputDigest != "") {
		return "", errors.New("invalid Vision page identity")
	}
	if kind == "claude" && (len(pageKeys) != 1 || !validHex(pageKeys[0].CheckKey, 64) || !validHex(pageKeys[0].InputDigest, 64) || pageKeys[0].Bundle != "" || pageKeys[0].Page != 0 || pageKeys[0].Image != "") {
		return "", errors.New("invalid checker identity")
	}
	if kind == "openai" {
		if len(pageKeys) != 1 || termsID != openAITermsID || pageKeys[0].OpenAIKey.Terms != termsDigest || pageKeys[0].CheckKey != pageKeys[0].OpenAIDebit.CheckKey || pageKeys[0].InputDigest != pageKeys[0].OpenAIDebit.InputDigest {
			return "", errors.New("invalid OpenAI checker identity")
		}
		if l.registry == nil {
			return "", errors.New("missing OCR registry")
		}
		terms, ok := l.registry.OCRProviderTerms[openAITermsID]
		if !ok {
			return "", errors.New("missing OpenAI terms")
		}
		termsBytes, termsErr := json.Marshal(terms)
		if termsErr != nil || hashLine(termsBytes) != termsDigest {
			return "", errors.New("OpenAI terms digest mismatch")
		}
		vision, visionErr := readVerifiedVisionBundle(l, pageKeys[0].OpenAIVisionKey, l.registry.OCRProviderTerms)
		if visionErr != nil || hashLine(vision.Manifest) != pageKeys[0].OpenAIKey.VisionManifest || vision.Vision.Code != cap.Code || vision.Vision.Version != cap.Version || vision.Vision.PDFSHA256 != cap.SourceSHA256 {
			return "", errors.New("invalid OpenAI Vision bundle")
		}
		pages, pageErr := loadCheckPages(l.work, pageKeys[0].OpenAIVisionKey, vision)
		if pageErr != nil {
			return "", pageErr
		}
		if err := validateOpenAIDebit(l.work, pages, pageKeys[0].OpenAIKey, pageKeys[0].OpenAIDebit); err != nil {
			return "", err
		}
		pageKeys[0].Reserved = pageKeys[0].OpenAIDebit.Reserved
	}
	attempts, err := l.attempts()
	if err != nil {
		return "", err
	}
	decision, err := inspectAdmission(l.records, attempts, kind, cap, pageKeys[0], termsID, termsDigest)
	if err != nil {
		return "", err
	}
	if decision.success != nil {
		return "", errors.New("OCR attempt must be resumed")
	}
	retryNeeded := decision.retry
	retryKey := attemptRetryKey(kind, cap, pageKeys[0])
	if retryNeeded && (!pageKeys[0].RetryAllowed || l.retries[retryKey]) {
		return "", errors.New("OCR retry requires explicit approval")
	}
	if !validHex(cap.SourceSHA256, 64) || cap.Code == "" || cap.Version == "" || !validHex(termsDigest, 64) || termsID == "" {
		return "", errors.New("invalid OCR attempt input")
	}
	if err = l.checkDebitBudget(kind, cap, now, maxUSD, pageKeys[0], attempts); err != nil {
		return "", err
	}
	approval := ""
	if kind != "vision" {
		approval, err = l.checkerOverrunApproval(cap)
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
	if kind == "claude" || kind == "openai" {
		record.SwitchedAfterSHA256 = preflightBinding(l.records, pageKeys[0].PreflightID)
	}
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
	if kind == "openai" {
		bound := pageKeys[0].OpenAIDebit
		record.CheckKey, record.InputDigest, record.PreflightID = bound.CheckKey, bound.InputDigest, pageKeys[0].PreflightID
		record.RecipeSHA256, record.ActivationSHA256 = bound.RecipeSHA256, bound.ActivationSHA256
		record.ImageCount, record.VisionTextBytes, record.AdmittedInputTokens = bound.ImageCount, bound.VisionTextBytes, bound.AdmittedInputTokens
		record.CreateBodySHA256, record.Reserved = bound.CreateBodySHA256, bound.Reserved
	}
	batch := make([]ledgerRecord, 0, len(decision.damaged)+1)
	for _, damagedID := range decision.damaged {
		batch = append(batch, ledgerRecord{Kind: "supersede", ID: damagedID, At: now.UTC().Format(time.RFC3339Nano)})
	}
	batch = append(batch, record)
	if err = l.checkAppendBatch(batch); err != nil {
		return "", err
	}
	sequence, err := l.beginWriteSequence()
	if err != nil {
		return "", err
	}
	for _, entry := range batch {
		if err = sequence.append(entry); err != nil {
			return "", err
		}
	}
	if retryNeeded {
		if l.retries == nil {
			l.retries = map[string]bool{}
		}
		l.retries[retryKey] = true
	}
	return id, nil
}
func (l *ledger) abandonContext(ctx context.Context, id string, now time.Time) error {
	previous := l.ctx
	l.ctx = ctx
	defer func() { l.ctx = previous }()
	if contextErr := checkLedgerWrite(ctx); contextErr != nil {
		return contextErr
	}
	if err := l.verifyBeforeCleanup(); err != nil {
		return err
	}
	plan, err := l.classifyRecovery(now, false)
	if err != nil {
		return err
	}
	defer plan.close()
	sequence, err := l.beginWriteSequence()
	if err != nil {
		return err
	}
	if applyErr := sequence.applyRecovery(plan); applyErr != nil {
		return applyErr
	}
	attempts, err := plan.currentAttempts(l.records)
	if err != nil {
		return err
	}
	attempt, ok := attempts[id]
	if !ok || attempt.finished || attempt.abandoned || attempt.state == stateDamaged {
		return errors.New("invalid OCR attempt")
	}
	if plan.files[id] {
		return errors.New("published OCR evidence cannot be abandoned")
	}
	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil || account.Username == "" {
		return errors.New("cannot identify OCR operator")
	}
	return sequence.append(ledgerRecord{Kind: "abandon", ID: id, Account: account.Username, At: now.UTC().Format(time.RFC3339Nano)})
}
func checkerCost(input, output int64) (int64, error) {
	if input < 0 || output < 0 || output > math.MaxInt64/20 || input > (math.MaxInt64-output*20)/4 {
		return 0, errors.New("invalid checker usage")
	}
	return input*4 + output*20, nil
}
func (sequence *ledgerSequence) complete(id string, input, output int64, now time.Time) error {
	l := sequence.ledger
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
	if err := sequence.append(ledgerRecord{Kind: "complete", ID: id, At: now.UTC().Format(time.RFC3339Nano), Cost: cost, Input: input, Output: output, Evidence: digest, Failure: evidence.Failure}); err != nil {
		return err
	}
	return nil
}

func (sequence *ledgerSequence) unpriced(id string, now time.Time) error {
	l := sequence.ledger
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
	return sequence.append(ledgerRecord{Kind: "unpriced", ID: id, At: now.UTC().Format(time.RFC3339Nano), Evidence: digest})
}
