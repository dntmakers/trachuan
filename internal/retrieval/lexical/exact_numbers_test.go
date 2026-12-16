package lexical

import (
	"bytes"
	"testing"
)

func TestDecode_RejectsInexactNumbers(t *testing.T) {
	raw, err := Recipe1().JSON()
	if err != nil {
		t.Fatal(err)
	}
	bad := bytes.Replace(raw, []byte(`"k1":1.2`), []byte(`"k1":1.20000000000000001`), 1)
	if bytes.Equal(raw, bad) {
		t.Fatal("missing k1")
	}
	if _, err = Decode(bad); err == nil {
		t.Fatal("accepted inexact k1")
	}
}
