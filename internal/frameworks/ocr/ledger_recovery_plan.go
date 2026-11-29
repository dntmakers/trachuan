package ocr

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

type recoveryPlan struct {
	attempts                                        map[string]ledgerAttempt
	files                                           map[string]bool
	results                                         []ledgerRecord
	unsent                                          []ledgerRecord
	uncertain                                       []ledgerRecord
	managedTemps, callTemps, pageTemps, reviewTemps []string
	calls, pages, review                            *os.File
}

func (p *recoveryPlan) close() {
	if p.calls != nil {
		_ = p.calls.Close()
	}
	if p.pages != nil {
		_ = p.pages.Close()
	}
	if p.review != nil {
		_ = p.review.Close()
	}
}

func recoveryDirectory(path string) (*os.File, []string, error) {
	if err := checkOCRDirectory(path); err != nil {
		return nil, nil, err
	}
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	} else if err != nil {
		return nil, nil, err
	}
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return nil, nil, err
	}
	names, err := dir.Readdirnames(-1)
	if err != nil || len(names) > 100_000 {
		_ = dir.Close()
		return nil, nil, errors.New("invalid OCR evidence directory")
	}
	var temps []string
	for _, name := range names {
		if isTemporaryName(name) {
			temps = append(temps, name)
		}
	}
	return dir, temps, nil
}

func isTemporaryName(name string) bool {
	const prefix = ".ocr-state-"
	return len(name) == len(prefix)+32 && name[:len(prefix)] == prefix && validHex(name[len(prefix):], 32)
}

func (l *ledger) classifyRecovery(now time.Time, recoverUnsent bool) (*recoveryPlan, error) {
	if err := inspectOCRRoot(l.work); err != nil {
		return nil, err
	}
	if err := inspectManagedEntries(l.lock); err != nil {
		return nil, err
	}
	attempts, files, err := l.classifyAttempts()
	if err != nil {
		return nil, err
	}
	plan := &recoveryPlan{attempts: attempts, files: files}
	fail := func(err error) (*recoveryPlan, error) { plan.close(); return nil, err }
	fd, err := unix.Openat(int(l.lock.dir.Fd()), ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fail(err)
	}
	managed := os.NewFile(uintptr(fd), "OCR managed directory")
	names, err := managed.Readdirnames(-1)
	_ = managed.Close()
	if err != nil || len(names) > 1000 {
		return fail(errors.New("invalid managed OCR state"))
	}
	for _, name := range names {
		if isTemporaryName(name) {
			plan.managedTemps = append(plan.managedTemps, name)
		}
	}
	plan.calls, plan.callTemps, err = recoveryDirectory(filepath.Join(l.work, "ocr", "calls"))
	if err != nil {
		return fail(err)
	}
	plan.pages, plan.pageTemps, err = recoveryDirectory(filepath.Join(l.work, "ocr", "pages"))
	if err != nil {
		return fail(err)
	}
	plan.review, plan.reviewTemps, err = recoveryDirectory(filepath.Join(l.work, "ocr", "review"))
	if err != nil {
		return fail(err)
	}
	done := map[string]bool{}
	for _, record := range l.records {
		if record.Kind != "vision" && record.Kind != "claude" && record.Kind != "openai" {
			continue
		}
		attempt := attempts[record.ID]
		if attempt.state != stateInFlight && attempt.state != stateUncertain {
			continue
		}
		if attempt.superseded {
			continue
		}
		switch record.Kind {
		case "vision":
			if attempt.pageEvidence == "" {
				continue
			}
			if _, err := os.Lstat(filepath.Join(l.work, "ocr", "pages", attempt.pageEvidence+".json")); errors.Is(err, os.ErrNotExist) {
				continue
			} else if err != nil {
				return fail(err)
			}
			if _, err := readPage(l.work, attempt.pageEvidence, record); err != nil {
				return fail(err)
			}
			plan.results = append(plan.results, ledgerRecord{Kind: "page", ID: record.ID, At: now.UTC().Format(time.RFC3339Nano), Reading: attempt.pageEvidence})
			done[record.ID] = true
		case "openai":
			if attempt.evidence == "" {
				continue
			}
			if _, err := os.Lstat(filepath.Join(l.work, "ocr", "calls", record.ID+".json")); errors.Is(err, os.ErrNotExist) {
				continue
			} else if err != nil {
				return fail(err)
			}
			evidence, digest, err := readOpenAIEvidence(l.work, record)
			if err != nil || digest != attempt.evidence {
				return fail(errors.New("invalid checker evidence"))
			}
			outcome := ledgerRecord{Kind: "unpriced", ID: record.ID, At: now.UTC().Format(time.RFC3339Nano), Evidence: digest}
			if evidence.Usage != nil {
				usage := *evidence.Usage
				usage.Final = true
				cost, ok := openAIPrice(usage)
				if !ok {
					return fail(errors.New("invalid OpenAI usage"))
				}
				usage.Final = false
				outcome.Kind, outcome.Cost, outcome.Usage, outcome.Failure = "complete", cost, &usage, evidence.Failure
			}
			plan.results = append(plan.results, outcome)
			done[record.ID] = true
		case "claude":
			if attempt.evidence == "" {
				continue
			}
			if _, err := os.Lstat(filepath.Join(l.work, "ocr", "calls", record.ID+".json")); errors.Is(err, os.ErrNotExist) {
				continue
			} else if err != nil {
				return fail(err)
			}
			evidence, digest, err := readCheckEvidence(l.work, record)
			if err != nil || digest != attempt.evidence {
				return fail(errors.New("invalid checker evidence"))
			}
			cost, priceErr := checkerCost(evidence.Usage.Input, evidence.Usage.Output)
			outcome := ledgerRecord{Kind: "complete", ID: record.ID, At: now.UTC().Format(time.RFC3339Nano), Cost: cost, Input: evidence.Usage.Input, Output: evidence.Usage.Output, Evidence: digest, Failure: evidence.Failure}
			if priceErr != nil || evidence.Usage.CacheRead != 0 || evidence.Usage.CacheCreation != 0 {
				outcome = ledgerRecord{Kind: "unpriced", ID: record.ID, At: now.UTC().Format(time.RFC3339Nano), Evidence: digest}
			}
			plan.results = append(plan.results, outcome)
			done[record.ID] = true
		}
	}
	if recoverUnsent {
		approved, closed := map[string]bool{}, map[string]bool{}
		for _, record := range l.records {
			switch record.Kind {
			case "body_approved":
				approved[record.Parent] = true
			case "not_sent":
				closed[record.Parent] = true
			}
		}
		for _, record := range l.records {
			if record.Kind != "send" || record.Operation == "oauth" || bodylessPreflight(record) || approved[record.ID] || closed[record.ID] {
				continue
			}
			if record.Parent != "" {
				attempt, ok := attempts[record.Parent]
				if !ok || done[record.Parent] || attempt.state == stateDamaged || attempt.superseded || (attempt.state != stateInFlight && attempt.state != stateUncertain) || attempt.evidence != "" || attempt.pageEvidence != "" {
					continue
				}
				if files[record.Parent] {
					continue
				}
				done[record.Parent] = true
			}
			plan.unsent = append(plan.unsent, ledgerRecord{Kind: "not_sent", ID: record.Parent, Parent: record.ID, At: now.UTC().Format(time.RFC3339Nano)})
		}
	}
	for _, record := range l.records {
		if record.Kind != "vision" && record.Kind != "claude" && record.Kind != "openai" {
			continue
		}
		attempt := attempts[record.ID]
		if attempt.state != stateInFlight || attempt.superseded || done[record.ID] || attempt.evidence != "" || attempt.pageEvidence != "" {
			continue
		}
		started, err := utcTime(record.At)
		if err != nil {
			return fail(err)
		}
		if !now.UTC().Before(started.Add(10 * time.Minute)) {
			plan.uncertain = append(plan.uncertain, ledgerRecord{Kind: "uncertain", ID: record.ID, At: now.UTC().Format(time.RFC3339Nano)})
		}
	}
	if err := l.validateRecoveryPlan(plan); err != nil {
		return fail(err)
	}
	return plan, nil
}
