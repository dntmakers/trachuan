package steprecipe

import (
	"bytes"
	"encoding/json"
	"io"
	"math/big"
	"strings"
)

func admissibleNumber(value string) (*big.Rat, bool) {
	mantissa, _, _ := strings.Cut(value, "e")
	mantissa, _, _ = strings.Cut(mantissa, "E")
	digits := 0
	for _, char := range mantissa {
		if char >= '0' && char <= '9' {
			digits++
			if digits > 400 {
				return nil, false
			}
		}
	}
	if i := strings.IndexAny(value, "eE"); i >= 0 {
		exponent := value[i+1:]
		exponent = strings.TrimPrefix(strings.TrimPrefix(exponent, "+"), "-")
		n := 0
		for _, digit := range exponent {
			n = n*10 + int(digit-'0')
			if n > 400 {
				return nil, false
			}
		}
	}
	return new(big.Rat).SetString(value)
}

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
	x, y := json.NewDecoder(bytes.NewReader(left)), json.NewDecoder(bytes.NewReader(right))
	x.UseNumber()
	y.UseNumber()
	for {
		l, lerr := x.Token()
		r, rerr := y.Token()
		if lerr != nil || rerr != nil {
			return lerr == io.EOF && rerr == io.EOF
		}
		ln, lok := l.(json.Number)
		rn, rok := r.(json.Number)
		if lok || rok {
			if !lok || !rok {
				return false
			}
			lv, lok := admissibleNumber(string(ln))
			rv, rok := admissibleNumber(string(rn))
			if !lok || !rok || lv.Cmp(rv) != 0 {
				return false
			}
			continue
		}
		if l != r {
			return false
		}
	}
}
