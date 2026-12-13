package login

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadEventsSkipsBadLinesAndKeepsTheNewest(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".kc", "login.log")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	body := strings.Join([]string{
		`{"ts":"2026-01-01T00:00:00Z","event":"login.fill","site":"a.com","status":"ok"}`,
		`not json`,
		`{"ts":"2026-01-02T00:00:00Z","event":"login.fill","site":"b.com","status":"needs_user","reason":"captcha"}`,
		`{"ts":"2026-01-03T00:00:00Z","event":"login.fill","site":"c.com","status":"filled"}`,
	}, "\n")
	if err := os.WriteFile(path, []byte(body+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	events, err := ReadEvents(home, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("got %d events, want the last 2", len(events))
	}
	if events[1].Site != "c.com" {
		t.Fatalf("newest event is %q, want c.com", events[1].Site)
	}
}

func TestReadEventsWithoutALogIsNotAnError(t *testing.T) {
	events, err := ReadEvents(t.TempDir(), 10)
	if err != nil {
		t.Fatalf("missing log returned an error: %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("got %d events from a missing log", len(events))
	}
}

func TestClassifyNamesWhatHappened(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	ts := func(d time.Duration) string { return now.Add(-d).Format(time.RFC3339) }
	cases := []struct {
		name  string
		ev    *Event
		stale time.Duration
		want  string
	}{
		{"no event", nil, 0, StateNoHistory},
		{"signed in", &Event{TS: ts(time.Hour), Status: "ok"}, 168 * time.Hour, StateSignedIn},
		{"filled but unconfirmed", &Event{TS: ts(time.Hour), Status: "filled", Reason: ReasonUnconfirmed}, 168 * time.Hour, StateUnconfirmed},
		{"human needed", &Event{TS: ts(time.Hour), Status: "needs_user", Reason: ReasonCaptcha}, 168 * time.Hour, StateBlocked},
		{"signed out", &Event{TS: ts(time.Hour), Status: "signed_out"}, 168 * time.Hour, StateExpired},
		// `kc login status` records its own observation event.
		{"status observation", &Event{TS: ts(time.Hour), Event: "login.status", Status: "signed_in"}, 168 * time.Hour, StateSignedIn},
		{"status captcha", &Event{TS: ts(time.Hour), Event: "login.status", Status: "captcha"}, 168 * time.Hour, StateBlocked},
		{"rejected", &Event{TS: ts(time.Hour), Status: "rejected"}, 168 * time.Hour, StateRejected},
		// A session claim older than the window is stale, but an expired or
		// blocked run stays as recorded.
		{"old signed in", &Event{TS: ts(200 * time.Hour), Status: "ok"}, 168 * time.Hour, StateStale},
		{"old expired", &Event{TS: ts(200 * time.Hour), Status: "signed_out"}, 168 * time.Hour, StateExpired},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Classify(c.ev, now, c.stale); got != c.want {
				t.Fatalf("Classify = %q, want %q", got, c.want)
			}
		})
	}
}

func TestNeedsActionNamesTheHumanStepFirst(t *testing.T) {
	// A human-only step may end with "then run once more", but the action must
	// name the step so an agent does not retry into the same wall.
	cases := map[string]string{ReasonCaptcha: "CAPTCHA", ReasonPasskey: "passkey"}
	for reason, want := range cases {
		actions := NeedsAction(StateBlocked, reason)
		if len(actions) == 0 {
			t.Fatalf("%s produced no action", reason)
		}
		if !strings.Contains(actions[0], want) {
			t.Fatalf("%s action does not name %q: %q", reason, want, actions[0])
		}
	}
	if got := NeedsAction(StateBlocked, ReasonOTPLate); len(got) == 0 || !strings.Contains(got[0], "run once more") {
		t.Fatalf("otp_step_late should ask for one more run, got %v", got)
	}
	if got := NeedsAction(StateSignedIn, ""); len(got) != 0 {
		t.Fatalf("a signed-in row asked for action: %v", got)
	}
	// An observation (login.status/mfa_prompt) carries no reason. The action
	// must still read as a sentence and not end at a colon.
	if got := NeedsAction(StateBlocked, ""); len(got) == 0 || strings.HasSuffix(got[0], ":") {
		t.Fatalf("blocked without a reason produced %v", got)
	}
}

func TestEventAgeDoesNotInventAnAge(t *testing.T) {
	if _, ok := EventAge(&Event{}, time.Now()); ok {
		t.Fatal("an empty timestamp produced an age")
	}
	if _, ok := EventAge(&Event{TS: "yesterday"}, time.Now()); ok {
		t.Fatal("a malformed timestamp produced an age")
	}
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	d, ok := EventAge(&Event{TS: now.Add(-90 * time.Minute).Format(time.RFC3339)}, now)
	if !ok || d != 90*time.Minute {
		t.Fatalf("EventAge = %v/%v, want 90m/true", d, ok)
	}
}

func TestLastEventPrefersTheNewestMatch(t *testing.T) {
	events := []Event{
		{Site: "a.com#one", Status: "signed_out"},
		{Site: "a.com#one", Status: "ok"},
		{Site: "b.com", Status: "ok"},
	}
	got := LastEvent(events, "a.com#one")
	if got == nil || got.Status != "ok" {
		t.Fatalf("LastEvent = %+v, want the newest a.com#one event", got)
	}
	if LastEvent(events, "c.com") != nil {
		t.Fatal("LastEvent invented an event")
	}
}
