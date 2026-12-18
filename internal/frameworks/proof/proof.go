package proof

func ImplementationFiles() []string {
	return []string{
		"apps/corpus/internal/cli/frameworks_proof_enabled.go",
		"apps/corpus/internal/proofdb/identity.go",
		"apps/corpus/internal/proofdb/journal.go",
		"apps/corpus/internal/proofdb/journal_files.go",
		"apps/corpus/internal/proofdb/resources.go",
		"apps/corpus/internal/proofdb/session.go",
		"internal/frameworks/build/proof_entry.go",
		"internal/frameworks/proof/dispatch.go",
		"internal/frameworks/proof/pools_compare.go",
		"internal/frameworks/proof/pools_read.go",
		"internal/frameworks/proof/pools_row.go",
		"internal/frameworks/proof/query_vectors.go",
		"internal/frameworks/proof/replay_former_fusion.go",
		"internal/frameworks/proof/replay_former_routing.go",
		"internal/frameworks/proof/replay_former_types.go",
		"internal/frameworks/proof/replay_former_validate.go",
		"internal/frameworks/proof/vector_rows.go",
		"internal/frameworks/serve/proof_vector.go",
		"internal/frameworks/serve/trace.go",
		"internal/frameworks/serve/trace_parity.go",
		"internal/frameworks/serve/trace_rules.go",
		"internal/frameworks/serve/trace_types.go",
	}
}
