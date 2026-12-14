package parse

import (
	"fmt"
	"slices"
	"strings"
)

type cisBaseline struct {
	cells []cisLine
	span  cisBand
}

func (f cisText) separated(a, b cisBaseline) bool {
	shared := cisBand{min(a.span.min, b.span.min), max(a.span.max, b.span.max)}
	return !f.common(a.cells, shared) || !f.common(b.cells, shared)
}

type cisPlannedLine struct {
	cisBaseline
	line *cisLine
	used int
}

type cisPath struct {
	first, last cisPlannedLine
	ways, from  int
}

type cisChoices struct {
	index, size int
	paths       [2]cisPath
}

type cisControlPlanner struct {
	cisText
	main     cisMain
	geometry cisGeometry
	heading  *cisLine
}

func (f cisControlPlanner) candidate(cells []cisLine, span cisBand, raw []cisLayout) *cisLine {
	result := f.projectCandidate(cells, span, raw)
	if result == nil {
		return nil
	}
	l := &result.line
	if !f.geometry.contentLine(*l) || f.geometry.opener(*l, "Recommendations") || f.heading != nil && !cisAfterHeading(*l, *f.heading) || f.aws && cisAWSGridPosition(*l) {
		return nil
	}
	for i := range raw {
		if _, err := f.unindent(cisLine{layout: &raw[i]}); err != nil {
			return nil
		}
	}
	style, err := cisStyleKind(*l, f.main, &f.cisText)
	if err != nil {
		return nil
	}
	list := -1
	if err = cisOwnLine(l, style, &f.cisText, cisTableMatch{mapping: &result.table}, &list); err != nil {
		return nil
	}
	return l
}

func (f cisControlPlanner) choices(lines []cisLine, raw []cisLayout, index int, cols *[5][]cisLine) (cisChoices, int, error) {
	step := cisChoices{index: index, size: 1}
	if len(raw) > 1 && f.mapping.splitShape(raw[0], raw[1]) {
		step.size = 2
	}
	size := len(raw[0].raw) - strings.Count(raw[0].raw, " ")
	one, span := cisGroup(lines, size)
	first := f.candidate(one, span, raw[:1])
	left := cisPlannedLine{cisBaseline{one, span}, first, 1}
	var second, merged *cisLine
	consumed := len(one)
	if step.size == 1 {
		if first != nil {
			step.paths[0] = cisPath{first: left, last: left}
		}
	} else {
		extra := len(raw[1].raw) - strings.Count(raw[1].raw, " ")
		pair, joint := cisGroup(lines, size+extra)
		consumed = len(pair)
		merged = f.candidate(pair, joint, raw[:2])
		if merged != nil {
			both := cisPlannedLine{cisBaseline{pair, joint}, merged, 2}
			step.paths[1] = cisPath{first: both, last: both}
		}
		if first != nil && len(pair) > len(one) {
			rest, other := cisGroup(pair[len(one):], extra)
			right := cisBaseline{rest, other}
			if f.separated(left.cisBaseline, right) {
				second = f.candidate(rest, other, raw[1:2])
			}
			if second != nil {
				step.paths[0] = cisPath{first: left, last: cisPlannedLine{right, second, 1}}
			}
		}
	}
	if len(step.paths[0].first.cells) == 0 && merged == nil {
		return step, 0, fmt.Errorf("unmatched benchmark layout")
	}
	page := lines[0].page
	if merged != nil {
		for col, text := range merged.mappingCell.values {
			if text == "" {
				continue
			}
			part := 0
			if col >= 2 {
				part = 1
			}
			cols[col] = append(cols[col], cisLine{pciBox: merged.mappingCell.boxes[col], page: page, text: text, layout: &raw[part]})
		}
	} else {
		first.mappingCell.appendColumns(cols, page, &raw[0])
		if second != nil {
			second.mappingCell.appendColumns(cols, page, &raw[1])
		}
	}
	return step, consumed, nil
}

func (f cisControlPlanner) controlPlan(lines []cisLine, layout []cisLayout, before cisBaseline, header []cisTableLine) ([]cisPlannedLine, []cisRowSpan, error) {
	raw := slices.Clone(layout)
	for i := range raw {
		raw[i].order = i
	}
	end := len(raw) - 1
	var cols [5][]cisLine
	var steps []cisChoices
	for i := 0; i < end; {
		step, n, err := f.choices(lines, raw[i:end], i, &cols)
		if err != nil {
			return nil, nil, err
		}
		steps = append(steps, step)
		lines = lines[n:]
		i += step.size
	}
	if end <= 0 || len(lines) == 0 {
		return nil, nil, fmt.Errorf("missing benchmark table evidence")
	}
	footer, span := cisGroup(lines, len(raw[end].raw)-strings.Count(raw[end].raw, " "))
	if len(footer) != len(lines) || !f.common(footer, span) {
		return nil, nil, fmt.Errorf("invalid benchmark footer")
	}
	var bottom float64
	for _, l := range header {
		for _, box := range l.boxes {
			bottom = max(bottom, box.ymax)
		}
	}
	owners := make(map[*cisLayout]int, len(raw))
	rows, err := f.mapping.localRows(cols, bottom, owners)
	if err != nil {
		return nil, nil, err
	}
	if f.database && footer[0].page == 45 && !cisDatabaseWrap(cols[1], owners) {
		return nil, nil, fmt.Errorf("invalid benchmark Controls boundary")
	}
	previous := [2]cisPath{{last: cisPlannedLine{cisBaseline: before}, ways: 1}}
	for i := range steps {
		step := &steps[i]
		for j := range step.paths {
			path := &step.paths[j]
			if len(path.first.cells) == 0 || j == 1 && owners[&raw[step.index]] != owners[&raw[step.index+1]] {
				continue
			}
			for k, prev := range previous {
				if prev.ways > 0 && f.separated(prev.last.cisBaseline, path.first.cisBaseline) {
					path.ways = min(2, path.ways+prev.ways)
					path.from = k
				}
			}
		}
		previous = step.paths
	}
	ways, chosen := 0, 0
	for j, path := range previous {
		if path.ways > 0 && f.separated(path.last.cisBaseline, cisBaseline{footer, span}) {
			ways += path.ways
			chosen = j
		}
	}
	if ways != 1 {
		return nil, nil, fmt.Errorf("nonunique benchmark Controls partition")
	}
	plan := make([]cisPlannedLine, end)
	for i := len(steps) - 1; i >= 0; i-- {
		step := steps[i]
		plan[step.index] = step.paths[chosen].first
		if step.size == 2 && chosen == 0 {
			plan[step.index+1] = step.paths[chosen].last
		}
		chosen = step.paths[chosen].from
	}
	return plan, rows, nil
}
