package relate

func distinctTarget(rows []relation, number string, normalize func(string) string) (relation, string) {
	number = normalize(number)
	var selected relation
	found := false
	for _, row := range rows {
		if row.TargetVBPLID == "" || normalize(row.TargetNumber) != number {
			continue
		}
		if found && row.TargetVBPLID != selected.TargetVBPLID {
			return relation{}, "relation_text_ambiguous_target"
		}
		if !found || row.Ordinal < selected.Ordinal {
			selected = row
			found = true
		}
	}
	if !found {
		return relation{}, "relation_text_unlinked_target"
	}
	return selected, ""
}
