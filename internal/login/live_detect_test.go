package login

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestLiveDetectFindsFields runs the real detect script in a browser that the
// caller prepared. A two-step login has only the identifier field on the first
// page, so either field is enough. It is skipped unless KC_CDP_SMOKE names a loopback page
// target, so CI never needs a browser.
//
//	KC_CDP_SMOKE=ws://127.0.0.1:9223/devtools/page/ID go test ./internal/login -run TestLiveDetect -v
func TestLiveDetectFindsFields(t *testing.T) {
	raw := os.Getenv("KC_CDP_SMOKE")
	if raw == "" {
		t.Skip("KC_CDP_SMOKE is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	client, err := dialCDP(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	fields, err := detect(ctx, client)
	if err != nil {
		t.Fatalf("detect failed: %v", err)
	}
	if !fields.User && !fields.Pass {
		t.Fatalf("login fields were not detected: %+v (page scripts may have thrown)", fields)
	}
	t.Logf("detected user=%t pass=%t otp=%t captcha=%t passkey=%t cross=%t",
		fields.User, fields.Pass, fields.OTP, fields.Captcha, fields.Passkey, fields.Cross)
}
