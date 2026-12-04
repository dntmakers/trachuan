# Framework link review commands

The commands that check and write
[reviewed control-to-law entries](frameworks-links.md#reviewed-control-to-law-entries).
Both run on the MacBook, read the knowledge files and the verified law facts
once, and remove their scratch data.

## Check

The Git check and both build paths use the shared knowledge validator for
structure. Run the review check on the MacBook before merging a link change:

```sh
corpus frameworks check-links --law-release '<cc>/<rel>=<dir>'
```

Supply one `--law-release` for each country whose knowledge file has reviewed
control-to-law entries. The
[snapshot manifest](frameworks-build.md#snapshot-manifest) binds the verified
selection. Use the same registry, approved titles and parsed control records as
a build, staged under `FRAMEWORKS_WORK_DIR`. Check entries with the same
validator as `relate` using the
[verified restore](signed-release-inputs.md#restore-a-law-input) for each
selected law release. Read the knowledge files and verified law facts once.
Write one JSON object to stdout with `law_releases` and `records` sorted by
country and then entry id where applicable. Each release records `country`,
`rel`, `sequence`, `manifest_sha256`, `dump_sha256` and `knowledge_sha256`.
Records use the knowledge report shape and contain no quote, title or parser
diagnostics. Exit nonzero for stale entries or validation errors. Remove scratch
data. The report is review evidence, and the build validates its inputs again. A
pull request carries the report for the changed links.

## Draft

Write a new entry with the same staging and law facts:

```sh
corpus frameworks draft-links --law-release '<cc>/<rel>=<dir>' <drafts.yaml>
```

A draft is a `control_law_link` entry without `depends`. One drafts file holds
entries for one country. The command binds each draft to the parsed public
control record and the verified law projection and writes the complete entries,
`depends` included, to stdout in the knowledge file form and in id order. It
computes `depends` with the functions the validator uses. Before it writes, it
merges the completed entries into that country's knowledge file in id order, in
memory, and passes the merged file through the knowledge parser and the review
check, so the output is valid once each entry sits at its id position in the
file.

A draft that would be stale or invalid, that repeats an id or identity already
in a knowledge file or in the drafts, or that makes the merged file break a file
rule fails the command: stderr names the entry id and the stale reason, or the
field path and a fixed message, never a value from the draft, and stdout stays
empty. An empty drafts file writes nothing and exits zero before any staging.
The output holds only what a knowledge file may hold. The command changes no
file.
