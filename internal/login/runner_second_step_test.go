package login

import (
	"context"
	"errors"
	"testing"
	"time"
)

// The second-step paths below reuse the fake CDP page from runner_test.go.

func TestSecondStepHandsOffCrossOriginFrame(t *testing.T) {
	page := &fakePage{
		first: fields(true, true, false, false, false),
		afterSubmit: map[string]any{
			"user": true, "pass": false, "otp": false, "cross": true,
		},
	}
	res, err := Run(context.Background(), Options{
		Site:       Site{Host: "github.com", Credential: "demo"},
		CDPURL:     startFakePage(t, page),
		Username:   "octocat",
		Password:   []byte("synthetic-password"),
		WaitForOTP: true,
		OTPWait:    time.Second,
		OTP:        func(context.Context) (string, bool, error) { return "123456", true, nil },
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusNeedsUser || res.Reason != ReasonIframeCrossOrigin {
		t.Fatalf("result = %+v", res)
	}
}

func TestSecondStepOTPFailureIsFailed(t *testing.T) {
	page := &fakePage{
		first:       fields(true, true, false, false, false),
		afterSubmit: fields(false, false, true, false, false),
	}
	res, err := Run(context.Background(), Options{
		Site:       Site{Host: "github.com", Credential: "demo"},
		CDPURL:     startFakePage(t, page),
		Username:   "octocat",
		Password:   []byte("synthetic-password"),
		WaitForOTP: true,
		OTPWait:    time.Second,
		OTP: func(context.Context) (string, bool, error) {
			return "", false, errors.New("seed broken")
		},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusFailed || res.Reason != "otp_failed" {
		t.Fatalf("result = %+v", res)
	}
}

func TestSecondStepWaitsThenReportsStillOnForm(t *testing.T) {
	page := &fakePage{
		first:       fields(true, true, false, false, false),
		afterSubmit: fields(true, true, false, false, false),
	}
	res, err := Run(context.Background(), Options{
		Site:        Site{Host: "github.com", Credential: "demo"},
		CDPURL:      startFakePage(t, page),
		Username:    "octocat",
		Password:    []byte("synthetic-password"),
		WaitForOTP:  true,
		OTPWait:     40 * time.Millisecond,
		OutcomeWait: 40 * time.Millisecond,
		OTP:         func(context.Context) (string, bool, error) { return "123456", true, nil },
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusFilled || res.Reason != ReasonStillOnForm {
		t.Fatalf("result = %+v", res)
	}
}
