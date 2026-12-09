package releaseverify

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const enablingDescriptor = `{"version":1,"baselines":{"batch_response_v2":{"reader_floor":101,"producer_floor":101}},"enable":["batch_response_v2"]}`

func TestWorkshopContracts_DescriptorRules(t *testing.T) {
	entry := func(fields string) string {
		return `{"version":1,"baselines":{"batch_response_v2":{` + fields + `}},"enable":["batch_response_v2"]}`
	}
	with := func(old, replacement string) string { return strings.Replace(enablingDescriptor, old, replacement, 1) }
	pretty := "{\n  \"version\": 1,\n  \"baselines\": {\n    \"batch_response_v2\": { \"reader_floor\": 101, \"producer_floor\": 101 }\n  },\n  \"enable\": [\"batch_response_v2\"]\n}\n"
	padded := func(size int) string { return enablingDescriptor + strings.Repeat(" ", size-len(enablingDescriptor)) }
	for _, tc := range []struct {
		name, data string
		accept     bool
	}{
		{"enabling", enablingDescriptor, true},
		{"design layout", pretty, true},
		{"advertised only", with(`"enable":["batch_response_v2"]`, `"enable":[]`), true},
		{"empty", `{"version":1,"baselines":{},"enable":[]}`, true},
		{"at size limit", padded(16 * 1024), true},
		{"over size limit", padded(16*1024 + 1), false},
		{"no bytes", ``, false},
		{"not JSON", `nope`, false},
		{"trailing data", enablingDescriptor + `{}`, false},
		{"invalid UTF-8", with(`"version"`, "\"version\xff\""), false},
		{"byte order mark", "\ufeff" + enablingDescriptor, false},
		{"array", `[]`, false},
		{"null", `null`, false},
		{"missing version", with(`"version":1,`, ``), false},
		{"missing baselines", `{"version":1,"enable":[]}`, false},
		{"missing enable", `{"version":1,"baselines":{}}`, false},
		{"unknown field", with(`"version":1,`, `"version":1,"disable":[],`), false},
		{"case-variant field", with(`"version"`, `"Version"`), false},
		{"duplicate field", with(`"version":1,`, `"version":1,"version":1,`), false},
		{"duplicate floor", entry(`"reader_floor":101,"reader_floor":101,"producer_floor":101`), false},
		{"version 2", with(`"version":1`, `"version":2`), false},
		{"version string", with(`"version":1`, `"version":"1"`), false},
		{"version float", with(`"version":1`, `"version":1.0`), false},
		{"version boolean", with(`"version":1`, `"version":true`), false},
		{"baselines null", `{"version":1,"baselines":null,"enable":[]}`, false},
		{"baselines array", `{"version":1,"baselines":[],"enable":[]}`, false},
		{"host contract name", `{"version":1,"baselines":{"serving_state_v1":{"reader_floor":1,"producer_floor":1}},"enable":[]}`, false},
		{"case-variant name", strings.ReplaceAll(enablingDescriptor, "batch_response_v2", "Batch_response_v2"), false},
		{"baseline null", `{"version":1,"baselines":{"batch_response_v2":null},"enable":[]}`, false},
		{"missing producer floor", entry(`"reader_floor":101`), false},
		{"extra floor", entry(`"reader_floor":101,"producer_floor":101,"writer_floor":101`), false},
		{"zero floor", entry(`"reader_floor":0,"producer_floor":0`), false},
		{"negative floor", entry(`"reader_floor":-1,"producer_floor":-1`), false},
		{"boolean floor", entry(`"reader_floor":true,"producer_floor":101`), false},
		{"null floor", entry(`"reader_floor":null,"producer_floor":101`), false},
		{"string floor", entry(`"reader_floor":"101","producer_floor":101`), false},
		{"float floor", entry(`"reader_floor":101.0,"producer_floor":101`), false},
		{"exponent floor", entry(`"reader_floor":1e2,"producer_floor":101`), false},
		{"floor beyond int64", entry(`"reader_floor":9223372036854775808,"producer_floor":101`), false},
		{"enable null", with(`["batch_response_v2"]`, `null`), false},
		{"enable string", with(`["batch_response_v2"]`, `"batch_response_v2"`), false},
		{"enable number", with(`["batch_response_v2"]`, `[1]`), false},
		{"enable duplicate", with(`["batch_response_v2"]`, `["batch_response_v2","batch_response_v2"]`), false},
		{"enable unknown name", with(`["batch_response_v2"]`, `["batch_response_v3"]`), false},
		{"enable without baseline", `{"version":1,"baselines":{},"enable":["batch_response_v2"]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseWorkshopContracts([]byte(tc.data)); (err == nil) != tc.accept {
				t.Fatalf("accept=%v: %v", err == nil, err)
			}
		})
	}
}

func authorizationCode(err error) string {
	var refusal *AuthorizationError
	if errors.As(err, &refusal) {
		return refusal.Code
	}
	return ""
}

func TestWorkshopContracts_Authorization(t *testing.T) {
	floors := func(reader, producer, enable string) string {
		return `{"version":1,"baselines":{"batch_response_v2":{"reader_floor":` + reader + `,"producer_floor":` + producer + `}},"enable":[` + enable + `]}`
	}
	name := `"batch_response_v2"`
	for _, tc := range []struct {
		test, sequence, descriptor string
		present                    bool
		code                       string
		baseline                   int64
	}{
		{"enabled", "200", floors("101", "101", name), true, "", 101},
		{"floor just below sequence", "200", floors("199", "199", name), true, "", 199},
		{"missing descriptor", "200", "", false, AuthorizationNotEnabling, 0},
		{"advertised only", "200", floors("101", "101", ""), true, AuthorizationNotEnabling, 0},
		{"empty descriptor", "200", `{"version":1,"baselines":{},"enable":[]}`, true, AuthorizationNotEnabling, 0},
		{"unequal floors not enabled", "200", floors("101", "102", ""), true, AuthorizationNotEnabling, 0},
		{"malformed descriptor", "200", `{"version":1}`, true, AuthorizationUnverified, 0},
		{"unequal floors", "200", floors("101", "102", name), true, AuthorizationOrder, 0},
		{"floor equals sequence", "200", floors("200", "200", name), true, AuthorizationOrder, 0},
		{"floor above sequence", "200", floors("201", "201", name), true, AuthorizationOrder, 0},
		{"sequence beyond int64", "9223372036854775808", floors("101", "101", name), true, AuthorizationUnverified, 0},
		{"floor beyond int64", "200", floors("9223372036854775808", "9223372036854775808", name), true, AuthorizationUnverified, 0},
	} {
		t.Run(tc.test, func(t *testing.T) {
			result := &ImageResult{Result: Result{Manifest: Manifest{"sequence": json.Number(tc.sequence)}, SHA256: "hash", ManifestBytes: []byte("m"), BundleBytes: []byte("b")}, Commit: "commit", Release: "v0.1.1", HostBundle: []byte("h"), Descriptor: []byte(tc.descriptor), HasDescriptor: tc.present}
			got, err := authorizeWorkshop(result)
			if authorizationCode(err) != tc.code || (tc.code != "" && got != nil) {
				t.Fatalf("got %v, want %q", err, tc.code)
			}
			if tc.code == "" && (got.Baseline != tc.baseline || got.Sequence != 200 || got.ManifestSHA256 != "hash" || got.Commit != "commit" || got.Release != "v0.1.1" || string(got.ManifestBytes) != "m" || string(got.BundleBytes) != "b" || string(got.HostBundle) != "h") {
				t.Fatalf("wrong authorization %+v", got)
			}
		})
	}
}

func TestWorkshopContracts_CommittedDescriptor(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "deploy", "host", workshopContractsFile))
	if errors.Is(err, fs.ErrNotExist) {
		_, err = authorizeWorkshop(&ImageResult{Result: Result{Manifest: Manifest{"sequence": json.Number("1")}}})
		if authorizationCode(err) != AuthorizationNotEnabling {
			t.Fatalf("missing descriptor: %v", err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	contracts, err := parseWorkshopContracts(data)
	if err != nil {
		t.Fatalf("committed descriptor: %v", err)
	}
	for _, name := range contracts.enable {
		if baseline := contracts.baselines[name]; baseline.reader != baseline.producer {
			t.Fatalf("%s floors differ", name)
		}
	}
}
