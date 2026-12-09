package batchapi

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

func CaptureFromResponse(intentID, captureID, operation, account string, raw RawResponse) ResponseCapture {
	body := raw.Body
	if body == nil {
		body = []byte{}
	}
	return ResponseCapture{IntentID: intentID, CaptureID: captureID, Operation: operation, AccountFingerprint: account, Status: raw.Status, Body: body, ReadComplete: raw.ReadComplete, ReadErrorClass: raw.ReadErrorClass, RequestID: raw.RequestID, BodyTooLarge: raw.BodyTooLarge}
}

func RequireEvidenceContract(version2 bool, captures []ResponseCapture) error {
	if version2 {
		return nil
	}
	for _, c := range captures {
		if !c.Historical {
			return contractError(CodeGateMissing, "version-2 evidence exists without a gate")
		}
	}
	return nil
}

func (i *Invocation) ReadOnly() bool { return i.mode == InvocationReadOnly }

func (i *Invocation) ReadTx(ctx context.Context, db TxStarter, fn func(pgx.Tx) error) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin read-only transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if _, err = tx.Exec(ctx, `SET TRANSACTION READ ONLY`); err != nil {
		return fmt.Errorf("make the transaction read-only: %w", err)
	}
	return fn(tx)
}
