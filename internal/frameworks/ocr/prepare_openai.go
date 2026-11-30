package ocr

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func prepareOpenAICheck(ctx context.Context, l *ledger, visionKey string, reg *registry.Registry, cap registry.OCRCap, key checkerKey, pages []Page, maxPages int, maxUSD int64, retry bool, clock func() time.Time, client *Client) (string, error) {
	if id, err := successfulCheckAttempt(l, cap, key); err == nil {
		return id, nil
	} else if !errors.Is(err, errCheckerSuccessMissing) {
		return "", err
	}
	if maxPages <= 0 {
		return "", errors.New("invalid OCR debit limits")
	}
	if err := checkRetryPolicy(l, cap, key, pages, retry); err != nil {
		return "", err
	}
	if _, err := l.checkerOverrunApproval(cap); err != nil {
		return "", err
	}
	activation, err := findOpenAIActivation(l.work, key.Recipe, len(pages), "")
	if err != nil {
		return "", err
	}
	debit, err := makeOpenAIDebit(l.work, pages, key, activation)
	if err != nil {
		return "", err
	}
	attempts, err := l.attempts()
	if err != nil {
		return "", err
	}
	if err = l.checkDebitBudget("openai", cap, clock(), maxUSD, pageIdentity{MaxVision: maxPages, Reserved: debit.Reserved}, attempts); err != nil {
		return "", err
	}
	if client == nil {
		client = newOCRClient(reg, "")
	}
	apiKey := os.Getenv("OPENAI_API_KEY")
	scoped := withCheckerScope(withDebitLimits(ctx, maxPages, maxUSD), l, cap, "", debit.CheckKey, debit.InputDigest)
	if err = client.openaiPreflight(scoped, apiKey); err != nil {
		return "", err
	}
	scope := scoped.Value(ledgerScopeKey{}).(*ledgerScope)
	activation, err = findOpenAIActivation(l.work, key.Recipe, len(pages), openAIIdentityHash(scope.openaiIdentity))
	if err != nil {
		return "", err
	}
	debit, err = makeOpenAIDebit(l.work, pages, key, activation)
	if err != nil {
		return "", err
	}
	if err = l.checkDebitBudget("openai", cap, clock(), maxUSD, pageIdentity{MaxVision: maxPages, Reserved: debit.Reserved}, attempts); err != nil {
		return "", err
	}
	identity := pageIdentity{CheckKey: debit.CheckKey, InputDigest: debit.InputDigest, PreflightID: scope.preflightID, OpenAIKey: key, OpenAIVisionKey: visionKey, OpenAIDebit: debit, RetryAllowed: retry, MaxVision: maxPages}
	id, err := l.begin("openai", cap, openAITermsID, key.Terms, clock(), maxUSD, identity)
	if err != nil {
		return "", err
	}
	scope.parent = id
	if err = client.openaiSend(scoped, apiKey, pages); err != nil {
		return "", err
	}
	return successfulCheckAttempt(l, cap, key)
}

func findOpenAIActivation(work, recipe string, count int, identity string) (string, error) {
	entries, err := os.ReadDir(filepath.Join(work, "ocr", "activation"))
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		digest := strings.TrimSuffix(name, ".json")
		if !validHex(digest, 64) {
			return "", errors.New("invalid OpenAI activation filename")
		}
		activation, readErr := readOpenAIActivation(work, digest)
		if readErr != nil {
			return "", readErr
		}
		if activation.RecipeSHA256 == recipe && activation.PageCount == int64(count) && (identity == "" || activation.IdentitySHA256 == identity) {
			return digest, nil
		}
	}
	return "", errors.New("matching OpenAI activation missing")
}
