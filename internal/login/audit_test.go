package login

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppendEventWritesNoValues(t *testing.T) {
	home := t.TempDir()
	if err := AppendEvent(home, Event{
		Event:      "login.fill",
		Site:       "github.com",
		Credential: "demo",
		Status:     string(StatusFilled),
	}); err != nil {
		t.Fatalf("AppendEvent: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(home, ".kc", "login.log"))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if strings.Contains(string(data), "synthetic-password") || strings.Contains(string(data), "123456") {
		t.Fatalf("audit carried a value: %s", data)
	}
	var ev Event
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(data))), &ev); err != nil {
		t.Fatalf("json: %v", err)
	}
	if ev.Site != "github.com" || ev.Status != string(StatusFilled) || ev.TS == "" {
		t.Fatalf("event = %+v", ev)
	}
	info, err := os.Stat(filepath.Join(home, ".kc", "login.log"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o", info.Mode().Perm())
	}
}
