package cdp

import "testing"

func TestValidateURL(t *testing.T) {
	valid := []string{
		"ws://127.0.0.1:9222/devtools/page/ABC",
		"ws://localhost:9222/devtools/page/ABC",
		"ws://[::1]:9222/devtools/page/ABC",
		"wss://127.0.0.1:9222/devtools/page/ABC",
	}
	for _, raw := range valid {
		if err := ValidateURL(raw); err != nil {
			t.Errorf("ValidateURL(%q) = %v, want nil", raw, err)
		}
	}

	invalid := []string{
		"http://127.0.0.1:9222/devtools/page/ABC",
		"ws://10.0.0.1:9222/devtools/page/ABC",
		"ws://127.0.0.1/devtools/page/ABC",
		"ws://127.0.0.1:9222/devtools/browser/ABC",
		"ws://user:pass@127.0.0.1:9222/devtools/page/ABC",
		"ws://:9222/devtools/page/ABC",
		"://bad",
	}
	for _, raw := range invalid {
		if err := ValidateURL(raw); err == nil {
			t.Errorf("ValidateURL(%q) = nil, want error", raw)
		}
	}
}

func TestTargetID(t *testing.T) {
	cases := map[string]string{
		"ws://127.0.0.1:9222/devtools/page/ABC123": "ABC123",
		"ws://localhost:9333/devtools/page/a-b_c":  "a-b_c",
		"ws://127.0.0.1:9222/devtools/browser/X":   "",
		"not a url":                                "",
	}
	for raw, want := range cases {
		if got := TargetID(raw); got != want {
			t.Fatalf("TargetID(%q) = %q, want %q", raw, got, want)
		}
	}
}
