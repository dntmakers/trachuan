package steprecipe

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/stretchr/testify/require"
)

const fourFixture = `{"version":4,"status":"measured","dense_depth":50,"lexical_depth":50,"rrf":{"k":60,"dense_weight":1,"lexical_weight":0.5,"routed_lexical_weight":1},"abstention":{"statistic":"first-hit-best-permitted-cosine","threshold":0.5,"entitled_threshold":0.75,"status":"measured","calibration_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},"source":{"release":"vn/20990101","recipe_version":3,"calibration_sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"},"families":[["alpha","alpha"],["cisbenchgke1","cis:kubernetes"]]}`

func TestDecodeRetrieval_ClosedRecipe(t *testing.T) {
	r, err := DecodeRetrieval([]byte(fourFixture))
	require.NoError(t, err)
	require.Equal(t, .75, *r.Abstention.EntitledThreshold)
	for _, change := range [][2]string{
		{`"version":4`, `"version":3`}, {`"version":4`, `"version":2`}, {`"version":4`, `"Version":4`}, {`"version":4`, `"version":4,"version":4`},
		{`"dense_depth":50`, `"dense_depth":51`}, {`"lexical_depth":50`, `"lexical_depth":49`}, {`"k":60`, `"k":61`},
		{`"dense_weight":1`, `"dense_weight":2`}, {`"lexical_weight":0.5`, `"lexical_weight":1`}, {`"routed_lexical_weight":1`, `"routed_lexical_weight":0.5`},
		{`"lexical_weight":0.5`, `"lexical_weight":0.50000000000000001`}, {`"threshold":0.5`, `"threshold":-1.00000000000000001`}, {`"entitled_threshold":0.75`, `"entitled_threshold":2.0000000000000001`},
		{`"threshold":0.5,`, ``}, {`"threshold":0.5`, `"threshold":null`}, {`"threshold":0.5`, `"threshold":-1.1`},
		{`"entitled_threshold":0.75,`, ``}, {`"entitled_threshold":0.75`, `"entitled_threshold":null`}, {`"entitled_threshold":0.75`, `"entitled_threshold":"1"`},
		{`"entitled_threshold":0.75`, `"entitled_threshold":2.01`}, {`"entitled_threshold":0.75`, `"Entitled_threshold":0.75`},
		{`"status":"measured"`, `"status":"diagnostic"`}, {`"recipe_version":3`, `"recipe_version":4`},
		{`"source":{`, `"source":{"extra":true,`}, {`"abstention":{`, `"abstention":{"extra":true,`}, {`"rrf":{`, `"rrf":{"extra":true,`}, {`"version":4`, `"version":4,"extra":true`},
		{`["alpha","alpha"]`, `["alpha","alpha",""]`}, {`["alpha","alpha"]`, `["alpha","cis:linux"]`}, {`["alpha","alpha"]`, `["alpha","alpha"],["alpha","alpha"]`},
		{`["alpha","alpha"]`, `["bad code","bad code"]`}, {`["alpha","alpha"]`, `["bad--code","bad--code"]`},
		{`["alpha","alpha"]`, `["zeta","zeta"]`}, {`"families"`, `"Families"`}, {`"families"`, `"unknown"`},
	} {
		mutated := strings.Replace(fourFixture, change[0], change[1], 1)
		require.NotEqual(t, fourFixture, mutated)
		_, err = DecodeRetrieval([]byte(mutated))
		require.Error(t, err, change[1])
	}
	r.Version = 2
	r.Families = nil
	r.Abstention.EntitledThreshold = nil
	raw, err := json.Marshal(r)
	require.NoError(t, err)
	_, err = DecodeRetrieval(raw)
	require.NoError(t, err)
	for _, field := range []string{`"families":null`, `"families":[]`, `"entitled_threshold":null`} {
		target := `"source":`
		if strings.Contains(field, "entitled") {
			target = `"threshold":`
		}
		_, err = DecodeRetrieval([]byte(strings.Replace(string(raw), target, field+","+target, 1)))
		require.Error(t, err)
	}
}

func TestCalibrationHash_PathAndDraftBytes(t *testing.T) {
	r, err := DecodeRetrieval([]byte(fourFixture))
	require.NoError(t, err)
	var dense retrieval.DenseRecipe
	lex := lexical.Recipe1()
	d, err := json.Marshal(dense)
	require.NoError(t, err)
	l, err := json.Marshal(lex)
	require.NoError(t, err)
	draft := `{"version":4,"status":"","dense_depth":50,"lexical_depth":50,"rrf":{"k":60,"dense_weight":1,"lexical_weight":0.5,"routed_lexical_weight":1},"abstention":{"statistic":"first-hit-best-permitted-cosine","threshold":null,"entitled_threshold":null,"status":""},"source":{"release":"vn/20990101","recipe_version":3,"calibration_sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"},"families":[["alpha","alpha"],["cisbenchgke1","cis:kubernetes"]]}`
	sum := sha256.Sum256([]byte(`{"retrieval":` + draft + `,"dense":` + string(d) + `,"lexical":` + string(l) + `}`))
	for path, hash := range map[string]func(Retrieval, retrieval.DenseRecipe, lexical.Recipe) string{"public": CalibrationHash, "entitled": EntitledCalibrationHash} {
		expected := sha256.Sum256(append([]byte(path+"\x00"), sum[:]...))
		require.Equal(t, hex.EncodeToString(expected[:]), hash(r, dense, lex))
		changed := r
		changed.Abstention.Threshold, changed.Abstention.EntitledThreshold = changed.Abstention.EntitledThreshold, changed.Abstention.Threshold
		require.Equal(t, hash(r, dense, lex), hash(changed, dense, lex))
		changed.Families = [][2]string{{"alpha", "alpha"}}
		require.NotEqual(t, hash(r, dense, lex), hash(changed, dense, lex))
	}
}

func TestRetrievalFamily_OnlyBenchmarkStems(t *testing.T) {
	for group, stems := range map[string][]string{"cis:linux": {"ubuntu", "rhel", "debian"}, "cis:kubernetes": {"kubernetes", "gke", "eks", "aks", "oke", "openshift"}} {
		for _, stem := range stems {
			code := "cisbench" + stem + "1"
			require.Equal(t, group, RetrievalFamily(code, true))
			require.Equal(t, code, RetrievalFamily(code, false))
		}
	}
	require.Equal(t, "cisbenchotherubuntu", RetrievalFamily("cisbenchotherubuntu", true))
}
