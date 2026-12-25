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

## Errors with several codes

`cleanup`, `cancelled` and `unsafe_path` anywhere in an error survive every
wrapper. Any other wrapper replaces the code of its cause, except that `build`
and `internal` never replace a specific code. Joined causes rank `binding`,
`cleanup`, `cancelled`, `unsafe_path`, other failures, gate codes, `build`, then
`internal`.
