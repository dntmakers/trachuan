//go:build frameworksproof

package proof

import (
	"context"
	"sync"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/evaluate"
)

type VectorLog struct {
	release string
	mu      sync.Mutex
	cases   map[string]*vectorUse
}

type vectorUse struct {
	log      *VectorLog
	id       string
	question string
	row      *VectorRow
	defect   bool
	changed  bool
}

type vectorUseKey struct{}

func NewVectorLog(release string) *VectorLog {
	return &VectorLog{release: release, cases: map[string]*vectorUse{}}
}

func (l *VectorLog) Case(ctx context.Context, item evaluate.GoldenCase) context.Context {
	l.mu.Lock()
	defer l.mu.Unlock()
	use, ok := l.cases[item.ID]
	if !ok {
		use = &vectorUse{log: l, id: item.ID, question: item.Question}
		l.cases[item.ID] = use
	}
	use.defect = use.defect || use.question != item.Question
	return context.WithValue(ctx, vectorUseKey{}, use)
}

func observeVector(ctx context.Context, text string, vector embedding.Vector, recipe embedding.Recipe) {
	use, ok := ctx.Value(vectorUseKey{}).(*vectorUse)
	if !ok {
		return
	}
	row, err := NewVectorRow(use.log.release, use.id, vector, recipe)
	use.log.mu.Lock()
	defer use.log.mu.Unlock()
	switch {
	case err != nil || text != use.question:
		use.defect = true
	case use.row == nil:
		use.row = &row
	case *use.row != row:
		use.changed = true
	}
}

func CollectVectorRows(releases []ReplayRelease, logs map[string]*VectorLog) ([]VectorRow, error) {
	if len(logs) != len(releases) {
		return nil, ErrVectorEvidence
	}
	rows := []VectorRow{}
	cases := map[VectorCaseKey]string{}
	changed := false
	for _, release := range releases {
		log := logs[release.Binding.Rel]
		if log == nil || log.release != release.Binding.Rel {
			return nil, ErrVectorEvidence
		}
		used, drifted, err := log.rows(release.Cases)
		if err != nil {
			return nil, err
		}
		changed = changed || drifted
		for _, item := range used {
			rows = append(rows, *item.row)
			cases[VectorCaseKey{Release: log.release, CaseID: item.id}] = item.question
		}
	}
	if err := CheckVectorRows(rows, cases); err != nil {
		return nil, err
	}
	if changed {
		return nil, ErrVectorDisagreement
	}
	return rows, nil
}

func (l *VectorLog) rows(cases []evaluate.GoldenCase) ([]*vectorUse, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var used []*vectorUse
	scored, changed := 0, false
	for _, item := range cases {
		if !scoredCase(item) {
			continue
		}
		scored++
		use, ok := l.cases[item.ID]
		if !ok || use.defect || use.question != item.Question {
			return nil, false, ErrVectorEvidence
		}
		changed = changed || use.changed
		if use.row != nil {
			used = append(used, use)
		}
	}
	if scored != len(l.cases) {
		return nil, false, ErrVectorEvidence
	}
	return used, changed, nil
}

func scoredCase(item evaluate.GoldenCase) bool {
	return item.Adjudication == "accepted" || item.Adjudication == "unverified"
}
