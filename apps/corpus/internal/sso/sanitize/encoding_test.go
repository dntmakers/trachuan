package sanitize

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestPage_UTF8Only(t *testing.T) {
	for _, media := range []string{"text/plain", "text/html"} {
		for _, tc := range []struct {
			name, contentType string
			body              []byte
			valid             bool
		}{
			{"absent", media, []byte("hello"), true},
			{"mixed case", media + `; charset="UtF-8"`, []byte("hello"), true},
			{"other", media + "; charset=latin1", []byte("hello"), false},
			{"extended", media + "; charset*=utf-8''utf-8", []byte("hello"), false},
			{"escaped", media + `; charset="utf\-8"`, []byte("hello"), false},
			{"repeated", media + "; charset=utf-8; charset=utf-8", []byte("hello"), false},
			{"conflicting", media + "; charset=utf-8; charset=latin1", []byte("hello"), false},
			{"invalid", media, []byte{0xff}, false},
			{"utf16le", media, []byte{0xff, 0xfe, 0x61, 0}, false},
			{"utf16be", media, []byte{0xfe, 0xff, 0, 0x61}, false},
			{"utf32le", media, []byte{0xff, 0xfe, 0, 0}, false},
			{"utf32be", media, []byte{0, 0, 0xfe, 0xff}, false},
		} {
			t.Run(media+"/"+tc.name, func(t *testing.T) {
				got, _, err := Page(tc.contentType, tc.body)
				if tc.valid {
					if err != nil || !bytes.Equal(got, tc.body) {
						t.Fatalf("got %q %v", got, err)
					}
				} else if !errors.Is(err, ErrMalformed) {
					t.Fatalf("got %v, want ErrMalformed", err)
				}
			})
		}
	}
	for _, body := range []string{`<meta charset="latin1">`, `<meta http-equiv="Content-Type" content="text/html; charset=latin1">`, `<?xml version="1.0" encoding="ISO-8859-1"?><p>x</p>`} {
		if _, _, err := Page("text/html", []byte(body)); !errors.Is(err, ErrMalformed) {
			t.Errorf("%q: %v", body, err)
		}
	}
	if _, _, err := Page("application/xhtml+xml", []byte("<p>x</p>")); !errors.Is(err, ErrMedia) {
		t.Errorf("xhtml: %v", err)
	}
}

func TestPage_EmptyAttributeValues(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{`<input value=secret type=hidden x='z'>`, `<input value="" type=hidden x='z'>`},
		{`<input type='hidden' value = 'secret' value="last">`, `<input type='hidden' value = '' value="">`},
		{`<div nonce=secret>`, `<div nonce="">`},
		{`<div nonce= secret x=1>`, `<div nonce= "" x=1>`},
	} {
		got, _, err := Page("text/html", []byte(tc.in))
		if err != nil || string(got) != tc.want {
			t.Errorf("%q: got %q %v, want %q", tc.in, got, err, tc.want)
		}
	}
}

func TestPage_AttributesHasBoundedComplexity(t *testing.T) {
	body := []byte("<input " + strings.Repeat("a='"+strings.Repeat("x", 9900)+"' ", 2000) + "value=secret type=hidden>")
	allocs := testing.AllocsPerRun(1, func() {
		_, _, err := Page("text/html", body)
		if err != nil {
			t.Fatal(err)
		}
	})
	if allocs > 10000 {
		t.Fatalf("allocations %.0f exceed limit", allocs)
	}
}
