package ocr

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

type deliveryState struct {
	vision  atomic.Bool
	checker atomic.Bool
}

type ledgerScopeKey struct{}
type ledgerScope struct {
	ledger          *ledger
	cap             registry.OCRCap
	parent          string
	checkKey        string
	inputDigest     string
	delivery        *deliveryState
	pageImage       string
	beginPaid       func(time.Time) (string, error)
	sendID          string
	preflightID     string
	openaiIdentity  identitySnapshot
	openaiKeyDigest [32]byte
	openaiPreflight bool
}

func withLedgerScope(ctx context.Context, l *ledger, cap registry.OCRCap, parent string, checkKeys ...string) context.Context {
	key := ""
	if len(checkKeys) == 1 {
		key = checkKeys[0]
	}
	return context.WithValue(ctx, ledgerScopeKey{}, &ledgerScope{ledger: l, cap: cap, parent: parent, checkKey: key, delivery: &deliveryState{}})
}
func withCheckerScope(ctx context.Context, l *ledger, cap registry.OCRCap, parent, key, input string) context.Context {
	return context.WithValue(ctx, ledgerScopeKey{}, &ledgerScope{ledger: l, cap: cap, parent: parent, checkKey: key, inputDigest: input, delivery: &deliveryState{}})
}

func markDelivery(ctx context.Context, operation string) {
	if ctx == nil {
		return
	}
	scope, ok := ctx.Value(ledgerScopeKey{}).(*ledgerScope)
	if !ok || scope.delivery == nil {
		return
	}
	switch operation {
	case "vision":
		scope.delivery.vision.Store(true)
	case "checker", "openai_checker":
		scope.delivery.checker.Store(true)
	}
}
func wasDelivered(ctx context.Context, operation string) bool {
	if ctx == nil {
		return false
	}
	scope, ok := ctx.Value(ledgerScopeKey{}).(*ledgerScope)
	if !ok || scope.delivery == nil {
		return false
	}
	switch operation {
	case "vision":
		return scope.delivery.vision.Load()
	case "checker":
		return scope.delivery.checker.Load()
	}
	return false
}

func recordSend(ctx context.Context, operation, termsID, termsDigest string, at time.Time, required bool) error {
	if ctx == nil {
		if required {
			return errors.New("OCR send requires a locked ledger")
		}
		return nil
	}
	scope, ok := ctx.Value(ledgerScopeKey{}).(*ledgerScope)
	if !ok || scope.ledger == nil {
		if required {
			return errors.New("OCR send requires a locked ledger")
		}
		return nil
	}
	if (operation == "vision" || operation == "checker") && scope.parent == "" && scope.beginPaid != nil {
		id, err := scope.beginPaid(at)
		if err != nil {
			return err
		}
		scope.parent = id
		scope.sendID = ""
	}
	key := scope.checkKey
	input := scope.inputDigest
	if scope.parent != "" {
		attempts, err := scope.ledger.attempts()
		if err != nil {
			return err
		}
		parent, exists := attempts[scope.parent]
		if !exists {
			return errors.New("missing OCR send parent")
		}
		if parent.record.Kind == "claude" || parent.record.Kind == "openai" {
			if key != "" && key != parent.record.CheckKey {
				return errors.New("checker audit key mismatch")
			}
			key = parent.record.CheckKey
			if input != "" && input != parent.record.InputDigest {
				return errors.New("checker audit input mismatch")
			}
			input = parent.record.InputDigest
			if operation == "checker" {
				scope.preflightID = parent.record.PreflightID
			}
		}
	}
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return errors.New("cannot generate OCR send ID")
	}
	preflightID := ""
	if operation == "count" || operation == "checker" {
		preflightID = scope.preflightID
	}
	record := ledgerRecord{Kind: "send", ID: hex.EncodeToString(random), Parent: scope.parent, Operation: operation, CheckKey: key, InputDigest: input, PreflightID: preflightID, Code: scope.cap.Code, Version: scope.cap.Version, PDF: scope.cap.SourceSHA256, TermsID: termsID, TermsDigest: termsDigest, At: at.UTC().Format(time.RFC3339Nano)}
	switch operation {
	case "preflight":
		record.SwitchedAfterSHA256 = switchBinding(scope.ledger.records, scope.ledger.runID, termsID)
	case "count", "checker":
		record.SwitchedAfterSHA256 = preflightBinding(scope.ledger.records, preflightID)
	}
	if err := scope.ledger.appendOne(record); err != nil {
		return err
	}
	scope.sendID = record.ID
	return nil
}
func (c *Client) checkCheckerInput(ctx context.Context, pages []Page) error {
	if ctx == nil {
		if c.requireAudit {
			return errors.New("missing checker ledger scope")
		}
		return nil
	}
	scope, ok := ctx.Value(ledgerScopeKey{}).(*ledgerScope)
	if !ok || scope.ledger == nil {
		if c.requireAudit {
			return errors.New("missing checker ledger scope")
		}
		return nil
	}
	digest, err := pageSetHash(pages)
	if err != nil {
		return err
	}
	if !validHex(scope.checkKey, 64) || !validHex(scope.inputDigest, 64) || hex.EncodeToString(digest[:]) != scope.inputDigest {
		return errors.New("checker request does not match counted pages")
	}
	if scope.parent != "" {
		attempts, err := scope.ledger.attempts()
		if err != nil {
			return err
		}
		attempt, ok := attempts[scope.parent]
		if !ok || attempt.record.Kind != "claude" || attempt.record.CheckKey != scope.checkKey || attempt.record.InputDigest != scope.inputDigest || attempt.finished || attempt.cancelled {
			return errors.New("checker request does not match reservation")
		}
	}
	return nil
}

func (c *Client) checkVisionInput(ctx context.Context, digest string) error {
	if ctx == nil {
		if c.requireAudit {
			return errors.New("missing Vision ledger scope")
		}
		return nil
	}
	scope, ok := ctx.Value(ledgerScopeKey{}).(*ledgerScope)
	if !ok || scope.ledger == nil {
		if c.requireAudit {
			return errors.New("missing Vision ledger scope")
		}
		return nil
	}
	if scope.parent == "" && scope.beginPaid != nil {
		if scope.pageImage != digest {
			return errors.New("vision request does not match page")
		}
		return nil
	}
	attempts, err := scope.ledger.attempts()
	if err != nil {
		return err
	}
	attempt, ok := attempts[scope.parent]
	if !ok || attempt.record.Kind != "vision" || attempt.record.Image != digest || attempt.finished || attempt.cancelled {
		return errors.New("vision request does not match debit")
	}
	return nil
}

func (c *Client) checkScope(ctx context.Context) error {
	if !c.requireAudit {
		return nil
	}
	if ctx == nil || c.capRegistry == nil {
		return errors.New("missing approved OCR cap")
	}
	scope, ok := ctx.Value(ledgerScopeKey{}).(*ledgerScope)
	if !ok || scope.ledger == nil {
		return errors.New("OCR send requires a locked ledger")
	}
	approved, err := c.capRegistry.OCRCapFor(scope.cap.Code, scope.cap.Version, scope.cap.SourceSHA256, c.capRegistry.ParserTable)
	if err != nil {
		return errors.New("missing approved OCR cap")
	}
	approvedUSD, e1 := approved.ClaudeMicroUSD()
	requestedUSD, e2 := scope.cap.ClaudeMicroUSD()
	if e1 != nil || e2 != nil || scope.cap.ApprovedOn != approved.ApprovedOn || scope.cap.VisionRequests <= 0 || scope.cap.VisionRequests > approved.VisionRequests || requestedUSD > approvedUSD {
		return errors.New("OCR cap exceeds approval")
	}
	if scope.ledger.lock == nil || scope.ledger.file == nil || scope.ledger.failed {
		return errors.New("OCR send requires a locked ledger")
	}
	scope.ledger.registry = c.capRegistry
	return nil
}

func (c *Client) auditSend(ctx context.Context, operation string) error {
	if err := c.checkScope(ctx); err != nil {
		return err
	}
	if ctx == nil && !c.requireAudit {
		return nil
	}
	termsID := claudeTermsID
	if operation == "openai_preflight" || operation == "openai_checker" {
		termsID = openAITermsID
		if operation == "openai_preflight" {
			operation = "preflight"
		} else {
			operation = "checker"
		}
	}
	if operation == "vision" {
		termsID = googleTermsID
	}
	terms, ok := c.terms[termsID]
	if !ok {
		return errors.New("missing OCR terms")
	}
	data, err := json.Marshal(terms)
	if err != nil {
		return errors.New("cannot encode OCR terms")
	}
	return recordSend(ctx, operation, termsID, hashLine(data), c.now(), c.requireAudit)
}

func (c *Client) recordBodyApproval(ctx context.Context) error {
	if ctx == nil {
		if c.requireAudit {
			return errors.New("missing OCR send scope")
		}
		return nil
	}
	scope, ok := ctx.Value(ledgerScopeKey{}).(*ledgerScope)
	if !ok || scope.ledger == nil {
		if c.requireAudit {
			return errors.New("missing OCR send scope")
		}
		return nil
	}
	for i := len(scope.ledger.records) - 1; i >= 0; i-- {
		send := scope.ledger.records[i]
		if send.Kind == "send" && send.ID == scope.sendID {
			if send.Operation == "oauth" {
				return errors.New("OAuth cannot have body approval")
			}
			return scope.ledger.appendOne(ledgerRecord{Kind: "body_approved", Parent: send.ID, TermsDigest: send.TermsDigest, At: c.now().UTC().Format(time.RFC3339Nano)})
		}
	}
	return errors.New("missing OCR send intent")
}

func recordPreflightOK(ctx context.Context, at time.Time, required bool) error {
	if ctx == nil {
		if required {
			return errors.New("missing preflight scope")
		}
		return nil
	}
	scope, ok := ctx.Value(ledgerScopeKey{}).(*ledgerScope)
	if !ok || scope.ledger == nil {
		if required {
			return errors.New("missing preflight scope")
		}
		return nil
	}
	if err := scope.ledger.appendOne(ledgerRecord{Kind: "preflight_ok", Parent: scope.sendID, SwitchedAfterSHA256: preflightBinding(scope.ledger.records, scope.sendID), At: at.UTC().Format(time.RFC3339Nano)}); err != nil {
		return err
	}
	scope.preflightID = scope.sendID
	return nil
}
