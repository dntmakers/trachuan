package knowledge

import "testing"

func TestLiteralDateProof(t *testing.T) {
	tests := []struct {
		name, text, quote string
		tokens            []dateToken
		want              bool
	}{
		{"cut before", "21/10/2024", "1/10/2024", []dateToken{{"1/10/2024", "2024-10-01"}}, false},
		{"cut after", "1/10/20240", "1/10/2024", []dateToken{{"1/10/2024", "2024-10-01"}}, false},
		{"embedded", "21/10/2024", "21/10/2024", []dateToken{{"1/10/2024", "2024-10-01"}}, false},
		{"later quote", "21/10/2024; 1/10/2024", "1/10/2024", []dateToken{{"1/10/2024", "2024-10-01"}}, true},
		{"later token", "21/10/2024; 1/10/2024", "21/10/2024; 1/10/2024", []dateToken{{"1/10/2024", "2024-10-01"}}, true},
		{"letter", "á1/10/2024", "1/10/2024", []dateToken{{"1/10/2024", "2024-10-01"}}, false},
		{"mark", "1/10/2024́", "1/10/2024", []dateToken{{"1/10/2024", "2024-10-01"}}, false},
		{"unicode digit", "١1/10/2024", "1/10/2024", []dateToken{{"1/10/2024", "2024-10-01"}}, false},
		{"slash", "1/10/2024/", "1/10/2024", []dateToken{{"1/10/2024", "2024-10-01"}}, false},
		{"hyphen", "-1/10/2024", "1/10/2024", []dateToken{{"1/10/2024", "2024-10-01"}}, false},
		{"dot", "1/10/2024.", "1/10/2024", []dateToken{{"1/10/2024", "2024-10-01"}}, false},
		{"punctuation", "(1/10/2024)", "1/10/2024", []dateToken{{"1/10/2024", "2024-10-01"}}, true},
		{"both tokens", "1/10/2024 và 02/11/2024", "1/10/2024 và 02/11/2024", []dateToken{{"1/10/2024", "2024-10-01"}, {"02/11/2024", "2024-11-02"}}, true},
		{"one quote required", "1/10/2024 và 02/11/20240; 11/10/2024 và 02/11/2024", "1/10/2024 và 02/11/2024", []dateToken{{"1/10/2024", "2024-10-01"}, {"02/11/2024", "2024-11-02"}}, false},
		{"missing quote", "1/10/2024", "x1/10/2024", []dateToken{{"1/10/2024", "2024-10-01"}}, false},
		{"empty tokens", "1/10/2024", "1/10/2024", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := literalDateProof(tt.text, tt.quote, tt.tokens); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestValidDateToken(t *testing.T) {
	tests := []struct {
		token, date string
		want        bool
	}{
		{"01/7/2024", "2024-07-01", true},
		{"1/07/2024", "2024-07-01", true},
		{"01/07/2024", "2024-07-01", true},
		{"ngày 01 tháng 7 năm 2024", "2024-07-01", true},
		{"ngày\t1 tháng 07 năm 2024", "2024-07-01", true},
		{"29/2/2024", "2024-02-29", true},
		{"29/2/2023", "2023-02-29", false},
		{"31/4/2024", "2024-04-30", false},
		{"0/1/2024", "2024-01-01", false},
		{"1/00/2024", "2024-01-01", false},
		{"1/1/0000", "0000-01-01", false},
		{"001/1/2024", "2024-01-01", false},
		{"1/1/20240", "2024-01-01", false},
		{"1/1/2024 extra", "2024-01-01", false},
		{"1/1/2024", "2024-01-02", false},
		{"sau 10 ngày kể từ ngày ký", "2024-01-01", false},
	}
	for _, tt := range tests {
		t.Run(tt.token, func(t *testing.T) {
			if got := validDateToken(dateToken{tt.token, tt.date}); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}
