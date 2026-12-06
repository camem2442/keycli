package site

import "testing"

func TestNormalizeOrigin(t *testing.T) {
	for _, tc := range []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{"https default port", "https://GitHub.com:443/login", "https://github.com", false},
		{"http default port", "http://example.com:80", "http://example.com", false},
		{"non-default port", "https://example.com:8443/login", "https://example.com:8443", false},
		{"path dropped", "https://example.com/login?x=1#y", "https://example.com", false},
		{"uppercase scheme", "HTTPS://example.com", "https://example.com", false},
		{"userinfo rejected", "https://user:pass@example.com", "", true},
		{"missing host", "https:///login", "", true},
		{"bad scheme", "ftp://example.com", "", true},
		{"invalid url", "://", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeOrigin(tc.in)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if !tc.wantErr && got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
