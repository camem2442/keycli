package passkey

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Event is one passkey audit record.
//
// It deliberately has no field for a private key, signature or user handle:
// the audit path must never carry values.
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

// AppendEvent appends one JSON line to ~/.kc/passkey.log (0600).
func AppendEvent(home string, ev Event) error {
	if ev.TS == "" {
		ev.TS = time.Now().UTC().Format(time.RFC3339)
	}
	dir := filepath.Join(home, ".kc")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, "passkey.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	return enc.Encode(ev)
}
