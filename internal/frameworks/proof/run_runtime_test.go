//go:build frameworksproof

package proof

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/evaluate"
	"danny.vn/trachuan/internal/releaseverify"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/stretchr/testify/require"
)

type questionSource struct {
	*vectorSource
	questions []string
	errs      map[string]error
}

func (s *questionSource) Embed(_ context.Context, text string) (embedding.Vector, error) {
	s.questions = append(s.questions, text)
	return s.vector, s.errs[text]
}

type documentService struct {
	syntheticEmbedder
	recipe string
	checks int
	err    error
}

func (d *documentService) Recipe() string {
	if d.recipe != "" {
		return d.recipe
	}
	return d.syntheticEmbedder.Recipe()
}
func (d *documentService) Check(context.Context) error { d.checks++; return d.err }

func servicesFrozen(t *testing.T) *Frozen {
	t.Helper()
	dense := json.RawMessage(denseBytes(t))
	cases := func(questions ...string) FrozenEvidence {
		var evidence FrozenEvidence
		for _, question := range questions {
			evidence.Cases = append(evidence.Cases, build.GoldenCase{ID: question, Question: question})
		}
		return evidence
	}
	return &Frozen{
		ID: testID, Pools: []FrozenPool{{Name: "base", Baseline: FrozenPoolRelease{Rel: "20990111"}, Trial: FrozenPoolRelease{Rel: "20990112"}}},
		Baseline: FrozenBaseline{Active: FrozenActiveBaseline{Rel: activeRel}, Recorded: map[string]FrozenRecordedRun{"two": {Rel: twoRel}, "eight": {Rel: eightRel}}},
		Runtime:  FrozenRuntime{Current: dense, Predecessor: dense, Recorded: map[string]json.RawMessage{"two": dense, "eight": dense}},
		Evidence: map[string]FrozenEvidence{
			activeRel: cases("shared", "signed"), twoRel: cases("shared", "two"), eightRel: cases("eight"),
			"20990111": cases("shared", "pool"), "20990112": cases("pool", "shared"),
		},
	}
}

func TestOpenRunServices_WarmsEveryFrozenCaseOnce(t *testing.T) {
	source := &questionSource{vectorSource: validVectorSource()}
	documents := &documentService{}
	services, err := OpenRunServices(t.Context(), servicesFrozen(t), source, documents)
	require.NoError(t, err)
	require.Equal(t, 1, documents.checks)
	require.Equal(t, []string{"shared", "signed", "two", "eight", "pool"}, source.questions)
	require.NoError(t, services.Queries().PrepareRequired(t.Context(), []evaluate.GoldenCase{{Question: "shared"}, {Question: "pool"}}))
	require.Len(t, source.questions, 5)
}

func TestOpenRunServices_RefusesBeforeAnyBuild(t *testing.T) {
	plain := errors.New("invented")
	other := json.RawMessage(strings.Replace(string(denseBytes(t)), `"version":1`, `"version":9`, 1))
	require.NotEqual(t, string(denseBytes(t)), string(other))
	for _, tc := range []struct {
		name   string
		change func(*Frozen, *questionSource, *documentService)
		want   string
	}{
		{"predecessor recipe", func(f *Frozen, _ *questionSource, _ *documentService) { f.Runtime.Predecessor = other }, CodeRuntime},
		{"recorded recipe", func(f *Frozen, _ *questionSource, _ *documentService) { f.Runtime.Recorded["eight"] = other }, CodeRuntime},
		{"missing recorded recipe", func(f *Frozen, _ *questionSource, _ *documentService) { delete(f.Runtime.Recorded, "two") }, CodeRuntime},
		{"unsupported recipe", func(f *Frozen, _ *questionSource, _ *documentService) {
			f.Runtime.Current, f.Runtime.Predecessor = other, other
			f.Runtime.Recorded = map[string]json.RawMessage{"two": other, "eight": other}
		}, CodeRuntime},
		{"query recipe", func(_ *Frozen, s *questionSource, _ *documentService) { s.recipe.Runtime = "invented" }, CodeRuntime},
		{"query service", func(_ *Frozen, s *questionSource, _ *documentService) { s.failure = plain }, CodeRuntime},
		{"query service deadline", func(_ *Frozen, s *questionSource, _ *documentService) { s.failure = context.DeadlineExceeded }, CodeRuntime},
		{"document recipe", func(_ *Frozen, _ *questionSource, d *documentService) { d.recipe = "invented" }, CodeRuntime},
		{"document service", func(_ *Frozen, _ *questionSource, d *documentService) { d.err = plain }, CodeRuntime},
		{"document service deadline", func(_ *Frozen, _ *questionSource, d *documentService) { d.err = context.DeadlineExceeded }, CodeRuntime},
		{"one question", func(_ *Frozen, s *questionSource, _ *documentService) { s.errs = map[string]error{"pool": plain} }, CodeRuntime},
		{"one question deadline", func(_ *Frozen, s *questionSource, _ *documentService) {
			s.errs = map[string]error{"pool": context.DeadlineExceeded}
		}, CodeRuntime},
		{"missing evidence", func(f *Frozen, _ *questionSource, _ *documentService) { delete(f.Evidence, "20990112") }, CodeInternal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frozen, source, documents := servicesFrozen(t), &questionSource{vectorSource: validVectorSource()}, &documentService{}
			tc.change(frozen, source, documents)
			services, err := OpenRunServices(t.Context(), frozen, source, documents)
			require.Nil(t, services)
			require.Equal(t, tc.want, Code(err))
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := OpenRunServices(ctx, servicesFrozen(t), validVectorSource(), &documentService{})
	require.Equal(t, CodeCancelled, Code(err))
	_, err = OpenRunServices(t.Context(), servicesFrozen(t), validVectorSource(), nil)
	require.Equal(t, CodeInternal, Code(err))
}

func TestPinnedQueryCache_ServiceDeadlineIsRuntime(t *testing.T) {
	source := validVectorSource()
	source.failure = context.DeadlineExceeded
	_, err := NewPinnedQueryCache(t.Context(), denseBytes(t), source)
	require.Equal(t, CodeRuntime, Code(err))
	for _, tc := range []struct {
		cause error
		want  string
	}{
		{context.DeadlineExceeded, CodeRuntime},
		{errors.Join(context.Canceled, errors.New("invented")), CodeRuntime},
		{errors.Join(context.DeadlineExceeded, releaseverify.ErrUnsafePath), CodeUnsafePath},
	} {
		cache, err := NewPinnedQueryCache(t.Context(), denseBytes(t), failingEmbedSource{cause: tc.cause})
		require.NoError(t, err)
		for range 2 {
			_, err = cache.Embed(t.Context(), "invented")
			require.Equal(t, tc.want, Code(err))
		}
		err = cache.PrepareRequired(t.Context(), []evaluate.GoldenCase{{Question: "invented"}})
		require.Equal(t, tc.want, Code(err))
	}
}

var _ retrieval.Embedder = (*questionSource)(nil)
