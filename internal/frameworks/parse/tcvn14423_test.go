package parse

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	tcvn14423TestName = "tcvn14423-2025-ocr"
	tcvn14423TestSHA  = "29e90f480e2cf2e2a7e0acd9559e62f6c79e8ca03f435426ecf1adcf08660932"
)

var (
	tcvn14423TestSplit = []string{"4.2", "4.4.2.4", "4.12.1", "5.1", "5.2", "5.3", "5.6", "5.8", "5.9"}
	tcvn14423TestWrap  = []string{"4.5.2.1", "4.13.2.2", "5.3.2.3", "5.5.2.3", "5.13.2.2", "5.13.2.3", "5.14.2.2", "5.16.2.8"}
)

func tcvn14423TestTitle(citation string) string {
	switch {
	case slices.Contains(tcvn14423TestSplit, citation):
		return "Vườn có bướm"
	case slices.Contains(tcvn14423TestWrap, citation):
		return "Mục trái mận trong vườn"
	}
	return "Mục trái mận"
}

func TestTCVN14423OCR_ParsesEditionLayout(t *testing.T) {
	count := 249
	result, err := Default().ParsePages(tcvn14423TestName, tcvn14423Fixture(), "", "", tcvn14423TestSHA, &count)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateOCRResult(result, &count); err != nil {
		t.Fatal(err)
	}
	if len(result.Nodes) != count {
		t.Fatalf("got %d nodes, want %d", len(result.Nodes), count)
	}
	nodes := map[string]Node{}
	for i, node := range result.Nodes {
		if node.Ordinal != i || node.CitationNorm != node.Citation || node.Title != "" || node.Status != "active" {
			t.Fatalf("invalid node metadata for %s", node.Citation)
		}
		if want := tcvn14423TestTitle(node.Citation); node.PublisherTitle != want {
			t.Errorf("%s title = %q, want %q", node.Citation, node.PublisherTitle, want)
		}
		for _, filler := range []string{"Vườn có bướm", "trong vườn"} {
			if strings.HasPrefix(node.Body, filler) {
				t.Errorf("%s body starts with title continuation %q", node.Citation, filler)
			}
		}
		nodes[node.Citation] = node
	}
	for _, want := range []struct {
		citation, parent, kind, title, body string
	}{
		{"4", "", "clause", "Mục trái mận", ""},
		{"4.1", "4", "clause", "Mục trái mận", ""},
		{"4.1.1", "4.1", "control", "Mục trái mận", "Quả mận tím."},
		{"4.2", "4", "clause", "Vườn có bướm", ""},
		{"4.4.2.4", "4.4.2", "control", "Vườn có bướm", "Quả mận tím."},
		{"4.5.2.1", "4.5.2", "control", "Mục trái mận trong vườn", "Quả mận tím."},
		{"4.7.2.1", "4.7.2", "control", "Mục trái mận", "Quả mận tím."},
		{"4.11.1", "4.11", "control", "Mục trái mận", "Mận hồng và hoa trắng."},
		{"4.14.2", "4.14", "control", "Mục trái mận", "Thân cây thấp."},
		{"4.15.2.4", "4.15.2", "control", "Mục trái mận", "Mận hồng còn sót lại.\na) Quả xanh."},
		{"5", "", "clause", "Mục trái mận", ""},
		{"5.1", "5", "clause", "Vườn có bướm", ""},
		{"5.7.2.2", "5.7.2", "control", "Mục trái mận", "Quả ở 4.1.\na) Mận non.\n- Mận tía.\n\nb) Hoa vàng.\n- Hoa hồng."},
		{"5.11.2.4", "5.11.2", "control", "Mục trái mận", "Cành mận thấp."},
		{"5.13.2.3", "5.13.2", "control", "Mục trái mận trong vườn", "Quả mận tím."},
		{"5.18.2.6", "5.18.2", "control", "Mục trái mận", "Quả mận tím."},
	} {
		n, ok := nodes[want.citation]
		if !ok {
			t.Fatalf("missing %s", want.citation)
		}
		parent := -1
		if want.parent != "" {
			parent = nodes[want.parent].Ordinal
		}
		if n.Parent != parent || n.Kind != want.kind || n.PublisherTitle != want.title || n.Body != want.body {
			t.Errorf("%s = %+v, want parent %d, kind %s, title %q, body %q", want.citation, n, parent, want.kind, want.title, want.body)
		}
	}
}

func TestTCVN14423OCR_RejectsInvalidStructure(t *testing.T) {
	for _, tc := range []struct {
		name     string
		page     int
		from, to string
		want     string
	}{
		{"short reading", 0, "", "", "page count"},
		{"missing cover identifier", 1, "TCVN 14423:2025", "Giấy màu xanh", "furniture"},
		{"missing numbered footer", 3, "\n4\n", "\n9\n", "furniture"},
		{"early required header", 6, "Bìa có hoa\nTCVN 14423:2025", "TCVN 14423:2025\nBìa có hoa", "furniture"},
		{"missing running identifier", 18, "TCVN 14423:2025", "Giấy màu xanh", "furniture"},
		{"duplicate running identifier", 18, "Quả mận tím.", "TCVN 14423:2025\nQuả mận tím.", "furniture"},
		{"missing first root", 10, "4 Mục", "3 Mục", "required region"},
		{"missing opening section", 10, "4.1 Mục", "4.2 Mục", "required region"},
		{"missing second root", 25, "5 Mục", "4 Mục", "required region"},
		{"missing last leaf", 47, "5.18.2.6 Mục trái mận\nQuả mận tím.\n", "", "required region"},
		{"missing end marker", 48, "[1]", "[3]", "required region"},
		{"ambiguous start", 10, "Từ ngoài vùng.", "4 Mục trái mận", "required region"},
		{"out of order", 11, "4.1.2.1 Mục", "4.1.2.3 Mục", "heading order"},
		{"duplicate", 11, "4.1.2.2 Mục", "4.1.2.1 Mục", "heading order"},
		{"closed parent", 11, "4.1.2.2 Mục", "4.1.1.1 Mục", "heading parent"},
		{"missing parent", 11, "4.1.1 Mục", "4.1.2.1 Mục", "heading parent"},
		{"zero component", 11, "4.1.2.2 Mục", "4.1.2.0 Mục", "invalid heading"},
		{"leading zero", 11, "4.1.2.2 Mục", "4.01.2.2 Mục", "invalid heading"},
		{"excess depth", 11, "4.1.2.2 Mục", "4.1.2.2.1 Mục", "invalid heading"},
		{"missing inline title", 11, "4.1.1 Mục trái mận", "4.1.1", "heading title"},
		{"missing split title", 12, "4.2\nVườn có bướm\n", "4.2\n", "heading title"},
		{"missing wrapped title before list", 14, "trong vườn\n", "a) Hoa đỏ.\n", "heading title"},
		{"missing body", 11, "4.1.1 Mục trái mận\nQuả mận tím.\n", "4.1.1 Mục trái mận\n", "control body"},
		{"dangling list marker", 34, "-\nMận tía.\n", "-\n", "list item"},
		{"body on clause", 11, "4.1.2 Mục trái mận\n", "4.1.2 Mục trái mận\nMột lá rơi.\n", "clause body"},
		{"too few nodes", 11, "4.1.2.5 Mục trái mận\nQuả mận tím.\n", "", "control count"},
		{"too many nodes", 11, "4.1.2.5 Mục trái mận\nQuả mận tím.\n", "4.1.2.5 Mục trái mận\nQuả mận tím.\n4.1.2.6 Mục trái mận\nQuả mận tím.\n", "control count"},
		{"chapter five heading in body", 11, "4.1.1 Mục trái mận\n", "4.1.1 Mục trái mận\n5 Mục giả\n", "outside required region"},
		{"chapter four heading in body", 11, "4.1.1 Mục trái mận\n", "4.1.1 Mục trái mận\n4 Mục giả\n", "outside required region"},
		{"inline title on split citation", 12, "4.2\nVườn có bướm\n", "4.2 Vườn có bướm\n", "heading title layout"},
		{"no second bibliography entry", 48, "[2] Hàng hoa đỏ.\n", "Hàng hoa đỏ.\n", "missing required region end marker"},
		{"duplicate second bibliography entry", 48, "[2] Hàng hoa đỏ.\n", "[2] Hàng hoa đỏ.\n[2] Hàng hoa đỏ.\n", "invalid required region end marker"},
		{"second bibliography entry before prose", 48, "Hàng hoa tím.\n[2] Hàng hoa đỏ.\n", "[2] Hàng hoa đỏ.\n", "invalid required region end marker"},
		{"non-prose bibliography line", 48, "Hàng hoa tím.\n", "123 Hàng hoa tím.\n", "invalid required region end marker"},
		{"second paragraph break in joined node", 20, "Mận hồng\n\nvà hoa trắng.\n", "Mận hồng\n\nvà hoa\n\ntrắng.\n", "paragraph break"},
		{"no paragraph break in joined node", 20, "Mận hồng\n\nvà hoa trắng.\n", "Mận hồng\nvà hoa trắng.\n", "paragraph break"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pages := tcvn14423Fixture()
			if tc.page == 0 {
				pages = pages[:47]
			} else {
				if !strings.Contains(pages[tc.page-1], tc.from) {
					t.Fatal("fixture mutation did not match")
				}
				pages[tc.page-1] = strings.Replace(pages[tc.page-1], tc.from, tc.to, 1)
			}
			count := 249
			_, err := Default().ParsePages(tcvn14423TestName, pages, "", "", tcvn14423TestSHA, &count)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestTCVN14423OCR_RejectsTitleCitationOnAnotherPage(t *testing.T) {
	pages := tcvn14423Fixture()
	pages[10] = strings.TrimSuffix(pages[10], "12\n") + "4.2\nVườn có bướm\n12\n"
	pages[11] = strings.Replace(pages[11], "4.2\nVườn có bướm\n", "", 1)
	count := 249
	_, err := Default().ParsePages(tcvn14423TestName, pages, "", "", tcvn14423TestSHA, &count)
	if err == nil || !strings.Contains(err.Error(), "heading title layout") {
		t.Fatalf("got %v, want heading title layout", err)
	}
}

func TestTCVN14423OCR_RejectsFurnitureOnlyPage(t *testing.T) {
	pages := tcvn14423Fixture()
	pages[10] = "TCVN 14423:2025\n12\n"
	count := 249
	_, err := Default().ParsePages(tcvn14423TestName, pages, "", "", tcvn14423TestSHA, &count)
	if err == nil || !strings.Contains(err.Error(), "missing page payload") {
		t.Fatalf("got %v, want missing page payload", err)
	}
}

func TestTCVN14423OCR_RequiresFingerprintAndCount(t *testing.T) {
	count, wrongCount := 249, 248
	for _, tc := range []struct {
		name, sha, want string
		count           *int
	}{
		{"fingerprint", strings.Repeat("a", 64), "fingerprint", &count},
		{"no expected count", tcvn14423TestSHA, "count unset", nil},
		{"wrong expected count", tcvn14423TestSHA, "control count", &wrongCount},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Default().ParsePages(tcvn14423TestName, tcvn14423Fixture(), "", "", tc.sha, tc.count)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func tcvn14423Fixture() []string {
	const id = "TCVN 14423:2025\n"
	pages := make([]string, 48)
	pages[0] = "Bìa có hoa\nGiấy vàng\n" + id + "Màu hoa nhạt.\n"
	for page := 2; page <= 5; page++ {
		pages[page-1] = "Từ ngoài vùng.\n4 Mục giả\n5.18 Mục giả\n"
	}
	pages[5] = "Bìa có hoa\n" + id + "Các hàng màu vàng.\n"
	for page := 7; page <= 47; page++ {
		pages[page-1] = id
		if page < 10 {
			pages[page-1] += "Bìa có hoa.\n"
		}
	}
	pages[9] += "Từ ngoài vùng.\n"
	pages[23] += "Thân cây thấp.\n"
	pages[24] += "còn sót lại.\na) Quả xanh.\n"
	pages[39] = "\n" + id + "thấp.\n"
	pages[47] = "Vườn có bướm\n" + id + "[1]\n\nHàng hoa tím.\n[2] Hàng hoa đỏ.\n"

	startPage := map[string]int{
		"4": 10, "4.1.1": 11, "4.2": 12, "4.3": 13, "4.4.2.4": 14,
		"4.5.2.2": 15, "4.6": 16, "4.6.2.4": 17, "4.7.2.1": 18, "4.9": 19,
		"4.10": 20, "4.12": 21, "4.12.2.2": 22, "4.13": 23, "4.15": 24,
		"5": 25, "5.2": 26, "5.3": 27, "5.3.2.3": 28, "5.4": 29,
		"5.4.2.4": 30, "5.5.2.3": 31, "5.6.2.2": 32, "5.7": 33, "5.7.2.2": 34,
		"5.8.2": 35, "5.9": 36, "5.9.2.4": 37, "5.10": 38, "5.11": 39,
		"5.12": 40, "5.13": 41, "5.14": 42, "5.15": 43, "5.16": 44,
		"5.17": 45, "5.18": 46, "5.18.2.3": 47,
	}
	page := 10
	add := func(citation string, leaf bool) {
		if nextPage, ok := startPage[citation]; ok {
			page = nextPage
		}
		title := " Mục trái mận\n"
		switch {
		case slices.Contains(tcvn14423TestSplit, citation):
			title = "\nVườn có bướm\n"
		case slices.Contains(tcvn14423TestWrap, citation):
			title += "trong vườn\n"
		}
		pages[page-1] += citation + title
		if !leaf {
			return
		}
		body := "Quả mận tím.\n"
		switch citation {
		case "4.11.1":
			body = "Mận hồng\n\nvà hoa trắng.\n"
		case "4.14.2":
			body = ""
		case "4.15.2.4":
			body = "Mận hồng\n\n"
		case "5.7.2.2":
			body = "Quả ở 4.1.\na) Mận non.\n  -\nMận tía.\n\nb) Hoa vàng.\n- Hoa hồng.\n"
		case "5.11.2.4":
			body = "Cành mận\n"
		}
		pages[page-1] += body
	}
	for _, root := range []int{4, 5} {
		sections := 15
		if root == 5 {
			sections = 18
		}
		add(strconv.Itoa(root), false)
		for section := 1; section <= sections; section++ {
			prefix := fmt.Sprintf("%d.%d", root, section)
			add(prefix, false)
			add(prefix+".1", true)
			branch := prefix + ".2"
			leaf := prefix == "4.14"
			add(branch, leaf)
			if leaf {
				continue
			}
			children := 4
			if root == 4 && prefix != "4.15" || prefix == "5.7" {
				children = 5
			}
			if prefix == "5.16" {
				children = 8
			}
			if prefix == "5.18" {
				children = 6
			}
			for child := 1; child <= children; child++ {
				add(branch+"."+strconv.Itoa(child), true)
			}
		}
	}
	lines := strings.Split(strings.TrimPrefix(pages[17], id), "\n")
	pages[17] = strings.Join(slices.Insert(lines, 1, "", strings.TrimSpace(id)), "\n")
	for page := 2; page <= 48; page++ {
		pages[page-1] += strconv.Itoa(page+1) + "\n"
	}
	return pages
}
