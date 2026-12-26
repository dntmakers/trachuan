# Framework ranking proof failure codes

Every [proof command](frameworks-ranking-proof.md) maps failures to fixed codes
before formatting or logging. Discard raw causes, including
[case errors](../../internal/frameworks/evaluate/types.go), panic details and
subprocess output. Write only an allowlisted verb (or `unknown`) and code to
[private diagnostics](frameworks-ocr-output.md#shared-output) after checking the
work root. Otherwise discard them.

## Codes

- Throughout: `usage`, `unsafe_path`, `locked`, `input_changed`, `binding`,
  `runtime`, `restore`, `cleanup`, `io`, `cancelled` or `internal`. Unknown
  failures use `internal`.
- `snapshot` for capture, `freeze` for invalid selections, `build` for step
  failure and `evidence` for incomplete records.
- Gate codes, named with their gates in the
  [proof](frameworks-ranking-proof.md#restore-and-replay) and the
  [case checks](frameworks-ranking-proof-cases.md).

Report `cancelled` only when the caller's context is done. A tool or query that
reaches its own time limit takes the code of its step. A dump file with unsafe
permissions or links is `unsafe_path`; one whose bytes changed is `restore`.

A step gives its code to a failure that has none and to one that resolves only
to `build` or `internal`. A failed static evaluation check stays `build`.

Before a proof database is journaled, an unreachable cluster is `runtime`, an
invalid cluster identity `binding` and a journal failure `io`. Once journaled,
an unknown database state is `cleanup`, joined with any cancellation.

## Embedding pair

One rule in the proof readers refuses every pair but the registry's
[`writer_pair`](frameworks-ranking-proof.md#restore-and-replay). The code
follows where the pair was read:

- `freeze`: the policy, or a signed or recorded build chosen for a freeze. In a
  stored freeze the same difference is drift, `input_changed`.
- `binding`: a restored or built release row or build record.
- `runtime`: the pair given to the query service before a run.

Stored vectors are hashed only in the transaction that checked their row.

## Unverified runs

The files of a run cannot prove two claims until they hold request traces:

- `free_only_parity`: the order, scores, cosines and chunks of each request.
- `vectors.jsonl`: which searches embedded their query. A case missing from
  every release of a pool leaves no sign.

Reading a run refuses (`evidence`) what the files do contradict:

- A parity pass whose pool has other public calibrations, other free-only
  outcomes, or no compared request.
- A release without a vector row.
- A missing row for a case that a search abstained on or that either calibration
  did not resolve by lookup.
- A row for a negative case that the public calibration resolved by lookup. The
  whole question is then a citation, which no caller embeds. A lookup in the
  entitled calibration alone is a terminal pin. Licensed search embeds the
  question before it pins, so that case needs its row.
- Different embedded cases, among unchanged cases, in two releases of one pool
  whose `pools` gate passed.

The reader returns the rest apart from the gates, as unverified claims. The
verdict of such a run is always `evidence`: `run` publishes its files and still
fails, and no later stage accepts it as a pass.

## Errors with several codes

`cleanup`, `cancelled` and `unsafe_path` anywhere in an error survive every
wrapper. Any other wrapper replaces the code of its cause, except that `build`
and `internal` never replace a specific code. Joined causes rank `binding`,
`cleanup`, `cancelled`, `unsafe_path`, other failures, gate codes, `build`, then
`internal`.
