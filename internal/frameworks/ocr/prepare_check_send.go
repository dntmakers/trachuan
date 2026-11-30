package ocr

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"path/filepath"
	"strconv"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/releaseverify"
)

func prepareMissingCheck(ctx context.Context, l *ledger, visionKey string, vision bundleContents, reg *registry.Registry, cap registry.OCRCap, key checkerKey, maxPages int, maxUSD int64, retry bool, clock func() time.Time, client *Client) (string, error) {
	pages, err := loadCheckPages(l.work, visionKey, vision)
	if err != nil {
		return "", err
	}
	if err = l.reconcilePublishedEvidence(clock()); err != nil {
		return "", err
	}
	_, openAIRecipe, err := encodeOpenAICheckerRecipe()
	if err != nil {
		return "", err
	}
	if key.Recipe == openAIRecipe {
		return prepareOpenAICheck(ctx, l, visionKey, reg, cap, key, pages, maxPages, maxUSD, retry, clock, client)
	}
	_, _, found, err := resumeChecker(l, cap, key, pages)
	if err != nil {
		return "", err
	}
	if found {
		return successfulCheckAttempt(l, cap, key)
	}
	if err = checkRetryPolicy(l, cap, key, pages, retry); err != nil {
		return "", err
	}
	if maxPages <= 0 {
		return "", errors.New("invalid OCR debit limits")
	}
	attempts, err := l.attempts()
	if err != nil {
		return "", err
	}
	if err = l.checkDebitBudget("claude", cap, clock(), maxUSD, pageIdentity{MaxVision: maxPages}, attempts); err != nil {
		return "", err
	}
	if client == nil {
		client, err = NewClient(reg)
		if err != nil {
			return "", err
		}
	}
	scoped := withDebitLimits(ctx, maxPages, maxUSD)
	receipt, err := runCount(scoped, l, cap, pages, key, retry, clock, client.CountTokens)
	if err != nil {
		return "", err
	}
	_, _, err = runChecker(scoped, l, cap, pages, receipt, key, claudeTermsID, key.Terms, maxUSD, retry, clock, func(ctx context.Context, pages []Page) ([]byte, ClaudeUsage, error) {
		return client.claudeRequest(ctx, pages, true)
	})
	if err != nil {
		return "", err
	}
	return successfulCheckAttempt(l, cap, key)
}

func loadCheckPages(work, visionKey string, vision bundleContents) ([]Page, error) {
	if len(vision.Pages) == 0 || len(vision.Pages) > maxPages || len(vision.Pages) != len(vision.Vision.Images) {
		return nil, errors.New("invalid checker pages")
	}
	total := int64(0)
	for i, row := range vision.Pages {
		size := vision.Vision.Images[i].Size
		if size <= 0 || size > maxPageBytes || !validPageText(row.Text) {
			return nil, errors.New("invalid checker page")
		}
		total += int64(base64.StdEncoding.EncodedLen(int(size)) + len(row.Text))
		if total > maxCheckerWireBytes {
			return nil, errors.New("checker request exceeds limit")
		}
	}
	dir, err := releaseverify.OpenPrivateDirectory(filepath.Join(work, "ocr", "vision", visionKey, "images"))
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	pages := make([]Page, len(vision.Pages))
	for i, row := range vision.Pages {
		pages[i].Text = row.Text
		err = verifyBundleMember(dir, strconv.Itoa(i+1)+".jpg", vision.Vision.Images[i], maxPageBytes, func(r io.Reader) error {
			var readErr error
			pages[i].Image, readErr = io.ReadAll(r)
			return readErr
		})
		if err != nil {
			return nil, err
		}
	}
	return pages, nil
}

var errCheckerSuccessMissing = errors.New("checker success missing")

func successfulCheckAttempt(l *ledger, cap registry.OCRCap, key checkerKey) (string, error) {
	digest, err := key.digest()
	if err != nil {
		return "", err
	}
	attempts, err := l.attempts()
	if err != nil {
		return "", err
	}
	id := ""
	for _, a := range attempts {
		if (a.record.Kind == "claude" || a.record.Kind == "openai") && a.record.Code == cap.Code && a.record.Version == cap.Version && a.record.PDF == cap.SourceSHA256 && a.record.CheckKey == digest && a.state == stateSucceeded && !a.superseded {
			if id != "" {
				return "", errors.New("duplicate checker success")
			}
			id = a.record.ID
		}
	}
	if id == "" {
		return "", errCheckerSuccessMissing
	}
	return id, nil
}
