package login

import "testing"

func TestApprovalKeyRoundTrip(t *testing.T) {
	cases := []struct{ host, account, key string }{
		{"github.com", "", "github.com"},
		{"google.com", "alpachacao", "google.com#alpachacao"},
		{"google.com", "alpachacao@gmail.com", "google.com#alpachacao@gmail.com"},
	}
	for _, c := range cases {
		if got := ApprovalKey(c.host, c.account); got != c.key {
			t.Fatalf("ApprovalKey(%q,%q) = %q, want %q", c.host, c.account, got, c.key)
		}
		host, account := SplitApprovalKey(c.key)
		if host != c.host || account != c.account {
			t.Fatalf("SplitApprovalKey(%q) = %q,%q", c.key, host, account)
		}
	}
}

func TestValidAccount(t *testing.T) {
	ok := []string{"a", "alpachacao", "alpachacao@gmail.com", "mocktimer24", "a.b_c-d+e"}
	for _, label := range ok {
		if err := ValidAccount(label); err != nil {
			t.Fatalf("ValidAccount(%q) = %v", label, err)
		}
	}
	bad := []string{"", "two words", "hash#tag", "한글", "a/b"}
	for _, label := range bad {
		if err := ValidAccount(label); err == nil {
			t.Fatalf("ValidAccount(%q) accepted", label)
		}
	}
}
