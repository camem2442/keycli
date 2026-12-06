package site

import "testing"

func TestNormalizeHostTable(t *testing.T) {
	for _, tc := range []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{"registrable", "GitHub.com.", "github.com", false},
		{"localhost", "localhost", "localhost", false},
		{"subdomain rejected", "gist.github.com", "", true},
		{"url rejected", "https://github.com/login", "", true},
		{"ip rejected", "192.0.2.1", "", true},
		{"punycode rejected", "xn--bcher-kva.example", "", true},
		{"empty", "", "", true},
		{"bad label", "-bad.example", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeHost(tc.in)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if !tc.wantErr && got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMatchOriginTable(t *testing.T) {
	for _, tc := range []struct {
		name      string
		siteHost  string
		origin    string
		allowHTTP bool
		wantErr   bool
	}{
		{"exact", "github.com", "https://github.com/login", false, false},
		{"subdomain", "github.com", "https://gist.github.com/x", false, false},
		{"foreign", "github.com", "https://example.com", false, true},
		{"http rejected", "github.com", "http://github.com", false, true},
		{"http localhost allowed", "localhost", "http://localhost:8080", true, false},
		{"userinfo rejected", "github.com", "https://u:p@github.com", false, true},
		{"punycode rejected", "github.com", "https://xn--bcher-kva.github.com", false, true},
		{"nonstandard port", "github.com", "https://github.com:8443", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := MatchOrigin(tc.siteHost, tc.origin, tc.allowHTTP)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

func TestMatchApprovedOriginExactness(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		siteHost, approved, actual string
		wantErr                    bool
	}{
		{"exact", "github.com", "https://github.com", "https://github.com/", false},
		{"subdomain differs", "github.com", "https://github.com", "https://gist.github.com", true},
		{"port differs", "example.com", "https://example.com:8443", "https://example.com", true},
		{"foreign approval", "github.com", "https://example.com", "https://example.com", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := MatchApprovedOrigin(tc.siteHost, tc.approved, tc.actual)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}
