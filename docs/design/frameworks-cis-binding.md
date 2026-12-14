# CIS benchmark binding identity

Each bound CIS Benchmark edition has one
[binding](../../internal/frameworks/parse/parse.go), named
`<code>-<version with dots replaced by hyphens>-pdf`. The
[PDF profile](frameworks-cis-benchmarks-profile.md#binding-and-measurements)
owns its extraction settings.

A known parser ID, file SHA-256 or edition pair resolves only to its binding:
reject a table entry, registry edition, parse call or source, OCR sources
included, that shares one without matching all. Known bindings expose no stored
callback.

Every resolution, selection and read that checks identity uses the one parser
table chosen at the command entry point. Nothing below the entry point falls
back to the default table. A read keeps the owning edition, and rejects an
original or resolved path that equals the registered path of another edition.

Byte-only extraction, rendering and eligibility helpers carry no identity and
stay outside these rules; any path that attaches an identity to their input or
output resolves it first.
