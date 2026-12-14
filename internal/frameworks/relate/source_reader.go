package relate

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func readDirectSources(reg *registry.Registry, reader SourceReader) ([]DirectSource, error) {
	var profiles []registry.DirectMappingSource
	var err error
	if reg.Version != 0 && reg.Version != 1 {
		profiles, err = reg.DirectMappingSources(reg.ParserTable)
		if err != nil {
			return nil, err
		}
	}
	var sources []DirectSource
	if reg.Version == 0 || reg.Version == 1 {
		sources, err = registeredDirectSources(reg)
		if err != nil {
			return nil, err
		}
		for i := range sources {
			version, versionErr := sourceVersion(reg, sources[i])
			if versionErr != nil {
				return nil, versionErr
			}
			sources[i].Names = directNames(version, sources[i].File)
			if legacyVersionAccessAllowsDirect(version) {
				sources[i].Disposition = "approved"
			}
		}
	} else {
		type sourceFile struct {
			version VersionKey
			file    registry.File
		}
		indices := map[sourceFile]int{}
		for _, profile := range profiles {
			version := VersionKey{profile.OwnerCode, profile.OwnerVersion}
			key := sourceFile{version, profile.File}
			index, ok := indices[key]
			if !ok {
				index = len(sources)
				indices[key] = index
				sources = append(sources, DirectSource{Version: version, File: profile.File})
			}
			sources[index].Names = append(sources[index].Names, profile.Name)
			sources[index].Disposition = profile.Disposition
		}
	}
	var verified []DirectSource
	for _, source := range sources {
		version, versionErr := sourceVersion(reg, source)
		if versionErr != nil {
			return nil, versionErr
		}
		if source.File.Role == "catalog" {
			selected, selectErr := version.SelectedSourceWithTable(reg.ParserTable)
			if selectErr != nil || selected != source.File {
				return nil, fmt.Errorf("source is not selected catalog")
			}
		}
		if source.Disposition != "approved" {
			continue
		}
		if reader == nil {
			return nil, fmt.Errorf("missing source reader")
		}
		data, readErr := reader.ReadSource(version, source.File)
		if readErr != nil {
			return nil, fmt.Errorf("read registered source: %w", readErr)
		}
		digest := sha256.Sum256(data)
		if int64(len(data)) != source.File.Size || hex.EncodeToString(digest[:]) != source.File.SHA256 {
			return nil, fmt.Errorf("registered source digest or size mismatch")
		}
		source.Data = data
		if source.File.Role == "catalog" {
			parsed, parseErr := reg.ParserTable.ParseCatalog(version.Parser, data, version.Code, version.Version, version.ExpectedControls)
			if parseErr != nil {
				return nil, fmt.Errorf("parse registered source: %w", parseErr)
			}
			source.Catalog = parsed
			if source.Catalog == nil || len(source.Catalog.Nodes) == 0 {
				return nil, fmt.Errorf("empty registered source")
			}
		}
		verified = append(verified, source)
	}
	return verified, nil
}

func directNames(version registry.Framework, file registry.File) []string {
	switch {
	case file.Role == "catalog" && version.Parser == "nist-oscal-800-53" && file.Format == "oscal-json":
		return []string{"nist-oscal"}
	case file.Role == "catalog" && version.Parser == "nist-csf-2-xlsx" && file.Format == "xlsx":
		return []string{"nist-csf-withdrawals", "nist-csf-references"}
	case file.Role == "mapping workbook" && file.Parser == "nist-olir" && file.Format == "xlsx":
		return []string{"nist-olir"}
	default:
		return nil
	}
}
