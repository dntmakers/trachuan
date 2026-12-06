package releasechange

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestSchema3RejectsDuplicateKeys(t *testing.T) {
	data, err := os.ReadFile("../../../../../deploy/github/testdata/gap-policy/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Findings json.RawMessage `json:"findings"`
		} `json:"cases"`
	}
	if err = json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(string(fixture.Cases[0].Findings), `"schema": 3`, `"schema": 3, "schema": 3`, 1)
	if _, err = DecodeFindings([]byte(body)); err == nil {
		t.Fatal("duplicate schema key accepted")
	}
}

func TestDecodeFindingsSharedGapPolicyCases(t *testing.T) {
	data, err := os.ReadFile("../../../../../deploy/github/testdata/gap-policy/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string          `json:"name"`
			Accept   bool            `json:"accept"`
			Findings json.RawMessage `json:"findings"`
		} `json:"cases"`
	}
	if err = json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, testCase := range fixture.Cases {
		t.Run(testCase.Name, func(t *testing.T) {
			_, err = DecodeFindings(testCase.Findings)
			if (err == nil) != testCase.Accept {
				t.Fatalf("DecodeFindings accepted=%t, want %t; err=%v", err == nil, testCase.Accept, err)
			}
		})
	}
}
