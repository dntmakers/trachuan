//go:build frameworksproof

package proof

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strings"
	"unicode/utf8"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/releaseverify"
)

var (
	ErrVectorEvidence     error = codedSentinel{message: "vector", code: CodeEvidence}
	ErrVectorDisagreement error = codedSentinel{message: "vector disagreement", code: CodeVector}
)

type VectorRow struct {
	Release      string `json:"release"`
	CaseID       string `json:"case_id"`
	RecipeHash   string `json:"recipe_hash"`
	TokenCount   int    `json:"token_count"`
	VectorSHA256 string `json:"vector_sha256"`
}

func NewVectorRow(release, caseID string, v embedding.Vector, recipe embedding.Recipe) (VectorRow, error) {
	writer, err := build.ProofWriterPair()
	if err != nil {
		return VectorRow{}, err
	}
	if recipe != writer.Query || serve.ValidateProofVector(v, recipe) != nil {
		return VectorRow{}, ErrProofRuntime
	}
	hash := sha256.New()
	var data [4]byte
	for _, value := range v.Values {
		binary.LittleEndian.PutUint32(data[:], math.Float32bits(value))
		_, _ = hash.Write(data[:])
	}
	row := VectorRow{Release: release, CaseID: caseID, RecipeHash: v.RecipeHash, TokenCount: v.TokenCount, VectorSHA256: hex.EncodeToString(hash.Sum(nil))}
	dataJSON, err := json.Marshal(row)
	if err != nil || !utf8.ValidString(caseID) || !validVectorRowBytes(dataJSON) || !validVectorRow(row) {
		return VectorRow{}, ErrVectorEvidence
	}
	return row, nil
}
func DecodeVectorRow(r io.Reader) (VectorRow, error) {
	var row VectorRow
	data, err := io.ReadAll(io.LimitReader(r, 16385))
	if err != nil {
		return row, fmt.Errorf("read vector row: %w", err)
	}
	if !validVectorRowBytes(data) {
		return row, ErrVectorEvidence
	}
	canonical, err := exactjson.CanonicalJSON(data)
	if err != nil {
		return row, ErrVectorEvidence
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(canonical, &fields) != nil || len(fields) != 5 {
		return row, ErrVectorEvidence
	}
	for _, key := range []string{"release", "case_id", "recipe_hash", "token_count", "vector_sha256"} {
		v, ok := fields[key]
		if !ok || string(v) == "null" {
			return row, ErrVectorEvidence
		}
	}
	if json.Unmarshal(canonical, &row) != nil || !validVectorRow(row) {
		return VectorRow{}, ErrVectorEvidence
	}
	return row, nil
}
func validVectorRowBytes(data []byte) bool {
	return len(data) <= 16384 && utf8.Valid(data)
}

func validVectorRow(row VectorRow) bool {
	validHash := func(s string) bool {
		b, err := hex.DecodeString(s)
		return err == nil && len(b) == 32 && hex.EncodeToString(b) == s
	}
	writer, err := build.ProofWriterPair()
	return err == nil && releaseverify.ValidFrameworksRelease(row.Release) && strings.TrimSpace(row.CaseID) != "" && !strings.ContainsAny(row.CaseID, "\r\n") && row.TokenCount > 0 && row.TokenCount <= writer.Query.TokenCap && row.RecipeHash == writer.QueryHash && validHash(row.VectorSHA256)
}

type VectorCaseKey struct {
	Release string
	CaseID  string
}

func CheckVectorRows(rows []VectorRow, cases map[VectorCaseKey]string) error {
	type key struct{ query, recipe string }
	type identity struct {
		caseKey VectorCaseKey
		recipe  string
	}
	type value struct {
		hash   string
		tokens int
	}
	seen := map[identity]bool{}
	hashes := map[key]value{}
	disagreement := false
	for _, row := range rows {
		if !validVectorRow(row) {
			return ErrVectorEvidence
		}
		caseKey := VectorCaseKey{Release: row.Release, CaseID: row.CaseID}
		query, ok := cases[caseKey]
		if !ok || query == "" {
			return ErrVectorEvidence
		}
		k := key{query, row.RecipeHash}
		id := identity{caseKey, row.RecipeHash}
		if seen[id] {
			return ErrVectorEvidence
		}
		seen[id] = true
		v := value{row.VectorSHA256, row.TokenCount}
		if previous, ok := hashes[k]; ok && previous != v {
			disagreement = true
		}
		hashes[k] = v
	}
	if len(rows) != len(cases) {
		return ErrVectorEvidence
	}
	if disagreement {
		return ErrVectorDisagreement
	}
	return nil
}
