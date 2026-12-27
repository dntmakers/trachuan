package ocr

import (
	"context"
	"encoding/json"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenAIDebit_SharedCap(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, prior string
		legacy      bool
		lower       bool
		accept      bool
		forged      bool
	}{
		{"priced charge", "priced", false, false, false, false},
		{"unpriced reserve", "unpriced", false, false, false, false},
		{"lowered max", "", false, true, false, false},
		{"legacy cap", "", true, false, true, false},
		{"shared cap", "", false, false, true, false},
		{"forged terms", "", false, false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
			err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 0, false, func() time.Time { return *now }, client)
			if err == nil || !strings.Contains(err.Error(), "checker reservation exceeds cap") {
				t.Fatalf("prepare Vision: %v", err)
			}
			if !tc.legacy {
				cap.CheckerUSD, cap.ClaudeUSD = cap.ClaudeUSD, ""
			}
			reg = testCapRegistry(cap)
			reg.OCRProviderTerms = client.terms
			l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = l.Close() }()
			if tc.prior != "" {
				terms := strings.Repeat("b", 64)
				id, beginErr := testBegin(l, "claude", cap, "checker", terms, *now, 4640000, pageIdentity{CheckKey: strings.Repeat("e", 64), InputDigest: strings.Repeat("f", 64)})
				if beginErr != nil {
					t.Fatal(beginErr)
				}
				if err = testPaidSend(withLedgerScope(context.Background(), l, cap, id), "checker", "checker", terms, *now); err != nil {
					t.Fatal(err)
				}
				if tc.prior == "priced" {
					storeFailureEvidence(t, l, id, 1000000, 0)
					if err = l.complete(id, 1000000, 0, *now); err != nil {
						t.Fatal(err)
					}
				} else {
					storeFailureEvidence(t, l, id, math.MaxInt64, 0)
					seq, seqErr := l.beginWriteSequence()
					if seqErr != nil {
						t.Fatal(seqErr)
					}
					if err = seq.unpriced(id, *now); err != nil {
						t.Fatal(err)
					}
				}
				if err = l.Close(); err != nil {
					t.Fatal(err)
				}
				l, err = openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
				if err != nil {
					t.Fatal(err)
				}
			}
			l.registry = reg
			visionKey := filepath.Base(onlyVisionBundle(t, work))
			vision, err := readBundle(work, "vision", visionKey)
			if err != nil {
				t.Fatal(err)
			}
			pages, err := loadCheckPages(work, visionKey, vision)
			if err != nil {
				t.Fatal(err)
			}
			activation := activationFixture(t)
			activation.PageCount = int64(len(pages))
			digest, err := writeOpenAIActivation(work, activation)
			if err != nil {
				t.Fatal(err)
			}
			terms, err := json.Marshal(reg.OCRProviderTerms[openAITermsID])
			if err != nil {
				t.Fatal(err)
			}
			termsDigest := hashLine(terms)
			if tc.forged {
				termsDigest = strings.Repeat("c", 64)
			}
			key := checkerKey{VisionManifest: hashLine(vision.Manifest), Recipe: activation.RecipeSHA256, Terms: termsDigest}
			debit, err := makeOpenAIDebit(work, pages, key, digest)
			if err != nil {
				t.Fatal(err)
			}
			ctx := withCheckerScope(context.Background(), l, cap, "", debit.CheckKey, debit.InputDigest)
			if err = recordSend(ctx, "preflight", openAITermsID, key.Terms, *now, true); err != nil {
				t.Fatal(err)
			}
			if err = recordPreflightOK(ctx, *now, true); err != nil {
				t.Fatal(err)
			}
			identity := pageIdentity{CheckKey: debit.CheckKey, InputDigest: debit.InputDigest, PreflightID: ctx.Value(ledgerScopeKey{}).(*ledgerScope).preflightID, OpenAIKey: key, OpenAIVisionKey: visionKey, OpenAIDebit: debit}
			maxUSD := int64(4640000)
			if tc.lower {
				maxUSD = debit.Reserved - 1
			}
			_, err = l.begin("openai", cap, openAITermsID, key.Terms, *now, maxUSD, identity)
			if (err == nil) != tc.accept {
				t.Fatalf("admission = %v", err)
			}
		})
	}
}
