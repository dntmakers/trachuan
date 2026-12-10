-- name: ListOCRCheckSubmissionAttempts :many
SELECT * FROM ocr_check_attempt WHERE submission_id = $1 ORDER BY id;

-- name: InsertOCRCheckBatchReplay :exec
INSERT INTO ocr_check_batch_replay (submission_id, attempt_ids, account_fingerprint)
VALUES ($1, $2, $3);

-- name: GetOCRCheckBatchReplay :many
SELECT * FROM ocr_check_batch_replay WHERE submission_id = $1;

-- name: LockOCRCheckBatchReplay :one
SELECT * FROM ocr_check_batch_replay WHERE submission_id = $1 FOR UPDATE;

-- name: ListOCRCheckBatchReplays :many
SELECT * FROM ocr_check_batch_replay ORDER BY submission_id;

-- name: SetOCRCheckBatchCreateCapture :execrows
UPDATE ocr_check_batch_replay SET create_capture_id = sqlc.arg(create_capture_id)::text
WHERE submission_id = sqlc.arg(submission_id) AND create_capture_id IS NULL;

-- name: SetOCRCheckBatchCandidate :execrows
UPDATE ocr_check_batch_replay SET candidate_job_id = sqlc.arg(candidate_job_id)::text
WHERE submission_id = sqlc.arg(submission_id) AND binding_pending AND candidate_job_id IS NULL;

-- name: RecordOCRCheckBatchReceipt :execrows
UPDATE ocr_check_batch_replay
SET provider_job_id = sqlc.arg(provider_job_id)::text, provider_created_at = sqlc.arg(provider_created_at)::timestamptz,
    processing_status = sqlc.arg(processing_status)::text, binding_pending = false, candidate_job_id = NULL
WHERE submission_id = sqlc.arg(submission_id) AND binding_pending;

-- name: AdvanceOCRCheckBatchSnapshot :execrows
UPDATE ocr_check_batch_replay
SET processing_status = sqlc.arg(processing_status)::text,
    last_processed_get_sequence = sqlc.arg(get_sequence)::bigint, last_applied_get_sequence = sqlc.arg(get_sequence)::bigint
WHERE submission_id = sqlc.arg(submission_id) AND NOT binding_pending AND last_processed_get_sequence = sqlc.arg(get_sequence)::bigint - 1;

-- name: AdvanceOCRCheckBatchProcessed :execrows
UPDATE ocr_check_batch_replay SET last_processed_get_sequence = sqlc.arg(get_sequence)::bigint
WHERE submission_id = sqlc.arg(submission_id) AND last_processed_get_sequence = sqlc.arg(get_sequence)::bigint - 1;

-- name: InsertOCRCheckBatchCall :exec
INSERT INTO ocr_check_batch_call (capture_id, submission_id, operation, get_sequence)
VALUES ($1, $2, $3, $4);

-- name: NextOCRCheckBatchGetSequence :one
SELECT (coalesce(max(get_sequence), 0) + 1)::bigint FROM ocr_check_batch_call WHERE submission_id = $1;

-- name: ListOCRCheckBatchCalls :many
SELECT * FROM ocr_check_batch_call WHERE submission_id = $1 ORDER BY get_sequence NULLS FIRST;

-- name: ListAllOCRCheckBatchCalls :many
SELECT * FROM ocr_check_batch_call ORDER BY submission_id, get_sequence NULLS FIRST;

-- name: GetOCRCheckBatchCall :one
SELECT * FROM ocr_check_batch_call WHERE capture_id = $1;

-- name: LockOCRCheckBatchCall :one
SELECT * FROM ocr_check_batch_call WHERE capture_id = $1 FOR UPDATE;

-- name: MarkOCRCheckBatchCallApplied :execrows
UPDATE ocr_check_batch_call SET disposition = 'applied', capture_sha256 = sqlc.arg(capture_sha256)::text, applied_at = sqlc.arg(applied_at)::timestamptz
WHERE capture_id = sqlc.arg(capture_id) AND disposition = 'pending';

-- name: MarkOCRCheckBatchCallUnusable :execrows
UPDATE ocr_check_batch_call SET disposition = 'unusable', capture_sha256 = sqlc.arg(capture_sha256)::text, reason = sqlc.arg(reason)
WHERE capture_id = sqlc.arg(capture_id) AND disposition = 'pending';

-- name: MarkOCRCheckBatchCallInterrupted :execrows
UPDATE ocr_check_batch_call SET disposition = 'interrupted', reason = sqlc.arg(reason)
WHERE capture_id = sqlc.arg(capture_id) AND disposition = 'pending';

-- name: FailOCRCheckBatchMember :execrows
UPDATE ocr_check_attempt SET state = 'failed', reason = $2, usage = $3, updated_at = now()
WHERE id = $1 AND state IN ('preparing', 'uncertain');

-- name: ListOCRCheckBatchClaims :many
SELECT DISTINCT submission_id FROM ocr_check_attempt WHERE batch_id = sqlc.arg(batch_id)::text
UNION
SELECT submission_id FROM ocr_check_batch_replay WHERE provider_job_id = sqlc.arg(batch_id)::text OR candidate_job_id = sqlc.arg(batch_id)::text;

-- name: ListOCRCheckBatchIdentities :many
SELECT DISTINCT submission_id, batch_id::text AS batch_id FROM ocr_check_attempt WHERE batch_id IS NOT NULL ORDER BY submission_id, batch_id;

-- name: OCRCheckBatchJournalExists :one
SELECT EXISTS (SELECT 1 FROM ocr_check_batch_replay UNION ALL SELECT 1 FROM ocr_check_batch_call);

-- name: LockOCRCheckBatchIdentity :exec
SELECT pg_advisory_xact_lock(22, hashtext(sqlc.arg(batch_id)::text));

-- name: ListOCRCheckUnjournaledOpenBatches :many
SELECT DISTINCT a.submission_id FROM ocr_check_attempt a
WHERE a.mode = 'batch' AND a.state IN ('preparing', 'submitted', 'uncertain')
  AND NOT EXISTS (SELECT 1 FROM ocr_check_batch_replay r WHERE r.submission_id = a.submission_id)
ORDER BY a.submission_id;
