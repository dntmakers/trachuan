package steprecipe

import (
	"bytes"
	"encoding/json"
	"io"
	"math/big"
)

func MatchesJSON(raw []byte, expected any) bool {
	encoded, err := json.Marshal(expected)
	return err == nil && EqualJSON(raw, encoded)
}

func EqualJSON(a, b []byte) bool {
	left, err := CanonicalJSON(a)
	if err != nil {
		return false
	}
	right, err := CanonicalJSON(b)
	if err != nil {
		return false
	}
	if bytes.Equal(left, right) {
		return true
	}
	x, y := json.NewDecoder(bytes.NewReader(left)), json.NewDecoder(bytes.NewReader(right))
	x.UseNumber()
	y.UseNumber()
	for {
		l, lerr := x.Token()
		r, rerr := y.Token()
		if lerr != nil || rerr != nil {
			return lerr == io.EOF && rerr == io.EOF
		}
		if l == r {
			continue
		}
		ln, lok := l.(json.Number)
		rn, rok := r.(json.Number)
		if !lok || !rok {
			return false
		}
		lv, lok := new(big.Rat).SetString(string(ln))
		rv, rok := new(big.Rat).SetString(string(rn))
		if !lok || !rok || lv.Cmp(rv) != 0 {
			return false
		}
	}
}
