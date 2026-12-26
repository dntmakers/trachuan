package parse

import "fmt"

func (m cisMain) separator(prev, l cisLine) (string, error) {
	switch {
	case l.list:
		return "\n", nil
	case l.style.wrap, l.page != prev.page:
		return " ", nil
	case l.ymin-prev.ymax > m.paragraphGap:
		return "\n\n", nil
	case l.block == prev.block || prev.continues(l):
		return " ", nil
	}
	return "", fmt.Errorf("ambiguous benchmark paragraph")
}

func (l cisLine) continues(next cisLine) bool {
	if len(l.fragments) == 0 {
		return false
	}
	last := l.fragments[len(l.fragments)-1]
	return next.block == last.block && next.index == last.index+1
}
