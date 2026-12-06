package detector

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

type Severity string

const (
	Blocking Severity = "blocking"
	Review   Severity = "review"
	Info     Severity = "info"
)

const (
	SubjectStageItem       = "stage_item"
	DiscriminatorGapDetail = "gap_detail"
	CompletenessStageItem  = "stage_item_completed"
)

var ErrUnregisteredGap = errors.New("gap kind is not registered")

type Detector struct {
	ID            string   `json:"id"`
	Version       int      `json:"version"`
	Semantics     int      `json:"semantics"`
	Subject       string   `json:"subject"`
	Inputs        []string `json:"inputs"`
	Severity      Severity `json:"severity"`
	Fingerprint   []string `json:"fingerprint"`
	Discriminator string   `json:"discriminator"`
	Completeness  string   `json:"completeness"`
}

var registry = newRegistry()

func newRegistry() []Detector {
	kinds := gapKinds()
	slices.Sort(kinds)
	detectors := make([]Detector, 0, len(kinds))
	for _, kind := range kinds {
		severity := Review
		if kind == "appendix_registration_stale" {
			severity = Blocking
		}
		detectors = append(detectors, Detector{
			ID: kind, Version: 1, Semantics: 1, Subject: SubjectStageItem,
			Inputs: []string{"stage_item_outcome"}, Severity: severity,
			Fingerprint:   []string{"stage", "item_key", "kind", "detail"},
			Discriminator: DiscriminatorGapDetail, Completeness: CompletenessStageItem,
		})
	}
	detectors = append(detectors, crossSignal()...)
	slices.SortFunc(detectors, compareByID)
	return detectors
}

func compareByID(a, b Detector) int { return strings.Compare(a.ID, b.ID) }

func compareToID(d Detector, id string) int { return strings.Compare(d.ID, id) }

func (d Detector) clone() Detector {
	d.Inputs = slices.Clone(d.Inputs)
	d.Fingerprint = slices.Clone(d.Fingerprint)
	return d
}

func All() []Detector {
	out := make([]Detector, len(registry))
	for i, d := range registry {
		out[i] = d.clone()
	}
	return out
}

func Lookup(id string) (Detector, bool) {
	i, ok := slices.BinarySearchFunc(registry, id, compareToID)
	if !ok {
		return Detector{}, false
	}
	return registry[i].clone(), true
}

func ValidateKind(kind string) error {
	if i, ok := slices.BinarySearchFunc(registry, kind, compareToID); ok && registry[i].Subject == SubjectStageItem {
		return nil
	}
	return fmt.Errorf("%w: kind %q", ErrUnregisteredGap, kind)
}

func Acceptable(kind string) (bool, error) {
	d, ok := Lookup(kind)
	if !ok || d.Subject != SubjectStageItem {
		return false, fmt.Errorf("%w: kind %q", ErrUnregisteredGap, kind)
	}
	return d.Severity != Blocking, nil
}

func canonical(detectors []Detector) []byte {
	sorted := make([]Detector, len(detectors))
	for i, d := range detectors {
		d = d.clone()
		sorted[i] = d
	}
	slices.SortFunc(sorted, compareByID)
	data, err := json.Marshal(struct {
		Detectors []Detector `json:"detectors"`
	}{sorted})
	if err != nil {
		panic(fmt.Sprintf("marshal detector registry: %v", err))
	}
	return data
}

func hashOf(detectors []Detector) string {
	sum := sha256.Sum256(canonical(detectors))
	return hex.EncodeToString(sum[:])
}

func Canonical() []byte { return canonical(registry) }

func Hash() string { return hashOf(registry) }

func LegacyHash() string { return "53c5f4b2ba02ce3ffa7c98ec15b4efa4ba9878047f8af85d9ed41bdfdd639534" }
