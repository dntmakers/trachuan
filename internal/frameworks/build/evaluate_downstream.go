package build

import (
	"bytes"
	"context"
	"fmt"

	"danny.vn/trachuan/internal/frameworks/downstream"
	"github.com/jackc/pgx/v5"
)

type restoredInspection struct {
	edges         RestoredEdgesResult
	downstream    DownstreamCheckResult
	identityBytes []byte
	changesBytes  []byte
}

type restoredInspector func(context.Context, *pgx.Conn, databaseInputs, buildManifest, []byte, []byte, *downstream.Identity, *buildDownstreamPrevious, string) (restoredInspection, error)

func resolveRestoredInspector(inspect restoredInspector) restoredInspector {
	if inspect != nil {
		return inspect
	}
	return inspectRestoredDatabase
}

func inspectRestoredDatabase(ctx context.Context, conn *pgx.Conn, data databaseInputs, built buildManifest, buildIDBytes, buildChBytes []byte, previous *downstream.Identity, binding *buildDownstreamPrevious, rel string) (restoredInspection, error) {
	if conn == nil {
		return restoredInspection{}, fmt.Errorf("database connection unavailable")
	}
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return restoredInspection{}, hide("begin restored evaluation inspection", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	edgesResult, err := verifyRestoredEdgesTx(ctx, tx, data)
	if err != nil {
		return restoredInspection{}, err
	}
	projected, err := downstream.ProjectWithTable(ctx, tx, rel, data.parserTable)
	if err != nil {
		return restoredInspection{}, hide("project restored downstream identity", err)
	}
	if err = tx.Commit(ctx); err != nil {
		return restoredInspection{}, hide("finish restored evaluation inspection", err)
	}
	downResult, idBytes, chBytes, err := verifyEvaluatedDownstream(projected, previous, binding, built, buildIDBytes, buildChBytes)
	if err != nil {
		return restoredInspection{}, err
	}
	return restoredInspection{
		edges:         edgesResult,
		downstream:    downResult,
		identityBytes: idBytes,
		changesBytes:  chBytes,
	}, nil
}

func verifyEvaluatedDownstream(current downstream.Identity, previous *downstream.Identity, binding *buildDownstreamPrevious, built buildManifest, buildIDBytes, buildChBytes []byte) (DownstreamCheckResult, []byte, []byte, error) {
	if built.Downstream == nil || built.Downstream.Version != downstream.FormatVersion {
		return DownstreamCheckResult{}, nil, nil, staticEvaluationError("evaluated downstream version mismatch")
	}
	if !equalDownstreamPrevious(built.Downstream.Previous, binding) {
		return DownstreamCheckResult{}, nil, nil, staticEvaluationError("evaluated downstream previous mismatch")
	}
	idBytes, chBytes, err := encodeDownstreamFiles(previous, binding, current)
	if err != nil {
		return DownstreamCheckResult{}, nil, nil, err
	}
	if !bytes.Equal(idBytes, buildIDBytes) {
		return DownstreamCheckResult{}, nil, nil, staticEvaluationError("evaluated downstream identity mismatch")
	}
	if !bytes.Equal(chBytes, buildChBytes) {
		return DownstreamCheckResult{}, nil, nil, staticEvaluationError("evaluated downstream changes mismatch")
	}
	return DownstreamCheckResult{
		Version:        downstream.FormatVersion,
		IdentitySHA256: digest(idBytes),
		ChangesSHA256:  digest(chBytes),
		Previous:       cloneDownstreamPrevious(binding),
		Pass:           true,
	}, idBytes, chBytes, nil
}

func equalDownstreamPrevious(a, b *buildDownstreamPrevious) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func cloneDownstreamPrevious(p *buildDownstreamPrevious) *DownstreamPrevious {
	if p == nil {
		return nil
	}
	copyValue := *p
	return &copyValue
}
