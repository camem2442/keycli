package passkey

import (
	"testing"

	"github.com/camem2442/keycli/internal/config"
)

func TestSetApprovalStoresExactOrigin(t *testing.T) {
	var cfg config.Config
	auto := true
	entry, err := SetApproval(&cfg, "github.com", "", "", &auto, false)
	if err != nil {
		t.Fatal(err)
	}
	if entry.Origin != "https://github.com" {
		t.Fatalf("origin = %q", entry.Origin)
	}
	if _, ok := Approval(cfg, "github.com"); !ok {
		t.Fatal("approval was not stored")
	}
}

func TestSetApprovalRejectsForeignOrigin(t *testing.T) {
	var cfg config.Config
	auto := true
	if _, err := SetApproval(&cfg, "github.com", "https://example.com", "", &auto, false); err == nil {
		t.Fatal("expected an error for a foreign origin")
	}
	if _, err := SetApproval(&cfg, "github.com", "https://github.com.evil.test", "", &auto, false); err == nil {
		t.Fatal("expected an error for a lookalike origin")
	}
}

func TestSetApprovalKeepsNoAuto(t *testing.T) {
	var cfg config.Config
	no := false
	entry, err := SetApproval(&cfg, "github.com", "", "", &no, false)
	if err != nil {
		t.Fatal(err)
	}
	if entry.AutoEnabled() {
		t.Fatal("auto=false was not preserved")
	}
}

func TestCheckOriginRequiresExactMatch(t *testing.T) {
	site := config.PasskeySite{Origin: "https://github.com"}
	if err := CheckOrigin("github.com", site, "https://github.com", false); err != nil {
		t.Fatalf("exact origin rejected: %v", err)
	}
	for _, origin := range []string{
		"https://www.github.com",
		"https://github.com:8443",
		"http://github.com",
		"",
	} {
		if err := CheckOrigin("github.com", site, origin, false); err == nil {
			t.Fatalf("origin %q was accepted", origin)
		}
	}
}

func TestRevoke(t *testing.T) {
	var cfg config.Config
	auto := true
	if _, err := SetApproval(&cfg, "github.com", "", "", &auto, false); err != nil {
		t.Fatal(err)
	}
	if !Revoke(&cfg, "github.com") {
		t.Fatal("revoke reported no change")
	}
	if Revoke(&cfg, "github.com") {
		t.Fatal("second revoke reported a change")
	}
}
