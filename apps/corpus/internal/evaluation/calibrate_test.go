package evaluation

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/retrieval"
)

func TestCalibrationThreshold_SeparatesAndBreaksTies(t *testing.T) {
	tests := []struct {
		name   string
		scores []calibrationScore
		want   float64
	}{
		{"separate", []calibrationScore{{value: .2, negative: true}, {value: .6}, {value: .8}}, .4},
		{"inverted classes", []calibrationScore{{value: .8, negative: true}, {value: .2}}, -1},
		{"no negatives", []calibrationScore{{value: .6}}, -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _ := calibrationThreshold(tt.scores)
			if got != tt.want {
				t.Fatalf("threshold = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCalibrationThreshold_RoundedMidpointUsesUpper(t *testing.T) {
	lower := .5
	upper := math.Nextafter(lower, 1)
	got, _ := calibrationThreshold([]calibrationScore{{value: lower, negative: true}, {value: upper}})
	if got != upper {
		t.Fatalf("got %.17g, want %.17g", got, upper)
	}
}

type cohortCalibrationEngine struct {
	fakeEngine
	oldNegative, developmentNegative float64
}

func (e *cohortCalibrationEngine) Collect(_ context.Context, p retrieval.Prepared, d retrieval.Depths) (retrieval.Arms, error) {
	out := retrieval.Arms{Validation: p.Validation, Depths: d, Date: e.date}
	cosine := .9
	switch p.Request.Query {
	case "Câu hỏi không":
		cosine = e.oldNegative
	case "Phủ định phát triển":
		cosine = e.developmentNegative
	}
	hit := lossCandidate(1, "doc", "one")
	hit.Cosine = cosine
	out.Primary.Dense = []retrieval.Candidate{hit}
	out.Primary.Lexical = []retrieval.Candidate{hit}
	out.Primary.Members = []retrieval.Candidate{hit}
	return out, nil
}

func TestCalibrate_UsesOldProductAndDevelopment(t *testing.T) {
	for _, oldHigher := range []bool{false, true} {
		s := developmentSuite()
		s.Development[1].Question = "Phủ định phát triển"
		e := &cohortCalibrationEngine{oldNegative: .2, developmentNegative: .7}
		if oldHigher {
			e.oldNegative, e.developmentNegative = .7, .2
		}
		cal, err := Calibrate(context.Background(), e, s)
		if err != nil {
			t.Fatal(err)
		}
		if cal.Status != "old-product+development" || len(cal.Scores) != 4 || cal.Threshold != .8 || !cal.Success {
			t.Fatalf("calibration: %+v", cal)
		}
		if cal.PositiveAnswerRate == nil || *cal.PositiveAnswerRate != 1 || cal.NegativeAbstentionRate == nil || *cal.NegativeAbstentionRate != 1 || cal.BalancedAccuracy == nil || *cal.BalancedAccuracy != 1 {
			t.Fatalf("rates: %+v", cal)
		}
		for _, candidate := range cal.Candidates {
			if candidate.Threshold == cal.Threshold && (candidate.TP != 2 || candidate.TN != 2 || candidate.FP != 0 || candidate.FN != 0) {
				t.Fatal("selected threshold does not separate both cohorts")
			}
		}
		for _, score := range cal.Scores {
			if strings.HasPrefix(score.CaseID, "reject") {
				t.Fatal("rejection check fitted")
			}
		}
	}
	cal, err := Calibrate(context.Background(), &cohortCalibrationEngine{oldNegative: .2}, recordedSuite())
	if err != nil {
		t.Fatal(err)
	}
	if cal.Status != "provisional-old-product" || len(cal.Scores) != 2 {
		t.Fatal("empty development changed provisional calibration")
	}
}

type consistentCalibrationSuite interface {
	CalibrationStatus() string
	CalibrateConsistent(context.Context, Engine) (Calibration, error)
}

type calibrationRecipeEngine struct {
	cohortCalibrationEngine
	recipe retrieval.Recipe
}

func (e *calibrationRecipeEngine) Release() retrieval.Release {
	return retrieval.Release{RetrievalRecipe: e.recipe}
}

func TestCalibration_ConsistentDraft(t *testing.T) {
	for _, tc := range []struct {
		name   string
		suite  Suite
		status string
	}{
		{"old", recordedSuite(), "provisional-old-product"},
		{"combined", developmentSuite(), "old-product+development"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			consistent, ok := any(tc.suite).(consistentCalibrationSuite)
			if !ok {
				t.Fatal("suite does not provide consistent calibration")
			}
			if got := consistent.CalibrationStatus(); got != tc.status {
				t.Fatalf("status = %q, want %q", got, tc.status)
			}
			recipe := retrieval.Recipe2()
			recipe.Abstention.Status = tc.status
			engine := &calibrationRecipeEngine{recipe: recipe}
			engine.date = retrieval.Date{Year: 2099, Month: 1, Day: 1}
			got, err := consistent.CalibrateConsistent(context.Background(), engine)
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != tc.status || got.RecipeHash != recipe.Hash() {
				t.Fatalf("calibration status or draft hash mismatch: %+v", got)
			}
			engine.recipe.Abstention.Status = "provisional-old-product"
			legacy, err := Calibrate(context.Background(), engine, tc.suite)
			if err != nil {
				t.Fatal(err)
			}
			if legacy.Status != tc.status || legacy.RecipeHash != engine.recipe.Hash() {
				t.Fatal("legacy calibration no longer preserves historical policy")
			}
			if got.Threshold != legacy.Threshold || !reflect.DeepEqual(got.Scores, legacy.Scores) || !reflect.DeepEqual(got.Candidates, legacy.Candidates) {
				t.Fatal("label changed calibration scores or threshold")
			}
			for _, status := range []string{"unknown", "", map[bool]string{true: "provisional-old-product", false: "old-product+development"}[tc.status == "old-product+development"]} {
				engine.recipe.Abstention.Status = status
				if _, err = consistent.CalibrateConsistent(context.Background(), engine); err == nil {
					t.Fatalf("accepted draft status %q", status)
				}
			}
		})
	}
}

type calibrationArtifactValidator interface {
	ValidateCalibration(Calibration, []byte, retrieval.Recipe, retrieval.Recipe) error
}

func TestCalibration_ValidateArtifact(t *testing.T) {
	suite := developmentSuite()
	validator, ok := any(suite).(calibrationArtifactValidator)
	if !ok {
		t.Fatal("suite does not provide artifact validation")
	}
	draft := retrieval.Recipe2()
	draft.Abstention.Status = "old-product+development"
	result := Calibration{Status: draft.Abstention.Status, Threshold: .5, RecipeHash: draft.Hash(), EvaluationDate: retrieval.Date{Year: 2099, Month: 1, Day: 1}}
	artifact, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	final := draft
	final.Abstention.Threshold = &result.Threshold
	final.Abstention.CalibrationSHA256 = fmt.Sprintf("%x", sha256.Sum256(artifact))
	if err = validator.ValidateCalibration(result, artifact, draft, final); err != nil {
		t.Fatal(err)
	}
	inexact := []byte(strings.Replace(string(artifact), `"threshold":0.5`, `"threshold":0.50000000000000001`, 1))
	if string(inexact) == string(artifact) {
		t.Fatal("missing calibration threshold")
	}
	inexactFinal := final
	inexactFinal.Abstention.CalibrationSHA256 = fmt.Sprintf("%x", sha256.Sum256(inexact))
	if err = validator.ValidateCalibration(result, inexact, draft, inexactFinal); err == nil {
		t.Error("accepted inexact calibration threshold")
	}
	aliased := []byte(strings.Replace(string(artifact), `"threshold":0.5`, `"Threshold":0.50000000000000001,"threshold":0.5`, 1))
	if string(aliased) == string(artifact) {
		t.Fatal("missing calibration threshold")
	}
	aliasedFinal := final
	aliasedFinal.Abstention.CalibrationSHA256 = fmt.Sprintf("%x", sha256.Sum256(aliased))
	if err = validator.ValidateCalibration(result, aliased, draft, aliasedFinal); err == nil {
		t.Error("accepted case-aliased threshold")
	}
	wrongCase := []byte(strings.Replace(string(artifact), `"status":`, `"Status":`, 1))
	if string(wrongCase) == string(artifact) {
		t.Fatal("missing calibration status")
	}
	wrongCaseFinal := final
	wrongCaseFinal.Abstention.CalibrationSHA256 = fmt.Sprintf("%x", sha256.Sum256(wrongCase))
	if err = validator.ValidateCalibration(result, wrongCase, draft, wrongCaseFinal); err == nil {
		t.Error("accepted wrong-case calibration status")
	}
	for _, tc := range []struct {
		name   string
		mutate func(*Calibration, *[]byte, *retrieval.Recipe, *retrieval.Recipe)
	}{
		{"invalid draft hash", func(r *Calibration, _ *[]byte, d, f *retrieval.Recipe) {
			r.RecipeHash = ""
			d.RRF.DenseWeight = math.NaN()
			f.RRF.DenseWeight = math.NaN()
		}},
		{"result policy hash", func(r *Calibration, _ *[]byte, _, _ *retrieval.Recipe) { r.RecipeHash = "bad" }},
		{"result status", func(r *Calibration, _ *[]byte, _, _ *retrieval.Recipe) { r.Status = "unknown" }},
		{"final status", func(_ *Calibration, _ *[]byte, _, f *retrieval.Recipe) {
			f.Abstention.Status = "provisional-old-product"
		}},
		{"draft status", func(_ *Calibration, _ *[]byte, d, _ *retrieval.Recipe) {
			d.Abstention.Status = "provisional-old-product"
		}},
		{"final threshold", func(_ *Calibration, _ *[]byte, _, f *retrieval.Recipe) { v := .6; f.Abstention.Threshold = &v }},
		{"missing threshold", func(_ *Calibration, _ *[]byte, _, f *retrieval.Recipe) { f.Abstention.Threshold = nil }},
		{"artifact hash", func(_ *Calibration, _ *[]byte, _, f *retrieval.Recipe) { f.Abstention.CalibrationSHA256 = "bad" }},
		{"artifact bytes", func(_ *Calibration, a *[]byte, _, _ *retrieval.Recipe) { *a = []byte(`{}`) }},
		{"final policy", func(_ *Calibration, _ *[]byte, _, f *retrieval.Recipe) { f.DenseDepth++ }},
		{"draft policy", func(_ *Calibration, _ *[]byte, d, _ *retrieval.Recipe) { d.DenseDepth++ }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, a, d, f := result, artifact, draft, final
			tc.mutate(&r, &a, &d, &f)
			if tc.name == "result policy hash" || tc.name == "result status" || tc.name == "invalid draft hash" {
				var marshalErr error
				a, marshalErr = json.Marshal(r)
				if marshalErr != nil {
					t.Fatal(marshalErr)
				}
				f.Abstention.CalibrationSHA256 = fmt.Sprintf("%x", sha256.Sum256(a))
			}
			validationErr := validator.ValidateCalibration(r, a, d, f)
			if validationErr == nil {
				t.Fatal("accepted inconsistent calibration")
			}
		})
	}
}

func TestCalibration_LabelOnlyPreservesRankingAndCitations(t *testing.T) {
	first := lossCandidate(1, "doc", "a")
	second := lossCandidate(2, "doc", "b")
	first.Cosine, second.Cosine = .9, .9
	arms := retrieval.Arms{Depths: retrieval.Depths{Dense: 50, Lexical: 50}}
	arms.Validation.Accepted = true
	arms.Primary.Dense = []retrieval.Candidate{first, second}
	arms.Primary.Lexical = []retrieval.Candidate{second, first}
	arms.Primary.Members = []retrieval.Candidate{first, second}
	old := retrieval.Recipe2()
	threshold := .5
	old.Abstention.Threshold = &threshold
	updated := old
	updated.Abstention.Status = "old-product+development"
	oldRank, err := retrieval.Rank(arms, old, 8, "hybrid")
	if err != nil {
		t.Fatal(err)
	}
	newRank, err := retrieval.Rank(arms, updated, 8, "hybrid")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(oldRank, newRank) || len(oldRank.Groups) != 2 {
		t.Fatal("label changed ranking")
	}
	oldResponse, err := retrieval.Shape(arms, old, 8, "hybrid")
	if err != nil {
		t.Fatal(err)
	}
	newResponse, err := retrieval.Shape(arms, updated, 8, "hybrid")
	if err != nil {
		t.Fatal(err)
	}
	anchor := "a"
	entry := MapEntry{State: "resolved", Alternatives: []Alternative{{Country: "vn", DocumentKey: "doc", Anchor: &anchor, Kind: "provision"}}}
	if !reflect.DeepEqual(oldResponse.Hits, newResponse.Hits) || MatchProduct(entry, oldResponse.Hits) == 0 || MatchProduct(entry, oldResponse.Hits) != MatchProduct(entry, newResponse.Hits) {
		t.Fatal("label changed matched citations")
	}
}

func TestCalibrate_BalancedAccuracyOptimum(t *testing.T) {
	data, err := os.ReadFile("testdata/calibration-scores.json")
	if err != nil {
		t.Fatal(err)
	}
	var observations []CalibrationObservation
	if err := json.Unmarshal(data, &observations); err != nil {
		t.Fatal(err)
	}
	var scores []calibrationScore
	for _, o := range observations {
		s := calibrationScore{negative: o.Negative, empty: o.Cosine == nil}
		if o.Cosine != nil {
			s.value = *o.Cosine
		}
		scores = append(scores, s)
	}
	for _, tc := range []struct {
		name           string
		input          []calibrationScore
		threshold      float64
		tn, fp, tp, fn int
	}{{"real", scores, .5297041131124263, 111, 23, 18, 2}} {
		t.Run(tc.name, func(t *testing.T) {
			got, candidates := calibrationThreshold(tc.input)
			if got != tc.threshold {
				t.Fatalf("threshold = %.17g, want %.17g", got, tc.threshold)
			}
			for _, c := range candidates {
				if c.Threshold == got {
					if c.TN != tc.tn || c.FP != tc.fp || c.TP != tc.tp || c.FN != tc.fn {
						t.Fatalf("counts = %+v", c)
					}
					return
				}
			}
			t.Fatal("missing candidate")
		})
	}
}
func TestCalibrate_TiesChooseLowest(t *testing.T) {
	got, _ := calibrationThreshold([]calibrationScore{{value: .2}, {value: .8, negative: true}})
	if got != -1 {
		t.Fatalf("threshold = %v, want -1", got)
	}
}
func TestCalibrate_FixedAbstentionsExcluded(t *testing.T) {
	got, candidates := calibrationThreshold([]calibrationScore{{value: .2, negative: true}, {value: .8}, {empty: true}, {empty: true, negative: true}})
	if got != .5 {
		t.Fatalf("threshold = %v, want .5", got)
	}
	for _, c := range candidates {
		if c.Threshold == got && (c.TP != 2 || c.FP != 1 || c.TN != 1 || c.FN != 0) {
			t.Fatalf("counts = %+v", c)
		}
	}
}
