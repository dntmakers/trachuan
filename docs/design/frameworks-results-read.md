# Control frameworks: read results

This note owns the `read` result of the
[results contract](frameworks-results.md) and the outline route. Handles, access
and continuations are owned there.

## Read

Input: `corpus`, `release`, `items`. An item is `{handle}` (version or control)
or `{next}`. Item errors as in law [read](mcp-results.md#read): `invalid_item`,
`invalid_handle`, `not_found`, `release_expired`, `invalid_next`,
`unit_too_large`; and, here only, `text_unavailable`, when the stored
[text blocks](frameworks-text-blocks.md#record) of a readable control fail their
check. They do not fail the call. `not_found` means the handle names no control
in the release, which is public.

An item emits a fixed sequence of units:

1. **Head**: the public fields (`handle`, `citation`, `kind`, `path`, `title`,
   `status`, `lineage`, `access`, `text_withheld`, `framework_name`, `previous`,
   `following`), for every caller.
2. For a readable control only: `title_original`, then the body, then notes,
   then tables, one unit each; split field `text`. The body gives one unit per
   nonempty line, without its line break, or per
   [text block](frameworks-text-blocks.md#read-units) with `format` when the
   release carries blocks.
3. **Mappings**: edge units as in [mappings](frameworks-results.md#mappings), in
   that order; split field `evidence` when present, otherwise the unit is
   atomic.
4. **Outline**: one unit per child control, `{citation, kind, title}`, ours
   only; atomic.

A version item emits its version entry as the head, then its outline. Caps, part
size, the cut rule, `part`/`parts`, `not_read`, `next` and `complete` are the
law rules. `next` binds the release, the item, its mode, `access_set_version`
and the next unit or part. For an unreadable control the sequence contains only
units built from public fields, so its boundaries do not depend on text.

## Head fields for orientation

`framework_name` is the registry name of the edition, so a control read alone
says which framework it belongs to. `previous` and `following` are the
neighbours in the edition's document order, a parent before its children, each
`{citation, kind, title}` like an outline unit; the first and last control omit
one. `following` is not the continuation `next`.

The engine computes neighbours at release open from the citation, kind, title
and tree position of every control, inside the
[partition memory bound](frameworks-results.md#format). They are the same for
every caller, and nothing marks a neighbour as readable or withheld.

## New output fields

The advertised MCP output schemas are closed: they come from the Go types, and
each object refuses unknown properties. OpenAPI objects are closed too. MCP says
a server must return what its schema allows and a client should validate it
([MCP tools](https://modelcontextprotocol.io/specification/2025-11-25/server/tools)).
The [additive rule](retrieval.md#mcp-tools) for output is therefore:

- a new field is optional, and the same image ships the field, both schemas and
  the generated client;
- no field is removed, renamed or given another type or meaning;
- a new enum value counts as a new field, and callers treat an unknown item
  error as final.

`/mcp` is stateless and sends no list change notice. A client that validates
against a tool list from before the change refuses the new fields until it lists
the tools again, which is the cost of closed schemas and is accepted. A contract
test validates a real result of every framework tool, with every new field set,
against the advertised schema, and compares each schema with its earlier copy so
that only optional additions pass.

## Outline of an edition

The whole tree comes in one response, to callers without access to the text as
well. Each field is already an
[approved public field](frameworks-access.md#reduced-record), and a caller can
read the same tree one level at a time.

`GET /api/v1/frameworks/versions/{handle}/outline` returns the whole edition in
document order: `release`, `access_set_version`, `access_unavailable` when set,
and `entries`, each `{citation, kind, title, depth}` with `depth` 0 for a root
and `title` ours or absent; a free edition without our title carries the
publisher's, which is public there. It reads public fields only, so two callers
with the same access to the surface get the same entries. It carries no text,
length, count or per-entry access field. It follows the session, `no-store`,
flag and error rules of the other [routes](frameworks-results.md#web-api).

It is one response without a cursor. The largest registered edition expects
1,216 controls ([registry](../../sources/frameworks.yaml)), about 132 KB of JSON
on synthetic data with usual titles and 381 KB with very long ones. MCP has no
such operation: the list would pass the read call cap, and an agent goes level
by level or searches.

A release does not open, like one past the partition bound, when an edition's
encoded outline would pass 2,000,000 bytes, when a served title passes 3,000
code points as encoded JSON, or when a control head would pass the read part
size. So the route needs no cursor, and three titles at their limit still fit
one head. A release date of `infinity` is refused the same way; `-infinity` is
the only value for no date.

## Tests

The first and last control, a section followed by its first child and a last
child followed by the next section; both neighbour fields and the outline
byte-identical for reduced, mixed and full callers after a change of licensed
text; a missing title absent in a neighbour and an entry; outline order and
`depth` equal to the tree reached by reading level by level; the 404 of the flag
rules; and no private relation read by the outline route.
