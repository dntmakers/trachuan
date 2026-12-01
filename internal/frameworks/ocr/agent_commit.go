package ocr

import (
	"bytes"
	"errors"
	"path/filepath"
)

type agentCommit struct {
	operation    string
	run          string
	key          string
	evidence     map[string][]byte
	bundle       map[string][]byte
	record       ledgerRecord
	dependencies func() error
	review       *boundCheck
}

func (s *ledgerSequence) commitAgentRun(c agentCommit, state *verifiedAgentState) error {
	if state == nil {
		return errors.New("missing agent import state")
	}
	err := s.publishAgentResult(c.operation, c.run, c.key, c.evidence, c.bundle, c.record, c.dependencies)
	var uncertain *ledgerAppendUncertainError
	if errors.As(err, &uncertain) {
		state.committed = true
		return err
	}
	if err != nil {
		return err
	}
	state.committed = true
	manifest := c.bundle["manifest.json"]
	l := s.ledger
	record, err := completedAgentRun(l, c.run)
	if err != nil {
		return err
	}
	if record == nil || *record != l.records[len(l.records)-1] || record.Kind != c.record.Kind {
		return errors.New("missing committed agent record")
	}
	if _, key, _ := agentCompletionOperation(*record); key != c.key {
		return errors.New("committed agent key changed")
	}
	if err = s.verifyCommittedAgent(c, *record); err != nil {
		return err
	}
	return publishAgentOutcome(l, state, c.key, manifest, c.review)
}

func publishAgentOutcome(l *ledger, state *verifiedAgentState, key string, manifest []byte, review *boundCheck) error {
	if review != nil {
		if review.result == nil {
			return errors.New("missing agent check result")
		}
		if err := publishReviewQueue(l, review); err != nil {
			return err
		}
	}
	state.manifest = bytes.Clone(manifest)
	if !state.identityVerified {
		return nil
	}
	h := state.handoff
	digest := hashLine(manifest)
	h.OutputKey, h.OutputManifestSHA256, h.FailedBatches = &key, &digest, []int{}
	if review != nil {
		verdict, findings, dropped := review.result.Verdict, len(review.result.Findings), review.result.DroppedEqual
		h.Verdict, h.FindingCount, h.DroppedEqual = &verdict, &findings, &dropped
	}
	state.handoff = h
	return writeAgentHandoff(l, state)
}

func (s *ledgerSequence) verifyCommittedAgent(c agentCommit, record ledgerRecord) error {
	results, kind, err := agentResultKinds(c.operation)
	if err != nil {
		return err
	}
	path, err := agentBundlePath(s.ledger, record)
	if err != nil {
		return err
	}
	if filepath.Base(path) != c.run {
		return errors.New("committed agent bundle path changed")
	}
	evidence, err := inspectPublishedAgent(s, filepath.Join(s.ledger.work, "ocr", results), c.run, stageShapeFor(results), c.evidence)
	if err != nil {
		return err
	}
	defer func() { _ = evidence.parent.Close() }()
	bundle, err := inspectPublishedAgent(s, filepath.Dir(path), c.run, stageShapeFor(kind), c.bundle)
	if err != nil {
		return err
	}
	defer func() { _ = bundle.parent.Close() }()
	return errors.Join(evidence.verify(), bundle.verify())
}
