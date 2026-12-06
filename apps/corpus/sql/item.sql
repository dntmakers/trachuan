-- name: InsertRunItem :exec
INSERT INTO run_item (run_id, stage, item_key, input_hash, recipe_hash, state, batch)
VALUES ($1, $2, $3, $4, $5, 'pending', $6)
ON CONFLICT (run_id, stage, item_key) DO NOTHING;

-- name: UpdateRunItemFenced :execrows
UPDATE run_item AS i
SET input_hash = COALESCE(sqlc.narg(input_hash), i.input_hash), recipe_hash = sqlc.narg(recipe_hash),
    generation = sqlc.arg(generation), attempt = sqlc.arg(attempt),
    artifact_id = sqlc.narg(artifact_id), state = sqlc.arg(state),
    message = sqlc.narg(message), updated_at = now()
FROM run AS r
WHERE i.run_id = r.id AND i.run_id = sqlc.arg(run_id)
  AND i.stage = sqlc.arg(stage) AND i.item_key = sqlc.arg(item_key)
  AND r.generation = sqlc.arg(generation)
  AND (i.generation, i.attempt) <= (sqlc.arg(generation), sqlc.arg(attempt));

-- name: ListPendingBatchItems :many
SELECT * FROM run_item
WHERE run_id = $1 AND stage = $2 AND batch = $3 AND state = 'pending'
ORDER BY item_key;

-- name: InsertPlannedItem :exec
INSERT INTO run_item (run_id, stage, item_key, input_hash, recipe_hash, state, batch, message, component_action, component_scope_hash, component_fetch_sha256)
VALUES (sqlc.arg(run_id), sqlc.arg(stage), sqlc.arg(item_key), sqlc.narg(input_hash), sqlc.narg(recipe_hash), 'pending', sqlc.arg(batch), sqlc.narg(message), sqlc.narg(component_action), sqlc.narg(component_scope_hash), sqlc.narg(component_fetch_sha256))
ON CONFLICT (run_id, stage, item_key) DO NOTHING;

-- name: GetComponentPlannedIdentity :one
SELECT input_hash, recipe_hash, component_action, component_scope_hash, component_fetch_sha256 FROM run_item
WHERE run_id = $1 AND stage = 'extract' AND item_key = $2;

-- name: GetPlannedItemInputHash :one
SELECT input_hash FROM run_item WHERE run_id = $1 AND stage = $2 AND item_key = $3 FOR UPDATE;

-- name: ResetOlderFailedStageItems :exec
UPDATE run_item SET state = 'pending', updated_at = now()
WHERE run_id = sqlc.arg(run_id) AND stage = sqlc.arg(stage)
  AND state = 'failed' AND generation < sqlc.arg(generation);

-- name: ListPendingStageBatches :many
SELECT DISTINCT batch FROM run_item
WHERE run_id = $1 AND stage = $2 AND state = 'pending'
ORDER BY batch;

-- name: ListExtractInputs :many
SELECT i.item_key, a.sha256 FROM run_item i JOIN artifact a ON a.id = i.artifact_id
WHERE i.run_id = $1 AND i.stage = 'fetch' AND i.state = 'done'
ORDER BY i.item_key;

-- name: ListComponentFetchInventory :many
SELECT i.item_key, i.state, i.artifact_id, i.input_hash AS item_input_hash,
       i.recipe_hash AS item_recipe_hash, a.stage AS artifact_stage,
       a.item_key AS artifact_item_key, a.input_hash AS artifact_input_hash,
       a.recipe_hash AS artifact_recipe_hash, a.path, a.sha256
FROM run_item i LEFT JOIN artifact a ON a.id = i.artifact_id
WHERE i.run_id = $1 AND i.stage = 'fetch'
ORDER BY i.item_key COLLATE "C";

-- name: GetComponentFetchItem :one
SELECT i.item_key, i.state, i.artifact_id, i.input_hash AS item_input_hash,
       i.recipe_hash AS item_recipe_hash, a.stage AS artifact_stage,
       a.item_key AS artifact_item_key, a.input_hash AS artifact_input_hash,
       a.recipe_hash AS artifact_recipe_hash, a.path, a.sha256
FROM run_item i LEFT JOIN artifact a ON a.id = i.artifact_id
WHERE i.run_id = $1 AND i.stage = 'fetch' AND i.item_key = $2;

-- name: GetExtractInput :one
SELECT a.path, a.sha256 FROM run_item i JOIN artifact a ON a.id = i.artifact_id
WHERE i.run_id = $1 AND i.stage = 'fetch' AND i.state = 'done' AND i.item_key = $2;
