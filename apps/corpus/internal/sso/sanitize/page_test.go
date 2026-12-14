package sanitize

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestPage_Redactions(t *testing.T) {
	tests := []struct {
		name, media, input, want string
		counts                   Redactions
		secrets                  []string
	}{
		{name: "unchanged", media: "text/html", input: "<!DOCTYPE html>\n<P id='x'>Hi &amp; bye</P>", want: "<!DOCTYPE html>\n<P id='x'>Hi &amp; bye</P>"},
		{name: "hidden", media: "text/html", input: `<INPUT TYPE='HIDDEN' value='secret1'>`, want: `<INPUT TYPE="HIDDEN" value="">`, counts: Redactions{HiddenInputs: 1}, secrets: []string{"secret1"}},
		{name: "meta", media: "text/html", input: `<META http-equiv="CSRF" content="secret2"/>`, want: `<META http-equiv="CSRF" content=""/>`, counts: Redactions{MetaTokens: 1}, secrets: []string{"secret2"}},
		{name: "nonce", media: "text/html", input: `<div nonce="secret3" nonce="secret4">x</div>`, want: `<div nonce="" nonce="">x</div>`, counts: Redactions{Nonces: 2}, secrets: []string{"secret3", "secret4"}},
		{name: "script", media: "text/html", input: `<script>const token='secret5'; const x='</not-script>';</script>`, want: `<script></script>`, counts: Redactions{Scripts: 1}, secrets: []string{"secret5"}},
		{name: "duplicate values", media: "text/html", input: `<input type=hidden value=secret9 value=secret10>`, want: `<input type="hidden" value="" value="">`, counts: Redactions{HiddenInputs: 1}, secrets: []string{"secret9", "secret10"}},
		{name: "hidden no value", media: "text/html", input: `<input type=hidden>`, want: `<input type=hidden>`},
		{name: "script with src", media: "text/html", input: `<script src="a.js">var csrfToken="SECRET"</script>`, want: `<script src="a.js"></script>`, counts: Redactions{Scripts: 1}, secrets: []string{"SECRET"}},
		{name: "self closing script", media: "text/html", input: `<script/>var token="SECRET"</script>`, want: `<script/></script>`, counts: Redactions{Scripts: 1}, secrets: []string{"SECRET"}},
		{name: "script nested tag", media: "text/html", input: `<script/><b>var token="SECRET"</b></script>`, want: `<script/></script>`, counts: Redactions{Scripts: 1}, secrets: []string{"SECRET"}},
		{name: "script comment", media: "text/html", input: `<script/><!-- x -->csrf="SECRET"</script>`, want: `<script/></script>`, counts: Redactions{Scripts: 1}, secrets: []string{"SECRET"}},
		{name: "script stray end", media: "text/html", input: `<script></div>session="SECRET"</script>`, want: `<script></script>`, counts: Redactions{Scripts: 1}, secrets: []string{"SECRET"}},
		{name: "script plain function", media: "text/html", input: `<script>plain()</script>`, want: `<script>plain()</script>`},
		{name: "empty script with src", media: "text/html", input: `<script src=x></script>`, want: `<script src=x></script>`},
		{name: "plain script", media: "text/html", input: `<script>const x='</other>';</script>`, want: `<script>const x='</other>';</script>`},
		{name: "plain", media: "text/plain", input: `<input type=hidden value=secret>`, want: `<input type=hidden value=secret>`},
		{name: "charset", media: "TEXT/HTML; charset=utf-8", input: `<input type=hidden value=secret6>`, want: `<input type="hidden" value="">`, counts: Redactions{HiddenInputs: 1}, secrets: []string{"secret6"}},
		{name: "unclosed ordinary elements", media: "text/html", input: `<html><body>hello`, want: `<html><body>hello`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, counts, err := Page(tt.media, []byte(tt.input))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want || counts != tt.counts {
				t.Fatalf("got %q %#v, want %q %#v", got, counts, tt.want, tt.counts)
			}
			for _, secret := range tt.secrets {
				if bytes.Contains(got, []byte(secret)) {
					t.Fatalf("secret remains: %q", secret)
				}
			}
		})
	}
}

func TestPage_Malformed(t *testing.T) {
	for name, input := range map[string]string{
		"hidden input":                   `<input type=hidden value="secret`,
		"meta":                           `<meta`,
		"comment":                        `<!-- unfinished >`,
		"doctype":                        `<!DOCTYPE html`,
		"self closing script nested tag": `<script/><b>x`,
		"self closing script with src":   `<script src=a />var token="SECRET"`,
		"inline script with marker":      `<script>cookie secret`,
		"inline script without marker":   `<script>plain text`,
		"truncated":                      `<div><input type=hidden value=secret7><script>cookie secret8`,
		"partial close":                  `<script>plain text</script`,
	} {
		t.Run(name, func(t *testing.T) {
			got, counts, err := Page("text/html", []byte(input))
			if !errors.Is(err, ErrMalformed) || got != nil || counts != (Redactions{}) {
				t.Fatalf("got %q %#v %v, want nil output and ErrMalformed", got, counts, err)
			}
		})
	}
}

func TestPage_SelfClosingScriptTokenTypes(t *testing.T) {
	z := html.NewTokenizer(strings.NewReader(`<script/><b>x</b></script>`))
	var got []html.TokenType
	for {
		kind := z.Next()
		got = append(got, kind)
		if kind == html.ErrorToken {
			break
		}
	}
	want := []html.TokenType{html.SelfClosingTagToken, html.TextToken, html.EndTagToken, html.ErrorToken}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestPage_Limits(t *testing.T) {
	tests := []struct {
		name, media, input string
		want               error
	}{
		{"media", "application/json", "{}", ErrMedia}, {"empty media", "", "x", ErrMedia},
		{"large", "text/plain", strings.Repeat("x", MaxBytes+1), ErrTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := Page(tt.media, []byte(tt.input))
			if !errors.Is(err, tt.want) {
				t.Fatalf("got %v want %v", err, tt.want)
			}
		})
	}
}

func TestPage_UnchangedGenerated(t *testing.T) {
	for i := 0; i < 1000; i++ {
		input := fmt.Sprintf("<!doctype html><DIV data-n='%d'>text &amp; %d<br/></DIV>", i, i)
		got, counts, err := Page("text/html", []byte(input))
		if err != nil || string(got) != input || counts != (Redactions{}) {
			t.Fatalf("case %d: %q %#v %v", i, got, counts, err)
		}
	}
	input := strings.Repeat("<div>", 500) + strings.Repeat("</div>", 500)
	got, counts, err := Page("text/html", []byte(input))
	if err != nil || string(got) != input || counts != (Redactions{}) {
		t.Fatalf("deep input mismatch: %v", err)
	}
	input = strings.Repeat("<p>abcdefghij</p>", 60000)
	got, counts, err = Page("text/html", []byte(input))
	if err != nil || string(got) != input || counts != (Redactions{}) {
		t.Fatalf("large input mismatch: %v", err)
	}
}
