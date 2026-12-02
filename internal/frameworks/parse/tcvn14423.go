package parse

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	tcvn14423SHA        = "29e90f480e2cf2e2a7e0acd9559e62f6c79e8ca03f435426ecf1adcf08660932"
	tcvn14423PageCount  = 48
	tcvn14423NodeCount  = 249
	tcvn14423FirstPage  = 10
	tcvn14423SecondPage = 25
	tcvn14423LastPage   = 47
	tcvn14423LastLeaf   = "5.18.2.6"
	tcvn14423JoinPage   = 20
	tcvn14423JoinLeaf   = "4.11.1"
)

func parseTCVN14423Pages(pages []string, sourceSHA string, expected *int) (*Result, error) {
	if sourceSHA != tcvn14423SHA {
		return nil, fmt.Errorf("source fingerprint mismatch")
	}
	if len(pages) != tcvn14423PageCount {
		return nil, fmt.Errorf("page count mismatch")
	}
	if expected == nil {
		return nil, fmt.Errorf("expected control count unset")
	}
	if *expected != tcvn14423NodeCount {
		return nil, fmt.Errorf("control count mismatch")
	}
	p := tcvn14423Parser{
		heading:  regexp.MustCompile(`^([45](?:\.[^ \t]*)?)(?:[ \t]+(.*))?$`),
		nodes:    make([]Node, 0, tcvn14423NodeCount),
		children: make([]int, 0, tcvn14423NodeCount),
	}
	for i, text := range pages {
		page := i + 1
		if err := p.readPage(page, text); err != nil {
			return nil, fmt.Errorf("physical page %d: %w", page, err)
		}
	}
	if len(p.nodes) == 0 || p.nodes[len(p.nodes)-1].Citation != tcvn14423LastLeaf {
		return nil, fmt.Errorf("missing required region end")
	}
	p.closeBody()
	for i, node := range p.nodes {
		if err := tcvn14423ValidateNode(node, p.children[i]); err != nil {
			return nil, fmt.Errorf("citation %s: %w", node.Citation, err)
		}
	}
	return finish(p.nodes, nil, expected)
}

type tcvn14423Parser struct {
	heading  *regexp.Regexp
	nodes    []Node
	children []int
	body     tcvnBody
	joins    int
}

func (p *tcvn14423Parser) readPage(page int, text string) error {
	lines, err := tcvn14423Payload(page, text)
	if err != nil {
		return err
	}
	switch {
	case page < tcvn14423FirstPage:
		return nil
	case page > tcvn14423LastPage:
		return tcvn14423Bibliography(lines)
	case page == tcvn14423FirstPage:
		start := len(lines) - 2
		if start < 0 || p.citation(lines[start]) != "4" || p.citation(lines[start+1]) != "4.1" {
			return fmt.Errorf("missing required region start")
		}
		for _, line := range lines[:start] {
			if p.citation(line) == "4" {
				return fmt.Errorf("ambiguous required region start")
			}
		}
		lines = lines[start:]
	case page == tcvn14423SecondPage:
		found := false
		for i, line := range lines {
			if p.citation(line) == "5" {
				found = i+1 < len(lines) && p.citation(lines[i+1]) == "5.1"
				break
			}
		}
		if !found {
			return fmt.Errorf("missing required region transition")
		}
	}
	p.body.gap = false
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		match := p.heading.FindStringSubmatch(line)
		if match == nil {
			if err := p.addBody(page, lines, i); err != nil {
				return err
			}
			continue
		}
		citation, title := match[1], strings.TrimSpace(match[2])
		if !tcvn14423Citation(citation) {
			return fmt.Errorf("invalid heading citation")
		}
		if (citation == "4" && (page != tcvn14423FirstPage || len(p.nodes) != 0)) ||
			(citation == "5" && page != tcvn14423SecondPage) ||
			(citation == tcvn14423LastLeaf && page != tcvn14423LastPage) {
			return fmt.Errorf("heading outside required region")
		}
		more, consumed, err := tcvn14423Title(page, citation, title, lines[i+1:])
		if err != nil {
			return err
		}
		if err := p.openHeading(citation, more); err != nil {
			return err
		}
		i += consumed
	}
	if page == tcvn14423JoinPage && p.joins != 1 {
		return fmt.Errorf("invalid paragraph break")
	}
	return nil
}

func (p *tcvn14423Parser) citation(line string) string {
	if match := p.heading.FindStringSubmatch(line); match != nil {
		return match[1]
	}
	return ""
}

func tcvn14423Citation(citation string) bool {
	if !validCitation(citation) || strings.Count(citation, ".") > 3 {
		return false
	}
	for component := range strings.SplitSeq(citation, ".") {
		if component == "" || component[0] == '0' || strings.Trim(component, "0123456789") != "" {
			return false
		}
	}
	return true
}

func (p *tcvn14423Parser) openHeading(citation, title string) error {
	if len(p.nodes) == tcvn14423NodeCount {
		return fmt.Errorf("control count mismatch")
	}
	parent := -1
	if dot := strings.LastIndexByte(citation, '.'); dot >= 0 {
		parent = len(p.nodes) - 1
		for parent >= 0 && p.nodes[parent].Citation != citation[:dot] {
			parent = p.nodes[parent].Parent
		}
		if parent < 0 {
			return fmt.Errorf("missing heading parent")
		}
		if citation[dot+1:] != strconv.Itoa(p.children[parent]+1) {
			return fmt.Errorf("invalid heading order")
		}
		p.nodes[parent].Kind = "clause"
		p.children[parent]++
	} else if citation == "5" && len(p.nodes) > 0 && strings.HasPrefix(p.nodes[len(p.nodes)-1].Citation, "5") {
		return fmt.Errorf("invalid heading order")
	}
	p.closeBody()
	p.nodes = append(p.nodes, Node{Citation: citation, Kind: "control", Parent: parent, Ordinal: len(p.nodes), PublisherTitle: title, Status: "active"})
	p.children = append(p.children, 0)
	return nil
}

func (p *tcvn14423Parser) closeBody() {
	if len(p.nodes) > 0 {
		p.nodes[len(p.nodes)-1].Body = p.body.text.String()
	}
	p.body = tcvnBody{}
}

func (p *tcvn14423Parser) addBody(page int, lines []string, i int) error {
	line := strings.TrimSpace(lines[i])
	if len(p.nodes) == 0 {
		return fmt.Errorf("missing heading for body")
	}
	if line == "" && page == tcvn14423JoinPage && p.nodes[len(p.nodes)-1].Citation == tcvn14423JoinLeaf &&
		i > 0 && i+1 < len(lines) && !tcvnListItem(strings.TrimSpace(lines[i-1])) && tcvn14423Prose(lines[i+1]) {
		p.joins++
		return nil
	}
	if line == "-" && (i+1 == len(lines) || !tcvn14423Prose(lines[i+1])) {
		return fmt.Errorf("missing list item text")
	}
	p.body.add(line)
	return nil
}

func tcvn14423Prose(line string) bool {
	line = strings.TrimSpace(line)
	first, _ := utf8.DecodeRuneInString(line)
	return unicode.IsLetter(first) && !tcvnListItem(line)
}

func tcvn14423ValidateNode(node Node, children int) error {
	citation := node.Citation
	switch strings.Count(citation, ".") {
	case 0:
		if (citation == "4" && children != 15) || (citation == "5" && children != 18) {
			return fmt.Errorf("invalid chapter sections")
		}
	case 1:
		if children != 2 {
			return fmt.Errorf("invalid section children")
		}
	case 2:
		branch := strings.HasSuffix(citation, ".2") && citation != "4.14.2"
		if branch != (children > 0) {
			return fmt.Errorf("invalid subsection children")
		}
	}
	if node.Kind == "control" && node.Body == "" {
		return fmt.Errorf("missing control body")
	}
	if node.Kind == "clause" && node.Body != "" {
		return fmt.Errorf("unexpected clause body")
	}
	return nil
}
