package login

import "testing"

func TestNormalizeHost(t *testing.T) {
	tests := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"github.com", "github.com", false},
		{" GitHub.COM. ", "github.com", false},
		{"user.github.io", "user.github.io", false},
		{"localhost", "localhost", false},
		{"app.localhost", "app.localhost", false},
		{"https://github.com", "", true},
		{"www.github.com", "", true},
		{"github.com/login", "", true},
		{"github.com:443", "", true},
		{"user@github.com", "", true},
		{"com", "", true},
		{"192.0.2.1", "", true},
		{"xn--github-9u8b.com", "", true},
		{"-bad.example.com", "", true},
		{"bad-.example.com", "", true},
		{"bad_label.example.com", "", true},
		{"", "", true},
	}
	for _, tc := range tests {
		got, err := NormalizeHost(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("NormalizeHost(%q) = %q, want error", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("NormalizeHost(%q): %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("NormalizeHost(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestMatchOrigin(t *testing.T) {
	tests := []struct {
		name      string
		site      string
		origin    string
		allowHTTP bool
		wantErr   bool
	}{
		{"exact https", "github.com", "https://github.com/login", false, false},
		{"subdomain", "github.com", "https://www.github.com/login", false, false},
		{"path and query", "github.com", "https://github.com/session?return_to=%2F", false, false},
		{"lookalike suffix", "github.com", "https://github.com.evil.example/login", false, true},
		{"lookalike prefix", "github.com", "https://evilgithub.com/login", false, true},
		{"other site", "github.com", "https://example.com/login", false, true},
		{"http rejected", "github.com", "http://github.com/login", false, true},
		{"nonstandard port", "github.com", "https://github.com:8443/login", false, true},
		{"userinfo", "github.com", "https://user:pass@github.com/login", false, true},
		{"punycode", "github.com", "https://xn--github-9u8b.com/login", false, true},
		{"localhost http allowed", "localhost", "http://localhost:3000/login", true, false},
		{"localhost http rejected without flag", "localhost", "http://localhost:3000/login", false, true},
		{"localhost subdomain", "localhost", "http://app.localhost:3000/login", true, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := MatchOrigin(tc.site, tc.origin, tc.allowHTTP)
			if tc.wantErr && err == nil {
				t.Fatalf("MatchOrigin(%q, %q) = nil, want error", tc.site, tc.origin)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("MatchOrigin(%q, %q): %v", tc.site, tc.origin, err)
			}
		})
	}
}

func TestValidateCDPURL(t *testing.T) {
	tests := []struct {
		url     string
		wantErr bool
	}{
		{"ws://127.0.0.1:9222/devtools/page/ABC", false},
		{"ws://localhost:9222/devtools/page/ABC", false},
		{"wss://127.0.0.1:9222/devtools/page/ABC", false},
		{"ws://[::1]:9222/devtools/page/ABC", false},
		{"ws://192.0.2.10:9222/devtools/page/ABC", true},
		{"ws://example.com:9222/devtools/page/ABC", true},
		{"http://127.0.0.1:9222/devtools/page/ABC", true},
		{"ws://127.0.0.1:9222/devtools/browser/ABC", true},
		{"ws://127.0.0.1/devtools/page/ABC", true},
		{"ws://user:pass@127.0.0.1:9222/devtools/page/ABC", true},
	}
	for _, tc := range tests {
		err := ValidateCDPURL(tc.url)
		if tc.wantErr && err == nil {
			t.Errorf("ValidateCDPURL(%q) = nil, want error", tc.url)
		}
		if !tc.wantErr && err != nil {
			t.Errorf("ValidateCDPURL(%q): %v", tc.url, err)
		}
	}
}

func TestMatchApprovedOriginIsExact(t *testing.T) {
	cases := []struct {
		name     string
		approved string
		actual   string
		ok       bool
	}{
		{"same", "https://github.com", "https://github.com/login?next=x", true},
		{"default port", "https://github.com:443", "https://github.com/login", true},
		{"subdomain", "https://github.com", "https://gist.github.com/login", false},
		{"other port", "https://github.com", "https://github.com:8443/login", false},
		{"http", "https://github.com", "http://github.com/login", false},
		{"foreign", "https://github.com", "https://github.com.evil.example/login", false},
	}
	for _, tc := range cases {
		err := MatchApprovedOrigin("github.com", tc.approved, tc.actual)
		if tc.ok && err != nil {
			t.Errorf("%s: unexpected error: %v", tc.name, err)
		}
		if !tc.ok && err == nil {
			t.Errorf("%s: expected a mismatch", tc.name)
		}
	}
}

func TestMatchApprovedOriginRejectsForeignApproval(t *testing.T) {
	if err := MatchApprovedOrigin("github.com", "https://evil.example", "https://evil.example"); err == nil {
		t.Fatal("an approval for another domain must be rejected")
	}
}

func TestMatchApprovedOriginAllowsLocalhostHTTP(t *testing.T) {
	if err := MatchApprovedOrigin("localhost", "http://localhost:57420", "http://localhost:57420/login"); err != nil {
		t.Fatalf("localhost http approval: %v", err)
	}
	if err := MatchApprovedOrigin("localhost", "http://localhost:57420", "http://localhost:57421/login"); err == nil {
		t.Fatal("a different localhost port must be rejected")
	}
}
