# Schema generation

Edit `ChangesOutputSchema` in `apps/server/internal/mcpapi/changes_schema.go`
for changes result fields and conditions. Run `make schema-gen` to update the
OpenAPI components and TypeScript client together. Run `make schema-check` to
detect drift without writing either output.

Run `bash packages/schema/scripts/gen_test.sh` and
`node packages/schema/scripts/closed-objects-test.mjs` to check failure handling
and closed generated types.
