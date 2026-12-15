# Lexical recipes 1 and 2

`internal/retrieval/lexical` owns document and query encoding in the root Go
module. `build` calls the document encoder; search calls the query encoder.
There is no lexical pipeline stage because statistics cover the entire built
chunk set. This reimplements the
[study's baseline](../research/retrieval-hybrid-2026-11.md#reproduce-before-tuning).

## Recipe and statistics

Recipe JSON fields: `version: 1`, `algorithm: "bm25-vn-fold/1"`,
`input: "content-space-prefix"`, `normalization: "lower-nfd-mn-dd/1"`,
`tokenizer: "unicode-letter-digit/1"`, `hash: "fnv1a32"`, `dimensions`, `k1`,
`b`, `query: "hashed-presence"`, `collision: "sum-document"`. Numeric values
live in [budgets](budgets.md#indexing). Reject an unknown recipe; never silently
fall back to a normalizer. Readers accept exactly the recipe 1 and recipe 2
objects as closed objects: the same keys, JSON types and values, and nothing
else.

Document input is `content + " " + context_prefix`. Lowercase with Go Unicode
case mapping, NFD-decompose, discard Unicode Mn marks, replace `đ` with `d`,
retain Unicode letters and digits, replace everything else with spaces, and
split on Unicode whitespace. Tokens are syllables, including single characters
and numbers. No stopwords, stemming, dictionary expansion or word segmentation.
Pin Go and `golang.org/x/text` versions in the build provenance.

Let N be the count of chunks actually inserted, including zero-token chunks.
Count df once per distinct normalized token per chunk, before hashing. dl is the
number of tokens including repeats. avgdl is total dl/N, or 1 when N or total dl
is zero. Use float64 for statistics and weights:

```text
idf(t) = ln(1 + (N - df(t) + 0.5) / (df(t) + 0.5))
weight(t,c) = idf(t) * tf(t,c) * (k1+1)
              / (tf(t,c) + k1*(1-b+b*dl(c)/avgdl))
dimension(t) = (FNV-1a-32(UTF-8(t)) modulo dimensions) + 1
```

Sum document weights that collide at a dimension in sorted token order, then
convert to finite float32 and sort dimensions ascending. Query input is the raw
query: tokenize identically and set each distinct hashed dimension to 1,
irrespective of token frequency or collisions. Score is the sparse inner
product. Keep positive scores only, descending score then ascending chunk id.
Empty queries or zero-token chunks have empty sparse vectors and no lexical
hits. Never prune nonzero entries to fit storage limits.

`lexical_stats` is
`{version,N,total_tokens,avgdl,vocabulary_sha256,df_sha256, distinct_terms,occupied_dimensions,collision_terms,nnz:{p50,p95,max}}`.
`lexical_df(token text PRIMARY KEY, dimension integer, df bigint)` stores the
complete statistics. Hash UTF-8 token-sorted JSON arrays of `[token,dimension]`
for vocabulary and `[token,df]` for df, with no whitespace. Collision count is
distinct terms minus occupied dimensions. `lexical_stats.version` equals the
lexical recipe version. Statistics change per corpus; `lexical_recipe` changes
only when encoding changes.

## Framework postings at release open

The proposed [framework bridge](frameworks-ranking.md#reader-first-delivery)
uses one per-version loader for retrieval 2 and 4. It preserves the shared
[encoder](../../internal/retrieval/lexical/encode.go) and the isolation of
[body statistics](frameworks-access.md#the-invariant).

Aggregate public `N` and total length across the release once. Compute public
document frequencies across versions by token once in SQL. Join to public
postings and stream by version, without a release-wide token map in the engine.
For each version load counts, lengths and just the shared public frequencies its
tokens need. Compute local body statistics and, for retrieval 4, local public
statistics. Encode body postings once. Encode public postings with shared
statistics for both recipes and also with local statistics for retrieval 4. Keep
normalized tokens distinct until hashing. Preserve summation order and float
conversions.

Reserve memory before allocation, including the two public encodings, temporary
maps and counts. Release each version's scratch space and its slice of shared
frequencies before starting the next. Free their reservations only when dropped.
Retain the encoded vectors. Abort on inconsistent totals, errors, cancellation
or excess reservations. No request loads a partition. Keep the
[two-second deadline](../../internal/frameworks/serve/open.go) for the whole
open, including validation and encoding. Discard partial loads on timeout.
Frameworks answer `unavailable` until a successful open. The
[server](../../apps/server/internal/release/cache.go) retries a failed open only
after a pointer change or restart. Law stays available.

Before changing the loader pin a private digest of retrieval 2 replay bytes on a
fixed release, with fixed requests, vectors, access sets and signing key.
Require identical response bytes across all pages, errors, cursors, ranking,
scores and snippets, plus identical calibration bytes. Include cold and warm
opens, mixed callers and reordered version loads. Run the
[capacity proof](frameworks-ranking.md#held-out-growth-and-capacity) for both
recipes. A missed deadline blocks adoption.

## Neutral table input

Proposed recipe 2 omits neutral table paragraphs from the lexical arm. Recipe 1
keeps the baseline above. Version 2 keeps its BM25 formula, tokenizer, hashing
and numeric parameters, but sets `version:2` and
`input:"non-table-neutral-content-space-prefix/1"`. The fixed field order is
unchanged. [Chunk recipe 3](chunk.md#recipe-3-lexical-projection) owns the
provenance and exact exclusions; build selects the text before calling the
shared lexical encoder. Query encoding is unchanged.

Only table text in neutral provisions outside accepted articles is omitted.
Mixed chunks keep their non-table prose in source order, followed by the prefix.
A chunk with no retained substantive content has empty input and an empty sparse
vector, including no prefix terms. Every inserted chunk still counts in `N`,
including such zero-token chunks, as in recipe 1; excluded text contributes
neither `dl` nor `df`. Train and encode from exactly the same selected input.
Recompute all statistics and sparse vectors; caches and sparse postings bind the
new recipe and statistics hashes.

Dense search and explicit reads preserve the table text. The accepted cost is
that a table-only neutral passage cannot be found by lexical terms alone. A
number-routed search has the same omission; direct document lookup and reading
remain available. This targets repeated monitoring rows and appendix forms
crowding the arm, rather than suppressing every appendix or a whole document.
Accepted article text is preserved even when its HTML uses tables for layout.
Unmarked or non-table forms are not guessed from their wording.

One unit per table would need table identities, bounded multi-chunk aggregation
and a citation rule across neutral provisions. Weighting would keep repeated
rows as separate candidates and add an unmeasured parameter. Choose omission for
the measured candidate, with this bounded loss made explicit. If it fails
acceptance, keep lexical recipe 1 and record the failed measurement; do not ship
a guessed weight or silently broaden the omission.

Measure locally on the MacBook with the frozen development set, old product set,
identity map, source artifacts and evaluation date. Compare lexical recipe 1's
all-content baseline with recipe 2 over identical recipe-3 chunk artifacts; the
baseline ignores the new exclusion metadata and is diagnostic only. Keep the
number, relation and calibration changes equal on both sides of this table
trial. Report exact and ANN hybrid and single-arm results, first-correct ranks
and neutral-table occupancy in the lexical top 8 for
`new-interbank-high-value-08-2024` and `dev-027`, table-only and mixed chunk
counts, response size and every lost expected citation. These case ids identify
the old product and development reproductions respectively.

Accept only if both reproduced cases improve first-correct hybrid rank and lose
neutral table hits in the lexical top 8, neither loses an expected citation
within 20, and ADR 0010 item 4 passes on both full cohorts: all gates pass,
recall@20 and MRR@8 do not fall, and matched expected citations within 20 rise
on at least one cohort. An early-rank gain alone is insufficient. A missing
reproduction or incomplete evaluation blocks adoption. The corpus-only MRR
tolerance does not apply. [Delivery](next-recipe-delivery.md#local-measurement)
names the command; no paid model run or new labels are required.

## Go contract and build

Package files: `recipe.go`, `tokenize.go`, `hash.go`, `stats.go`, `encode.go`.
Types: `Recipe` holds the fields above; `Entry{Index int32, Value float32}`;
`Vector []Entry`;
`Stats{N,TotalTokens int64, AvgDL float64, DF map[string]int64}`. Functions:
`Tokenize(text string, recipe Recipe) ([]string,error)`,
`Train(ctx context.Context, texts TextIterator, recipe Recipe) (Stats,error)`,
`Document(text string, stats Stats, recipe Recipe) (Vector,error)`,
`Query(text string, recipe Recipe) (Vector,error)`.
`TextIterator.Next(context.Context) (string,bool,error)` streams ordered chunks.

Build makes two passes over inserted chunks, retaining only token df in memory,
then writes sparse vectors in bounded batches. Query encoding does not load df;
release startup validates the stats hashes and recipe. Exact sparse scanning
keeps the baseline's scoring and avoids sparse HNSW's tighter nonzero limit.
Cost grows with chunk count and distinct tokens; limits fail build rather than
drop terms. Required checks cover Unicode normalization, collision addition,
query presence, empty corpus, repeated terms, deterministic summation and
build/query encoding parity.

Verified locally on 2026-11-09 against the pinned image (PostgreSQL 18.6,
pgvector 0.8.7, ltree 1.3): `sparsevec(1048576)` stores 16,000 nonzeros and
rejects 16,001 with "sparsevec cannot have more than 16000 non-zero elements",
matching the
[pgvector storage reference](https://github.com/pgvector/pgvector#reference).
