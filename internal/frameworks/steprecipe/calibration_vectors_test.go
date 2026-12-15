package steprecipe

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"

	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/stretchr/testify/require"
)

func TestCalibration_SharedBridgeBytes(t *testing.T) {
	data, err := os.ReadFile("../../../deploy/github/testdata/frameworks-recipe-vectors.json")
	require.NoError(t, err)
	var file struct {
		Four struct {
			Draft    string            `json:"draft_json"`
			Measured map[string]string `json:"measured_json"`
		} `json:"retrieval_four"`
		Calibration struct {
			Two      []byte `json:"draft_two_base64"`
			Four     []byte `json:"draft_four_base64"`
			Legacy   string `json:"two_sha256"`
			Public   string `json:"public_sha256"`
			Entitled string `json:"entitled_sha256"`
		} `json:"calibration"`
		Vectors []struct {
			Name  string
			Value struct {
				Parameters struct {
					Retrieval json.RawMessage `json:"retrieval_recipe"`
				}
			}
		}
	}
	require.NoError(t, json.Unmarshal(data, &file))
	var two json.RawMessage
	for _, v := range file.Vectors {
		if v.Name == "step_build" {
			two = v.Value.Parameters.Retrieval
		}
	}
	c := file.Calibration
	for _, tc := range []struct {
		wire, draft      []byte
		public, entitled string
	}{{two, c.Two, c.Legacy, ""}, {[]byte(file.Four.Draft), c.Four, c.Public, c.Entitled}, {[]byte(file.Four.Measured["valid"]), c.Four, c.Public, c.Entitled}} {
		var value struct {
			Dense   retrieval.DenseRecipe
			Lexical lexical.Recipe
		}
		require.NoError(t, json.Unmarshal(tc.draft, &value))
		r, err := DecodeRetrieval(tc.wire)
		require.NoError(t, err)
		sum := sha256.Sum256(tc.draft)
		public := sum
		if r.Version == 4 {
			public = sha256.Sum256(append([]byte("public\x00"), sum[:]...))
			entitled := sha256.Sum256(append([]byte("entitled\x00"), sum[:]...))
			require.Equal(t, tc.entitled, hex.EncodeToString(entitled[:]))
		}
		require.Equal(t, tc.public, hex.EncodeToString(public[:]))
		require.Equal(t, tc.public, CalibrationHash(r, value.Dense, value.Lexical))
		require.Equal(t, tc.entitled, EntitledCalibrationHash(r, value.Dense, value.Lexical))
	}
}
