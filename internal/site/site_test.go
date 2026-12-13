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

func TestMatchSessionOriginFollowsTheApprovedDomain(t *testing.T) {
	// Google signs in on accounts.google.com and lands on myaccount.google.com;
	// Oracle signs in on an IDCS host and lands on cloud.oracle.com. Both are
	// inside the approved registrable domain, so a read-only check may read
	// them, and the observed host is reported.
	cases := []struct {
		name     string
		site     string
		approved string
		extra    []string
		actual   string
		wantHost string
		wantErr  bool
	}{
		{"exact origin", "google.com", "https://accounts.google.com", nil,
			"https://accounts.google.com/v3/signin/identifier", "", false},
		{"sibling host", "google.com", "https://accounts.google.com", nil,
			"https://myaccount.google.com/", "myaccount.google.com", false},
		// Oracle moves to cloud.oracle.com, which is a different registrable
		// domain from oraclecloud.com (eTLD+1 of cloud.oracle.com is
		// oracle.com). That case must be listed explicitly.
		{"oracle console needs an explicit host", "oraclecloud.com", "https://idcs-demo.identity.oraclecloud.com", nil,
			"https://cloud.oracle.com/", "", true},
		{"oracle console when listed", "oraclecloud.com", "https://idcs-demo.identity.oraclecloud.com", []string{"cloud.oracle.com"},
			"https://cloud.oracle.com/", "cloud.oracle.com", false},
		{"explicit cross-domain host", "google.com", "https://accounts.google.com", []string{"sso.example.net"},
			"https://sso.example.net/home", "sso.example.net", false},
		{"unlisted cross-domain host", "google.com", "https://accounts.google.com", []string{"sso.example.net"},
			"https://other.example.net/home", "", true},
		{"lookalike domain", "google.com", "https://accounts.google.com", nil,
			"https://accounts.google.com.evil.test/", "", true},
		{"unapproved site", "google.com", "https://accounts.google.com", nil,
			"https://naver.com/", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			host, err := MatchSessionOrigin(c.site, c.approved, c.extra, c.actual, false)
			if c.wantErr {
				if err == nil {
					t.Fatalf("accepted %s", c.actual)
				}
				return
			}
			if err != nil {
				t.Fatalf("rejected %s: %v", c.actual, err)
			}
			if host != c.wantHost {
				t.Fatalf("observed host = %q, want %q", host, c.wantHost)
			}
		})
	}
}

func TestNormalizeHostNameAcceptsASubdomain(t *testing.T) {
	if _, err := NormalizeHost("myaccount.google.com"); err == nil {
		t.Fatal("NormalizeHost accepted a subdomain as a site key")
	}
	got, err := NormalizeHostName("MyAccount.Google.com.")
	if err != nil {
		t.Fatalf("NormalizeHostName: %v", err)
	}
	if got != "myaccount.google.com" {
		t.Fatalf("NormalizeHostName = %q", got)
	}
	if _, err := NormalizeHostName("https://myaccount.google.com/"); err == nil {
		t.Fatal("NormalizeHostName accepted a URL")
	}
}
