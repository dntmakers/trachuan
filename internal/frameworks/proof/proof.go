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
	}
}
