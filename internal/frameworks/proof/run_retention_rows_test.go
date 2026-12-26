//go:build frameworksproof

package proof

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/stretchr/testify/require"
)

func retentionLines(t *testing.T) ([][]byte, []RetentionInput) {
	t.Helper()
	first, second := retentionInput("20990112", "fw-b", "fw-c"), retentionInput("20990114", "fw-b")
	first.score("free-a", "public", "open", matrixMiss)
	first.score("free-a", "public", "filtered", build.CaseOutcome{Miss: true, Error: true, Abstention: "error"})
	second.score("free-b", "licensed", "filtered", matrixMiss)
	second.score("free-b", "licensed", "open", build.CaseOutcome{Miss: true, Error: true, Abstention: "error"})
	rows := []RetentionRow{}
	for _, in := range []RetentionInput{second, first} {
		collected, err := CollectRetention(t.Context(), retentionEngine(func(caller, question, mode string) (serve.Response, error) {
			switch {
			case caller == "fw-b" && question == "private-free-b" && mode == "filtered":
				return serve.Response{}, serve.ErrInvalidRequest
			case caller == "fw-c" && question == "private-free-b" && mode == "filtered":
				return serve.Response{}, nil
			}
			return retained(caller, question, mode)
		}), in)
		require.NoError(t, err)
		rows = append(rows, collected...)
	}
	require.Len(t, rows, 16)
	encoded, err := EncodeRetention(rows)
	require.NoError(t, err)
	want := []RetentionInput{second, first}
	decoded, err := DecodeRetention(bytes.NewReader(encoded), want)
	require.NoError(t, err)
	require.Equal(t, append(slices.Clone(rows[4:]), rows[:4]...), decoded)
	lines := bytes.SplitAfter(encoded, []byte("\n"))
	require.Len(t, lines, 17)
	return lines[:16], want
}

const (
	retainedFull = iota + 3
	retainedMixed
	_
	lostFull
	failedMixed
	lostMixed
	keptFull
	keptMixed
)

func TestDecodeRetention_ClosesEveryRow(t *testing.T) {
	lines, want := retentionLines(t)
	require.Contains(t, string(lines[retainedFull]), `"caller":"full"`)
	require.Contains(t, string(lines[retainedFull]), `"free_rank":0`)
	for _, line := range lines[:3] {
		require.Contains(t, string(line), `"free_error":true`)
		require.Contains(t, string(line), `"mode":"filtered","pass":false,"rank":1,"reason":"retention"`)
	}
	require.Contains(t, string(lines[retainedMixed]), `"caller":"fw-b"`)
	require.Contains(t, string(lines[lostFull]), `"case_id":"free-b"`)
	require.Contains(t, string(lines[failedMixed]), `"error":true`)
	require.Contains(t, string(lines[lostMixed]), `"reason":"retention"`)
	require.Contains(t, string(lines[keptFull]), `"mode":"open"`)
	require.Contains(t, string(lines[keptMixed]), `"rank":2`)
	pass := both(putJSON("pass", true), putJSON("reason", ""))
	lose := both(putJSON("rank", 0), putJSON("pass", false), putJSON("reason", CodeRetention))
	for _, tc := range []struct {
		name, code string
		line       int
		edit       func(map[string]any)
	}{
		{"version", CodeEvidence, keptMixed, putJSON("version", 2)},
		{"release", CodeEvidence, 0, putJSON("release", "20990111")},
		{"case", CodeEvidence, 0, putJSON("case_id", "free")},
		{"target", CodeEvidence, keptMixed, putJSON("target", "fw:fw-a:1#A")},
		{"mode", CodeEvidence, 0, putJSON("mode", "closed")},
		{"unknown caller", CodeEvidence, lostMixed, putJSON("caller", "fw-d")},
		{"free rank of a full row", CodeEvidence, keptFull, putJSON("free_rank", 1)},
		{"free rank of a mixed row", CodeEvidence, keptMixed, putJSON("free_rank", 1)},
		{"free rank removed to pass", CodeEvidence, lostMixed, both(putJSON("free_rank", 0), pass)},
		{"free error", CodeEvidence, keptMixed, putJSON("free_error", true)},
		{"free error removed", CodeEvidence, 0, putJSON("free_error", false)},
		{"free error marked passed", CodeEvidence, 1, pass},
		{"free error of a full row marked passed", CodeEvidence, 0, pass},
		{"free error removed to pass", CodeEvidence, 1, both(putJSON("free_error", false), pass)},
		{"full rank", CodeEvidence, keptFull, putJSON("rank", 1)},
		{"full loss", CodeEvidence, keptFull, lose},
		{"full error", CodeEvidence, keptFull, both(lose, putJSON("error", true))},
		{"mixed loss marked passed", CodeEvidence, lostMixed, pass},
		{"mixed error marked passed", CodeEvidence, failedMixed, pass},
		{"mixed error marked as a loss", "", failedMixed, putJSON("error", false)},
		{"mixed rank", "", keptMixed, putJSON("rank", 8)},
		{"mixed loss", "", keptMixed, lose},
		{"passed row marked failed", CodeEvidence, keptMixed, both(putJSON("pass", false), putJSON("reason", CodeRetention))},
		{"reason without failure", CodeEvidence, keptMixed, putJSON("reason", CodeRetention)},
		{"failure without reason", CodeEvidence, lostMixed, putJSON("reason", "")},
		{"other reason", CodeEvidence, lostMixed, putJSON("reason", CodeFilter)},
		{"ranked error", CodeEvidence, failedMixed, putJSON("rank", 2)},
		{"mixed rank too high", CodeEvidence, keptMixed, putJSON("rank", 9)},
		{"negative mixed rank", CodeEvidence, keptMixed, putJSON("rank", -1)},
		{"unknown field", CodeInputChanged, 0, putJSON("extra", 1)},
		{"missing field", CodeInputChanged, 0, dropJSON("rank")},
		{"null field", CodeInputChanged, 0, putJSON("reason", nil)},
		{"wrong type", CodeInputChanged, 0, putJSON("rank", "1")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			edited := slices.Clone(lines)
			edited[tc.line] = append(editJSON(t, bytes.TrimSuffix(lines[tc.line], []byte("\n")), tc.edit), '\n')
			rows, err := DecodeRetention(bytes.NewReader(bytes.Join(edited, nil)), want)
			require.Equal(t, tc.code, Code(err))
			require.Equal(t, tc.code == "", len(rows) == 16)
			require.Equal(t, tc.code != "", rows == nil)
		})
	}
}

func TestDecodeRetention_RequiresTheExactGrid(t *testing.T) {
	lines, want := retentionLines(t)
	for _, tc := range []struct {
		name, code string
		lines      [][]byte
	}{
		{"empty", CodeEvidence, nil},
		{"missing first", CodeEvidence, lines[1:]},
		{"missing last", CodeEvidence, lines[:15]},
		{"missing between", CodeEvidence, slices.Concat(lines[:5], lines[6:])},
		{"duplicate", CodeEvidence, slices.Concat(lines[:5], lines[4:])},
		{"duplicate last", CodeEvidence, append(slices.Clone(lines), lines[15])},
		{"unordered", CodeEvidence, slices.Concat([][]byte{lines[1], lines[0]}, lines[2:])},
		{"unterminated", CodeInputChanged, append(slices.Clone(lines[:15]), bytes.TrimSuffix(lines[15], []byte("\n")))},
		{"blank line", CodeInputChanged, append(slices.Clone(lines), []byte("\n"))},
		{"spaced line", CodeInputChanged, append([][]byte{append([]byte(" "), lines[0]...)}, lines[1:]...)},
		{"oversized line", CodeInputChanged, append([][]byte{append(bytes.TrimSuffix(lines[0], []byte("\n")), strings.Repeat(" ", 64<<10)+"\n"...)}, lines[1:]...)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := DecodeRetention(bytes.NewReader(bytes.Join(tc.lines, nil)), want)
			require.Equal(t, tc.code, Code(err))
			require.Nil(t, rows)
			require.Equal(t, tc.name == "oversized line", errors.Is(err, errTooLarge))
		})
	}
}

func TestDecodeRetention_RefusesUnboundInputs(t *testing.T) {
	lines, want := retentionLines(t)
	raw := bytes.Join(lines, nil)
	for _, tc := range append(retentionInputEdits(),
		retentionInputEdit{"changed free outcome", CodeEvidence, func(in *RetentionInput) { in.score("free-b", "public", "open", build.CaseOutcome{Rank: 1}) }},
		retentionInputEdit{"changed full outcome", CodeEvidence, func(in *RetentionInput) { in.score("free-b", "licensed", "open", build.CaseOutcome{Rank: 1}) }},
		retentionInputEdit{"other target", CodeEvidence, func(in *RetentionInput) { in.Cases[0].Target, in.Scored[0].Target = "fw:fw-a:1#C", "fw:fw-a:1#C" }},
	) {
		t.Run(tc.name, func(t *testing.T) {
			_, inputs := retentionLines(t)
			tc.edit(&inputs[1])
			rows, err := DecodeRetention(bytes.NewReader(raw), inputs)
			require.Equal(t, tc.code, Code(err))
			require.Nil(t, rows)
		})
	}
	for name, inputs := range map[string][]RetentionInput{"no release": nil, "repeated release": {want[0], want[1], want[1]}} {
		t.Run(name, func(t *testing.T) {
			rows, err := DecodeRetention(bytes.NewReader(raw), inputs)
			require.Equal(t, CodeBinding, Code(err))
			require.Nil(t, rows)
		})
	}
	rows, err := DecodeRetention(bytes.NewReader(raw), want[:1])
	require.Equal(t, CodeEvidence, Code(err))
	require.Nil(t, rows)
}
