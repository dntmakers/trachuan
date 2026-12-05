package classify

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
)

type trialCountPending struct {
	done chan struct{}
	n    int64
	err  error
}

func (t *openAITrial) count(ctx context.Context, body, payload []byte) (n int64, resultErr error) {
	key := openAICountKey(body)
	t.countMu.Lock()
	if pending := t.countPending[key]; pending != nil {
		t.countMu.Unlock()
		select {
		case <-pending.done:
			return pending.n, pending.err
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
	if cached := t.counts[key]; cached > 0 {
		t.countMu.Unlock()
		return cached, nil
	}
	if t.countPending == nil {
		t.countPending = make(map[string]*trialCountPending)
	}
	pending := &trialCountPending{done: make(chan struct{})}
	t.countPending[key] = pending
	t.countMu.Unlock()
	defer func() {
		t.countMu.Lock()
		pending.n, pending.err = n, resultErr
		close(pending.done)
		delete(t.countPending, key)
		t.countMu.Unlock()
	}()
	if t.state.Phase != trialPreparing {
		return 0, fmt.Errorf("reserved trial is missing a cached OpenAI count")
	}
	id, err := newID()
	if err != nil {
		return 0, err
	}
	dispatch := openAICountDispatch{ID: id, Key: key, Project: t.state.Project, Fingerprint: t.state.Fingerprint, Model: t.state.Model, Version: t.state.PriceVersion}
	if err = t.writeJSON("count-"+id+".dispatch.json", dispatch); err != nil {
		return 0, err
	}
	call, cancel := context.WithTimeout(ctx, time.Minute)
	response, callErr := t.client.Count(call, payload)
	cancel()
	result := openAICountResult{ID: id, Key: key, Unknown: true}
	if callErr == nil && response.Status == 200 {
		fields, decodeErr := batchapi.DecodeEvidenceObject(response.Body, "object", "input_tokens", "error")
		var object string
		count, ok := batchapi.TokenInteger(fields["input_tokens"], 1)
		if decodeErr == nil && ok && json.Unmarshal(fields["object"], &object) == nil && object == "response.input_tokens" && (len(fields["error"]) == 0 || string(fields["error"]) == "null") {
			result.InputTokens, result.Unknown = count, false
		}
	}
	if err = t.writeJSON("count-"+id+".result.json", result); err != nil {
		return 0, err
	}
	if result.Unknown {
		return 0, fmt.Errorf("OpenAI trial count unavailable")
	}
	t.countMu.Lock()
	defer t.countMu.Unlock()
	t.counts[key] = result.InputTokens
	if err = t.writeJSON("counts.json", t.counts); err != nil {
		return 0, err
	}
	return result.InputTokens, nil
}

func (t *openAITrial) loadCounts() error {
	t.counts = map[string]int64{}
	if _, err := readTrialJSON(t.path("counts.json"), &t.counts); err != nil {
		return err
	}
	entries, err := os.ReadDir(t.o.Out)
	if err != nil {
		return fmt.Errorf("read trial count journal: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	known, err := readTrialCountJournal(t.state, names, func(name string, dst any) (bool, error) {
		return readTrialJSON(t.path(name), dst)
	})
	if err != nil {
		return err
	}
	for key, n := range t.counts {
		if n < 1 || known[key] != n {
			return fmt.Errorf("invalid trial count cache")
		}
	}
	if len(known) != len(t.counts) {
		t.counts = known
		return t.writeJSON("counts.json", known)
	}
	return nil
}

func readTrialCountJournal(state openAITrialState, names []string, read func(string, any) (bool, error)) (map[string]int64, error) {
	known := map[string]int64{}
	for _, name := range names {
		base, dispatch := strings.CutSuffix(name, ".dispatch.json")
		id, count := strings.CutPrefix(base, "count-")
		if !dispatch || !count {
			continue
		}
		var d openAICountDispatch
		found, err := read(name, &d)
		if err != nil || !found || !openAIDispatchValid(d) || d.ID != id || d.Model != state.Model || d.Version != state.PriceVersion || d.Project != state.Project || d.Fingerprint != state.Fingerprint {
			return nil, fmt.Errorf("invalid OpenAI trial count dispatch")
		}
		var result openAICountResult
		found, err = read(base+".result.json", &result)
		if err != nil {
			return nil, err
		}
		if !found {
			continue
		}
		if result.ID != id || result.Key != d.Key || result.InputTokens < 0 || result.Unknown != (result.InputTokens == 0) {
			return nil, fmt.Errorf("invalid OpenAI trial count result")
		}
		if result.Unknown {
			continue
		}
		if prior := known[d.Key]; prior != 0 && prior != result.InputTokens {
			return nil, fmt.Errorf("conflicting OpenAI trial counts")
		}
		known[d.Key] = result.InputTokens
	}
	return known, nil
}
