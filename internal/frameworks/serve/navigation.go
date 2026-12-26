package serve

import (
	"slices"
	"sort"
)

const navigationControlBytes = 16

type OutlineRequest struct{ Release, Handle string }

type OutlineEntry struct {
	Outline
	Depth int `json:"depth"`
}

type OutlineResponse struct {
	Metadata
	Entries []OutlineEntry `json:"entries,omitempty"`
}

func (e *Engine) orderControls() error {
	for _, part := range e.partitions {
		if err := e.reservePartitionMemory(int64(navigationControlBytes * len(part.controls))); err != nil {
			return err
		}
		part.ordered = make([]*control, 0, len(part.controls))
		for _, c := range part.controls {
			part.ordered = append(part.ordered, c)
		}
		sort.Slice(part.ordered, func(i, j int) bool { return e.less(part.ordered[i], part.ordered[j]) })
		for i, c := range part.ordered {
			c.position = i
		}
	}
	return nil
}

func (c *control) outline() Outline { return Outline{c.citation, c.kind, c.title} }

func (c *control) outlineEntry() OutlineEntry { return OutlineEntry{c.outline(), len(c.path)} }

func (p *partition) neighbor(position int) *Outline {
	if position < 0 || position >= len(p.ordered) {
		return nil
	}
	entry := p.ordered[position].outline()
	return &entry
}

func (e *Engine) controlHead(v version, c *control, readable bool) *ReadHead {
	part := e.partitions[v.id]
	return &ReadHead{
		Handle: v.handle + "#" + encodeCitation(c.citation), Citation: c.citation, Kind: c.kind, Path: slices.Clone(c.path),
		Title: c.title, Status: c.status, Lineage: c.lineage, Access: v.info.Access, TextWithheld: !readable,
		FrameworkName: v.info.Name, Previous: part.neighbor(c.position - 1), Following: part.neighbor(c.position + 1),
	}
}

func (e *Engine) Outline(r OutlineRequest, caller Caller) (OutlineResponse, error) {
	response := OutlineResponse{Metadata: e.metadata(e.project(caller), caller)}
	h, err := e.parseEditionHandle(r.Handle)
	if err != nil || h.citation != "" {
		return response, ErrInvalidHandle
	}
	if !e.releaseMatches(r.Release) {
		return response, ErrReleaseExpired
	}
	v, exists := e.versionFor(h)
	if !exists {
		return response, ErrNotFound
	}
	ordered := e.partitions[v.id].ordered
	response.Entries = make([]OutlineEntry, len(ordered))
	for i, c := range ordered {
		response.Entries[i] = c.outlineEntry()
	}
	return response, nil
}
