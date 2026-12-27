package parse

const MaxControlTextBytes = 2_000_000

func ControlTextFits(title, body string, notes, tables []string) bool {
	return max(len(title)+len(body)+textBytes(notes)+textBytes(tables), len(notes)+len(tables)) <= MaxControlTextBytes
}

func textBytes(texts []string) int {
	total := 0
	for _, text := range texts {
		total += len(text)
	}
	return total
}
