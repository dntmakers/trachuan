package build

import (
	"context"
	"sort"

	"danny.vn/trachuan/internal/frameworks/registry"
	"github.com/jackc/pgx/v5/pgconn"
)

type sourceFileDB interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func loadSourceFiles(ctx context.Context, tx sourceFileDB, d databaseInputs, ids databaseIDs) error {
	id := 0
	for _, v := range d.versions {
		selected, err := v.SelectedSourceWithTable(d.parserTable)
		if err != nil {
			return hide("select source file", err)
		}
		entry, _ := d.parserTable.Requirements(v.Parser)
		ocrComplete := true
		if entry.OCRPages {
			for _, gap := range d.gaps {
				if gap.Code == v.Code && gap.Version == v.Version && (gap.Kind == "ocr_blocked" || gap.Kind == "ocr_flagged") {
					ocrComplete = false
				}
			}
		}
		files := append([]registry.File{}, v.Files...)
		sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
		for _, file := range files {
			switch file.Role {
			case "catalog", "text", "mapping workbook":
			default:
				continue
			}
			id++
			role := file.Role
			if role == "mapping workbook" {
				role = "mapping"
			}
			textSource := "structured"
			if file.Role == "text" && file.Format == "pdf" {
				textSource = "pdf_text"
			}
			isSelected := file.Path == selected.Path
			complete := isSelected
			if isSelected && entry.OCRPages {
				textSource = "ocr"
				complete = ocrComplete
			}
			if source, ok := d.textSources[versionKey(v.Code, v.Version)]; ok && isSelected {
				textSource = source
			}
			//nolint:misspell // Match the registry field names.
			_, err := tx.Exec(ctx, `INSERT INTO source_file(id,version_id,name,role,sha256,size,licence_kind,text_source,text_complete) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id, ids.versions[versionKey(v.Code, v.Version)], file.Path, role, file.SHA256, file.Size, v.LicenceKind, textSource, complete)
			if err != nil {
				return hide("load source file", err)
			}
		}
	}
	return nil
}
