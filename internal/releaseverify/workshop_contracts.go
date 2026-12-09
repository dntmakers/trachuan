package releaseverify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strconv"
)

const (
	BatchResponseV2          = "batch_response_v2"
	AuthorizationUnverified  = "authorization_unverified"
	AuthorizationNotEnabling = "authorization_not_enabling"
	AuthorizationOrder       = "authorization_order"
	workshopContractsFile    = "workshop-contracts.json"
	workshopContractsLimit   = 16 * 1024
)

type AuthorizationError struct {
	Code string
	Err  error
}

func (e *AuthorizationError) Error() string { return e.Code + ": " + e.Err.Error() }
func (e *AuthorizationError) Unwrap() error { return e.Err }

type WorkshopAuthorization struct {
	ManifestSHA256 string
	Commit         string
	Release        string
	Sequence       int64
	Baseline       int64
	ManifestBytes  []byte
	BundleBytes    []byte
	HostBundle     []byte
}

type workshopBaseline struct{ reader, producer int64 }

type workshopContracts struct {
	baselines map[string]workshopBaseline
	enable    []string
}

func VerifyWorkshopAuthorization(ctx context.Context, manifest, bundle, hostBundle []byte) (*WorkshopAuthorization, error) {
	home, err := accountHome()
	if err != nil {
		return nil, &AuthorizationError{AuthorizationUnverified, err}
	}
	return verifyWorkshopManaged(ctx, home, manifest, bundle, hostBundle, stagedCosign, runCommand)
}

func verifyWorkshopManaged(ctx context.Context, home string, manifest, bundle, hostBundle []byte, executable func(string) (string, error), runner commandRunner) (*WorkshopAuthorization, error) {
	result, err := verifyImageManaged(ctx, home, "", manifest, bundle, hostBundle, executable, runner)
	if err != nil {
		return nil, &AuthorizationError{AuthorizationUnverified, err}
	}
	return authorizeWorkshop(result)
}

func authorizeWorkshop(result *ImageResult) (*WorkshopAuthorization, error) {
	number, _ := result.Manifest["sequence"].(json.Number)
	sequence, err := strconv.ParseInt(string(number), 10, 64)
	if err != nil {
		return nil, &AuthorizationError{AuthorizationUnverified, errors.New("image sequence out of range")}
	}
	if !result.HasDescriptor {
		return nil, &AuthorizationError{AuthorizationNotEnabling, errors.New("release has no workshop contract descriptor")}
	}
	contracts, err := parseWorkshopContracts(result.Descriptor)
	if err != nil {
		return nil, &AuthorizationError{AuthorizationUnverified, err}
	}
	if !slices.Contains(contracts.enable, BatchResponseV2) {
		return nil, &AuthorizationError{AuthorizationNotEnabling, errors.New("release does not enable " + BatchResponseV2)}
	}
	baseline := contracts.baselines[BatchResponseV2]
	if baseline.reader != baseline.producer {
		return nil, &AuthorizationError{AuthorizationOrder, errors.New("reader and producer floors differ")}
	}
	if baseline.reader >= sequence {
		return nil, &AuthorizationError{AuthorizationOrder, errors.New("floors are not below the release sequence")}
	}
	return &WorkshopAuthorization{ManifestSHA256: result.SHA256, Commit: result.Commit, Release: result.Release, Sequence: sequence, Baseline: baseline.reader, ManifestBytes: result.ManifestBytes, BundleBytes: result.BundleBytes, HostBundle: result.HostBundle}, nil
}

func parseWorkshopContracts(data []byte) (workshopContracts, error) {
	invalid := errors.New("invalid workshop contract descriptor")
	if len(data) > workshopContractsLimit {
		return workshopContracts{}, errors.New("workshop contract descriptor too large")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	v, err := readValue(d)
	if err != nil {
		return workshopContracts{}, invalid
	}
	if _, err = d.Token(); err != io.EOF {
		return workshopContracts{}, invalid
	}
	m, ok := fields(v, "version baselines enable", "")
	if !ok || m["version"] != json.Number("1") {
		return workshopContracts{}, invalid
	}
	baselines, ok := m["baselines"].(map[string]any)
	if !ok {
		return workshopContracts{}, invalid
	}
	out := workshopContracts{baselines: map[string]workshopBaseline{}}
	for name, value := range baselines {
		entry, valid := fields(value, "reader_floor producer_floor", "")
		if name != BatchResponseV2 || !valid {
			return workshopContracts{}, invalid
		}
		reader, readerOK := workshopFloor(entry["reader_floor"])
		producer, producerOK := workshopFloor(entry["producer_floor"])
		if !readerOK || !producerOK {
			return workshopContracts{}, invalid
		}
		out.baselines[name] = workshopBaseline{reader: reader, producer: producer}
	}
	enable, ok := m["enable"].([]any)
	if !ok {
		return workshopContracts{}, invalid
	}
	for _, value := range enable {
		name, isString := value.(string)
		_, listed := out.baselines[name]
		if !isString || !listed || (len(out.enable) > 0 && out.enable[len(out.enable)-1] >= name) {
			return workshopContracts{}, invalid
		}
		out.enable = append(out.enable, name)
	}
	return out, nil
}

func workshopFloor(value any) (int64, bool) {
	if !positive(value) {
		return 0, false
	}
	n, err := strconv.ParseInt(string(value.(json.Number)), 10, 64)
	return n, err == nil
}
