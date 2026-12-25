package embedding

import (
	"fmt"
	"io/fs"
	"strings"
)

func LoadRegistry(directory fs.FS) (*Registry, error) {
	names, err := listRecipeFiles(directory)
	if err != nil {
		return nil, err
	}
	raw, err := readRecipeFile(directory, registryFile)
	if err != nil {
		return nil, err
	}
	document, err := decodeRegistry(raw)
	if err != nil {
		return nil, fmt.Errorf("decode %s: %w", registryFile, err)
	}
	reports, err := readReports(directory, names)
	if err != nil {
		return nil, err
	}
	byID, err := resolvePairs(document.Pairs, reports)
	if err != nil {
		return nil, err
	}
	registry := &Registry{revision: document.Revision, pairs: make(map[PairHashes]Pair, len(byID))}
	for _, pair := range byID {
		registry.pairs[pair.hashes] = pair
	}
	if registry.service, err = selectPair(byID, document.ServicePair); err != nil {
		return nil, fmt.Errorf("service_pair: %w", err)
	}
	if registry.writer, err = selectPair(byID, document.WriterPair); err != nil {
		return nil, fmt.Errorf("writer_pair: %w", err)
	}
	if registry.classes, err = resolveClasses(document.Classes, byID); err != nil {
		return nil, err
	}
	return registry, nil
}

func resolvePairs(listed []registryPair, reports map[string]Recipe) (map[string]Pair, error) {
	byID := make(map[string]Pair, len(listed))
	folded := make(map[string]bool, len(listed))
	owners := make(map[PairHashes]string, len(listed))
	used := make(map[string]bool, len(reports))
	for _, item := range listed {
		if !pairIDPattern.MatchString(item.ID) {
			return nil, broken(rulePairID, "%s has other characters than letters, digits, hyphens and underscores", quoted(item.ID))
		}
		if folded[strings.ToLower(item.ID)] {
			return nil, broken(ruleRepeatedPairID, "%s", quoted(item.ID))
		}
		folded[strings.ToLower(item.ID)] = true
		pair, err := resolvePair(item, reports)
		if err != nil {
			return nil, fmt.Errorf("pair %s: %w", quoted(item.ID), err)
		}
		if owner, ok := owners[pair.hashes]; ok {
			return nil, broken(ruleRepeatedDigestPair, "%s and %s", quoted(owner), quoted(item.ID))
		}
		owners[pair.hashes] = item.ID
		byID[item.ID] = pair
		used[item.DocumentHash], used[item.QueryHash] = true, true
	}
	for hash := range reports {
		if !used[hash] {
			return nil, broken(ruleUnusedReport, "no pair has digest %s", hash)
		}
	}
	return byID, nil
}

func resolvePair(item registryPair, reports map[string]Recipe) (Pair, error) {
	document, err := sideReport(reports, "document", item.DocumentHash)
	if err != nil {
		return Pair{}, err
	}
	query, err := sideReport(reports, "query", item.QueryHash)
	if err != nil {
		return Pair{}, err
	}
	if document.Model != query.Model || document.ResolvedRevision != query.ResolvedRevision || document.TokenizerSHA256 != query.TokenizerSHA256 ||
		document.Pooling != query.Pooling || document.Normalization != query.Normalization || document.Dimensions != query.Dimensions {
		return Pair{}, broken(ruleSharedFields, "the document and query reports disagree")
	}
	return Pair{ID: item.ID, Document: document, Query: query, hashes: PairHashes{item.DocumentHash, item.QueryHash}}, nil
}

func selectPair(byID map[string]Pair, id string) (Pair, error) {
	pair, ok := byID[id]
	if !ok {
		return Pair{}, broken(ruleUnknownPair, "%s", quoted(id))
	}
	return pair, nil
}
