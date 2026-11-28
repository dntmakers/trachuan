package ocr

import (
	"context"
	"encoding/hex"
	"errors"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func runCount(ctx context.Context, l *ledger, cap registry.OCRCap, pages []Page, key checkerKey, retryFailed bool, clock func() time.Time, provider func(context.Context, []Page) (int64, error)) (countReceipt, error) {
	if clock == nil || provider == nil {
		return countReceipt{}, errors.New("invalid checker count invocation")
	}
	if err := ctx.Err(); err != nil {
		return countReceipt{}, err
	}
	if err := checkRetryPolicy(l, cap, key, retryFailed); err != nil {
		return countReceipt{}, err
	}
	if err := l.markUncertain(clock()); err != nil {
		return countReceipt{}, err
	}
	attempts, err := replayLedger(l.records)
	if err != nil {
		return countReceipt{}, err
	}
	keyDigest, err := key.digest()
	if err != nil {
		return countReceipt{}, err
	}
	for _, attempt := range attempts {
		if attempt.record.Kind == "claude" && !attempt.finished && !attempt.abandoned {
			return countReceipt{}, errors.New("unresolved OCR attempt")
		}
		if attempt.record.Kind == "claude" && attempt.record.Code == cap.Code && attempt.record.Version == cap.Version && attempt.record.PDF == cap.SourceSHA256 && attempt.record.CheckKey == keyDigest && !attempt.cancelled && !attempt.abandoned {
			return countReceipt{}, errors.New("stored checker attempt must be resumed")
		}
	}
	before, err := makeCountReceipt(l, cap, pages, key, 1)
	if err != nil {
		return countReceipt{}, err
	}
	snapshot := clonePages(pages)
	cloned, err := makeCountReceipt(l, cap, snapshot, key, 1)
	if err != nil || cloned != before {
		return countReceipt{}, errors.New("checker pages changed before counting")
	}
	beforeSends := len(l.records)
	count, err := provider(withCheckerScope(ctx, l, cap, "", keyDigest, hashReceipt(before)), snapshot)
	if err != nil {
		return countReceipt{}, err
	}
	if len(l.records) != beforeSends+2 || l.records[beforeSends].Kind != "send" || l.records[beforeSends].Operation != "preflight" || l.records[beforeSends+1].Kind != "send" || l.records[beforeSends+1].Operation != "count" || l.records[beforeSends+1].TermsDigest != key.Terms {
		return countReceipt{}, errors.New("checker count has no audited sends")
	}
	if count <= 0 || count > 968_000 {
		return countReceipt{}, errors.New("checker context limit exceeded")
	}
	afterSnapshot, err := makeCountReceipt(l, cap, snapshot, key, count)
	if err != nil || afterSnapshot.pagesHash != before.pagesHash {
		return countReceipt{}, errors.New("checker snapshot changed during counting")
	}
	after, err := makeCountReceipt(l, cap, pages, key, count)
	if err != nil {
		return countReceipt{}, err
	}
	if after.pagesHash != before.pagesHash {
		return countReceipt{}, errors.New("checker pages changed during counting")
	}
	return after, nil
}

func runChecker(ctx context.Context, l *ledger, cap registry.OCRCap, pages []Page, receipt countReceipt, key checkerKey, termsID, termsDigest string, maxUSD int64, retryFailed bool, clock func() time.Time, provider func(context.Context, []Page) ([]byte, ClaudeUsage, error)) ([]byte, ClaudeUsage, error) {
	if clock == nil {
		return nil, ClaudeUsage{}, errors.New("invalid checker invocation")
	}
	if err := ctx.Err(); err != nil {
		return nil, ClaudeUsage{}, err
	}
	keyDigest, err := key.digest()
	if err != nil || key.Terms != termsDigest || termsID == "" {
		return nil, ClaudeUsage{}, errors.New("checker bundle key mismatch")
	}
	if _, checkErr := makeCountReceipt(l, cap, pages, key, 1); checkErr != nil {
		return nil, ClaudeUsage{}, checkErr
	}
	snapshot := clonePages(pages)
	cached, cachedUsage, found, resumeErr := resumeChecker(l, cap, key, snapshot)
	if found || resumeErr != nil {
		return cached, cachedUsage, resumeErr
	}
	if provider == nil {
		return nil, ClaudeUsage{}, errors.New("missing checker provider")
	}
	if policyErr := checkRetryPolicy(l, cap, key, retryFailed); policyErr != nil {
		return nil, ClaudeUsage{}, policyErr
	}
	current, err := makeCountReceipt(l, cap, snapshot, key, receipt.tokens)
	if err != nil || current != receipt {
		return nil, ClaudeUsage{}, errors.New("checker count does not match pages")
	}
	retryToken, retryNeeded, err := retryState(l, cap, key)
	if err != nil {
		return nil, ClaudeUsage{}, err
	}
	id, err := l.begin("claude", cap, termsID, termsDigest, clock(), maxUSD, pageIdentity{CheckKey: keyDigest, InputDigest: hex.EncodeToString(receipt.pagesHash[:])})
	if err != nil {
		return nil, ClaudeUsage{}, err
	}
	if retryFailed && retryNeeded {
		if l.retries == nil {
			l.retries = map[string]bool{}
		}
		l.retries[retryToken] = true
	}
	scoped := withCheckerScope(ctx, l, cap, id, keyDigest, hashReceipt(receipt))
	data, usage, sendErr := provider(scoped, snapshot)
	sent := false
	for _, record := range l.records {
		if record.Kind == "send" && record.Operation == "checker" && record.Parent == id {
			sent = true
			break
		}
	}
	if !wasDelivered(scoped, "checker") {
		notSentErr := l.append(ledgerRecord{Kind: "not_sent", ID: id, At: clock().UTC().Format(time.RFC3339Nano)})
		return nil, usage, errors.Join(notSentErr, errors.New("checker request not sent"))
	}
	if !sent {
		return nil, usage, errors.New("checker send has no audit")
	}
	if !usage.Final {
		return nil, usage, errors.New("checker usage is uncertain")
	}
	snapshotAfter, snapshotErr := makeCountReceipt(l, cap, snapshot, key, receipt.tokens)
	originalAfter, originalErr := makeCountReceipt(l, cap, pages, key, receipt.tokens)
	failure := ""
	var validated *validatedCheck
	switch {
	case snapshotErr != nil || originalErr != nil || snapshotAfter != receipt || originalAfter != receipt:
		failure = "checker_error"
	case usage.CacheRead != 0 || usage.CacheCreation != 0:
		failure = "unexpected_cache"
	case sendErr != nil:
		failure = "checker_error"
	default:
		result, validateErr := validateCheckResponse(data, snapshot)
		if validateErr != nil {
			failure = "invalid_result"
		} else {
			validated = &result
		}
	}
	if _, saveErr := saveCheckEvidence(l, id, key, receipt, snapshot, usage, validated, failure, clock()); saveErr != nil {
		return nil, usage, saveErr
	}
	if failure == "unexpected_cache" {
		return nil, usage, errors.New("unexpected checker cache usage")
	}
	if completeErr := l.complete(id, usage.Input, usage.Output, clock()); completeErr != nil {
		return nil, usage, completeErr
	}
	if failure != "" {
		return nil, usage, errors.New("checker result rejected")
	}
	result, err := encodeValidatedCheck(*validated)
	return result, usage, err
}
