# Generate the changes result schema

Proposed. Generate the OpenAPI changes components from the Go schema that MCP
already uses. This removes the second copy of the state and handle conditions
without changing the [changes response](release-changes-serving.md).

## Authority and output

`apps/server/internal/mcpapi/changes_schema.go:ChangesOutputSchema` remains the
single description of the output envelope, item variants and their conditions.
It derives payload fields from
`internal/retrieval/changes_schema.go:ChangePayloadSchemas`. Keep request
validation and database-dependent handle eligibility in their current owners. A
schema cannot prove that a handle exists in the selected release.

Add the offline command `apps/server/cmd/schema-gen`, backed by the conversion
library `apps/server/internal/schemagen`. It opens no database, configuration or
network connection. The command reads `packages/schema/openapi.yaml`, calls
`ChangesOutputSchema`, and replaces exactly these component values:

- `ChangesResult`
- `ChangeDocumentAdded`, `ChangeDocumentRemoved`, `ChangeDocumentValidity`
- `ChangeProvisionText`, `ChangeDocumentKey`

Extract each variant by its one-value `kind` enum. The kind-to-component-name
map names output components only; it contains no validation rules. Emit the
variants as named components and replace the envelope's inline `oneOf` members
with their component references. Derive the OpenAPI discriminator mapping from
those same kind values. Keep every other schema keyword, including nested
conditions, unchanged. Sort object properties, required arrays and variants
before serialization; do not depend on Go map iteration.

Use JSON serialization of `jsonschema.Schema` as the conversion boundary, then
convert that JSON tree to YAML nodes. This preserves `if`, `then`, `allOf`,
`anyOf`, `not`, nullable types, numeric zero and boolean values without a second
handwritten keyword translator. Canonicalize a schema whose entire value is
`{"not": {}}` to boolean `false`, including `additionalProperties`. Never
collapse a `not` object with other keywords or infer optionality from Go zero
values. In pinned openapi-typescript 7.13.0, a nonempty schema object under
`additionalProperties` takes the explicit index-signature branch; unsupported
`not` falls back to `unknown`. Literal false omits the index signature with the
default `additionalProperties: false` option. Keep that option off and test the
generated envelope, counts and five variants have no index signature.
[Transformer source](https://github.com/openapi-ts/openapi-typescript/blob/openapi-typescript%407.13.0/packages/openapi-typescript/src/transform/schema-object.ts),
[option default](https://github.com/openapi-ts/openapi-typescript/blob/openapi-typescript%407.13.0/packages/openapi-typescript/src/index.ts).

The YAML reader requires one mapping document, one `components.schemas`, and
exactly one occurrence of every owned name. Reject duplicate keys, missing names
and a new or missing change kind. Reject anchors defined inside owned components
and referenced outside them. Write mode allows incoming aliases in the subtrees
it replaces; the generated components contain no anchors or aliases. `--check`
rejects any alias remaining inside an owned component. In the first generation
commit, remove the now-unused `&changeKey` anchor from `ChangesInput.document`
without changing that property's value. Preserve the rest of the YAML syntax
tree, including ordinary descriptions. Normalize formatting once with the YAML
emitter; later runs must be byte-identical. Owned components carry a generated
marker naming `ChangesOutputSchema`; contributors edit that Go function, not
those values.

The current OpenAPI document uses 3.1. The
[OpenAPI Schema Object](https://spec.openapis.org/oas/v3.1.0.html#schema-object)
is a superset of JSON Schema 2020-12; its
[conditional applicators](https://json-schema.org/draft/2020-12/json-schema-core.html#section-10.2.2)
keep `if` and `then` in the same subschema. Preserve those boundaries when
extracting components. TypeScript output is a convenience type, not a runtime
validator for conditional constraints.

## Generation and failure

`packages/schema/scripts/gen.sh` runs the Go command first, then the existing
`openapi-typescript` command for `packages/schema/gen/openapi.ts`.
`make schema-gen` remains the entry point. Add `--check` to the Go command:
generate in memory, compare the six component trees and their deterministic
rendering, and return nonzero on drift without writing.

`Makefile:schema-check` checks both generated OpenAPI content and TypeScript,
not only `openapi.ts`. A condition may change without changing a TypeScript
type. Run generation into temporary files and compare before replacing either
output; malformed input or either generator's failure leaves both checked-in
files intact. The shell propagates the failing exit status.

Retain the existing web/MCP behavioral drift tests. They protect observable
behavior independently of the generator. Do not replace them with an assertion
that the generator calls its own source function.

## Proof and delivery

Extend `apps/server/internal/webapi/changes_state_schema_test.go` and the MCP
schema tests with every envelope state, required/forbidden field, removed and
ambiguous provisions, optional readable handles, unknown properties and nulls.
Include missing `state`, `change` and `ambiguous` to catch vacuous conditional
matches. Existing valid responses must retain their validity in both schemas.

Generator tests cover deterministic bytes, all six output components, a Go-only
condition change detected by `--check`, unknown kinds, duplicate component keys,
nullable dates and false schemas. Assert no generated index signature on the
closed objects. Test the incoming `changeKey` alias during first generation,
reject outgoing aliases, and reject aliases in check mode. Verify an unrelated
component survives and a failed TypeScript generation publishes neither file.

1. S devops slice, CI prerequisites: own `.github/workflows/ci.yml`. Add
   `actions/setup-go` with `go-version-file: go.mod` to the `schema` job using
   the pinned action revision already used by the Go jobs. Add
   `internal/retrieval/*`, `internal/releasechanges/*`,
   `apps/server/cmd/schema-gen/*`, `apps/server/internal/schemagen/*`, `go.mod`
   and `go.sum` to its preflight paths. Keep existing triggers. Verify each new
   path selects the schema job.
2. S backend slice, generation: own `apps/server/cmd/schema-gen/`,
   `apps/server/internal/schemagen/`,
   `apps/server/internal/mcpapi/changes_schema.go`, schema tests,
   `packages/schema/`, `Makefile` and schema contributor documentation. Land
   after, or together with, the CI prerequisites; include the dead-anchor
   cleanup.

Run `make schema-gen`, `make schema-check`, MCP/web schema package tests and
`make web-test`, then the normal push gate. Review the initial YAML format diff
separately from the six generated values. No deployment ordering or corpus
migration is needed. Rollback restores the generator, script and both generated
outputs together; the CI Go setup may stay and the runtime contract is
unchanged.
