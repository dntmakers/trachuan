package releaseverify

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestPolicy_ByteAndDepthBounds(t *testing.T) {
	original, readErr := os.ReadFile("../../deploy/host/deploy-policy.json")
	if readErr != nil {
		t.Fatal(readErr)
	}
	cases := [][]byte{
		[]byte(strings.Replace(string(original), `"issuer": "`, "\"issuer\": \"\xff", 1)),
		append([]byte(strings.Repeat(" ", 1024*1024)), original...),
		[]byte(strings.Repeat("[", 902) + "0" + strings.Repeat("]", 902)),
	}
	for _, data := range cases {
		if _, err := parsePolicy(data); err == nil {
			t.Fatal("accepted invalid policy bytes")
		}
	}
}

func TestPolicy_SharedParity(t *testing.T) {
	original, readErr := os.ReadFile("../../deploy/host/deploy-policy.json")
	if readErr != nil {
		t.Fatal(readErr)
	}
	if _, err := parsePolicy(original); err != nil {
		t.Fatal(err)
	}
	raw, readErr := os.ReadFile("../../deploy/testdata/policies/invalid.json")
	if readErr != nil {
		t.Fatal(readErr)
	}
	var cases []struct {
		Name    string   `json:"name"`
		Old     string   `json:"old"`
		New     string   `json:"new"`
		Field   string   `json:"field"`
		Value   any      `json:"value"`
		Missing bool     `json:"missing"`
		Pattern *string  `json:"pattern"`
		Path    []string `json:"path"`
		Accept  bool     `json:"accept"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			var data []byte
			if tc.Old != "" {
				if !strings.Contains(string(original), tc.Old) {
					t.Fatal("fixture target missing")
				}
				data = []byte(strings.Replace(string(original), tc.Old, tc.New, 1))
			} else {
				var value map[string]any
				if err := json.Unmarshal(original, &value); err != nil {
					t.Fatal(err)
				}
				if tc.Pattern != nil {
					repo := value["repositories"].([]any)[0].(string)
					value["release_identity"].(map[string]any)[repo] = *tc.Pattern
				} else if len(tc.Path) > 0 {
					target := value
					repo := value["repositories"].([]any)[0].(string)
					for _, part := range tc.Path[:len(tc.Path)-1] {
						if part == "$repo" {
							part = repo
						}
						target = target[part].(map[string]any)
					}
					last := tc.Path[len(tc.Path)-1]
					if last == "$repo" {
						last = repo
					}
					target[last] = tc.Value
				} else if tc.Missing {
					delete(value, tc.Field)
				} else {
					value[tc.Field] = tc.Value
				}
				var err error
				data, err = json.Marshal(value)
				if err != nil {
					t.Fatal(err)
				}
			}
			_, err := parsePolicy(data)
			if (err == nil) != tc.Accept {
				t.Fatalf("accept = %t, error = %v", tc.Accept, err)
			}
		})
	}
}
