package login

import (
	"encoding/json"
	"path/filepath"
	"time"

	"github.com/camem2442/keycli/internal/logfile"
)

// Event is one login-broker audit record. It deliberately has no field for a
// password, OTP seed or code: the audit path must never carry values.
type Event struct {
	TS         string `json:"ts"`
	Event      string `json:"event"`
	Site       string `json:"site,omitempty"`
	Credential string `json:"credential,omitempty"`
	Status     string `json:"status,omitempty"`
	Reason     string `json:"reason,omitempty"`
	Agent      string `json:"agent,omitempty"`
	PID        int    `json:"pid,omitempty"`
}

// AppendEvent appends one JSON line to ~/.kc/login.log (0600).
func AppendEvent(home string, ev Event) error {
	if ev.TS == "" {
		ev.TS = time.Now().UTC().Format(time.RFC3339)
	}
	line, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	return logfile.AppendLine(filepath.Join(home, ".kc", "login.log"), line, logfile.DefaultMaxBytes, 0o600)
}
