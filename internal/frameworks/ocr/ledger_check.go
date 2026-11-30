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
	if err := l.reconcilePublishedEvidence(clock()); err != nil {
		return countReceipt{}, err
	}
	if _, err := l.checkerOverrunApproval(cap); err != nil {
		return countReceipt{}, err
	}
	if err := checkRetryPolicy(l, cap, key, pages, retryFailed); err != nil {
		return countReceipt{}, err
	}
	attempts, err := l.attempts()
	if err != nil {
		return countReceipt{}, err
	}
	keyDigest, err := key.digest()
	if err != nil {
		return countReceipt{}, err
	}
	for _, attempt := range attempts {
		if attempt.record.Kind == "claude" && attempt.record.Code == cap.Code && attempt.record.Version == cap.Version && attempt.record.PDF == cap.SourceSHA256 && attempt.record.CheckKey == keyDigest && (attempt.state == stateInFlight || attempt.state == stateUncertain || attempt.state == stateSucceeded) {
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
	if len(l.records) != beforeSends+5 || l.records[beforeSends].Kind != "send" || l.records[beforeSends].Operation != "preflight" || l.records[beforeSends+1].Kind != "body_approved" || l.records[beforeSends+2].Kind != "preflight_ok" || l.records[beforeSends+3].Kind != "send" || l.records[beforeSends+3].Operation != "count" || l.records[beforeSends+3].TermsDigest != key.Terms || l.records[beforeSends+4].Kind != "body_approved" {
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
	limits, err := resolveDebitLimits(ctx, cap.VisionRequests, maxUSD)
	if err != nil {
		return nil, ClaudeUsage{}, err
	}
	if reconcileErr := l.reconcilePublishedEvidence(clock()); reconcileErr != nil {
		return nil, ClaudeUsage{}, reconcileErr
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
	if policyErr := checkRetryPolicy(l, cap, key, pages, retryFailed); policyErr != nil {
		return nil, ClaudeUsage{}, policyErr
	}
	current, err := makeCountReceipt(l, cap, snapshot, key, receipt.tokens)
	if err != nil || current != receipt {
		return nil, ClaudeUsage{}, errors.New("checker count does not match pages")
	}
	scoped := withCheckerScope(ctx, l, cap, "", keyDigest, hashReceipt(receipt))
	scope := scoped.Value(ledgerScopeKey{}).(*ledgerScope)
	scope.beginPaid = func(at time.Time) (string, error) {
		id, beginErr := l.begin("claude", cap, termsID, termsDigest, at, limits.maxUSD, pageIdentity{CheckKey: keyDigest, InputDigest: hex.EncodeToString(receipt.pagesHash[:]), PreflightID: scope.preflightID, RetryAllowed: retryFailed, MaxVision: limits.maxPages})
		return id, beginErr
	}
	data, usage, sendErr := provider(scoped, snapshot)
	id := scope.parent
	if id == "" {
		return nil, usage, errors.Join(sendErr, errors.New("checker request not sent"))
	}
	sent := false
	for _, record := range l.records {
		if record.Kind == "send" && record.Operation == "checker" && record.Parent == id {
			sent = true
			break
		}
	}
	if !wasDelivered(scoped, "checker") {
		notSentErr := l.appendOne(ledgerRecord{Kind: "not_sent", ID: id, Parent: scope.sendID, At: clock().UTC().Format(time.RFC3339Nano)})
		return nil, usage, errors.Join(notSentErr, errors.New("checker request not sent"))
	}
	if !sent {
		return nil, usage, errors.New("checker send has no audit")
	}
	if errors.Is(sendErr, errCheckerProviderRefusal) {
		return nil, usage, settleProviderRefusal(l, id, clock())
	}
	if !usage.Final {
		if appendErr := l.appendOne(ledgerRecord{Kind: "uncertain", ID: id, At: clock().UTC().Format(time.RFC3339Nano)}); appendErr != nil {
			return nil, usage, appendErr
		}
		return nil, usage, errors.New("checker usage is uncertain")
	}
	snapshotAfter, snapshotErr := makeCountReceipt(l, cap, snapshot, key, receipt.tokens)
	originalAfter, originalErr := makeCountReceipt(l, cap, pages, key, receipt.tokens)
	failure := ""
	pricedCost, pricingErr := checkerCost(usage.Input, usage.Output)
	var validated *validatedCheck
	switch {
	case snapshotErr != nil || originalErr != nil || snapshotAfter != receipt || originalAfter != receipt:
		failure = "checker_error"
	case usage.CacheRead != 0 || usage.CacheCreation != 0:
		failure = "unexpected_cache"
	case pricingErr != nil:
		failure = "unpriced_usage"
	case sendErr != nil:
		failure = "checker_error"
	default:
		var result validatedCheck
		var validateErr error
		if usage.tree != nil {
			result, validateErr = validateCheckResponseFromProvider(usage.tree, snapshot)
		} else {
			result, validateErr = validateCheckResponse(data, snapshot)
		}
		if validateErr != nil {
			failure = "invalid_result"
		} else {
			validated = &result
		}
	}
	sequence, err := l.beginWriteSequence()
	if err != nil {
		return nil, usage, err
	}
	if _, saveErr := sequence.saveCheckEvidence(id, key, receipt, snapshot, usage, validated, failure, clock()); saveErr != nil {
		return nil, usage, saveErr
	}
	if failure == "unexpected_cache" || failure == "unpriced_usage" {
		if unpricedErr := sequence.unpriced(id, clock()); unpricedErr != nil {
			return nil, usage, unpricedErr
		}
		return nil, usage, errors.New("unexpected checker cache usage")
	}
	if completeErr := sequence.complete(id, usage.Input, usage.Output, clock()); completeErr != nil {
		return nil, usage, completeErr
	}
	if pricedCost > claudeReservation {
		return nil, usage, errors.New("checker usage exceeded reservation")
	}
	if failure != "" {
		return nil, usage, errors.New("checker result rejected")
	}
	result, err := encodeValidatedCheck(*validated)
	return result, usage, err
}
