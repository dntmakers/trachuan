package parse

func cisStorageUnmarked(pages [][]cisLine) bool {
	expected := [...][2]int{{56, 31}, {158, 24}}
	next := 0
	for _, page := range pages {
		for _, l := range page {
			if !l.layout.overOrdinary {
				continue
			}
			if next == len(expected) || expected[next] != [2]int{l.page, l.layout.physical} {
				return false
			}
			next++
		}
	}
	return next == len(expected)
}

func cisStorageMembership(rows []cisRowSpan, page int) ([8]bool, bool) {
	var groups [8]bool
	if len(rows) != 2 {
		return groups, false
	}
	for i, version := range []string{"v8", "v7"} {
		cells := rows[i].values
		if len(cells[0]) != 1 || cells[0][0].text != version || len(cells[1]) == 0 {
			return groups, false
		}
		for _, column := range cells {
			for _, v := range column {
				if v.page != page {
					return groups, false
				}
			}
		}
		base := i * 4
		groups[base+3] = true
		for slot, marks := range cells[2:] {
			if len(marks) > 0 {
				groups[base+slot] = true
				groups[base+3] = false
			}
		}
	}
	return groups, true
}
