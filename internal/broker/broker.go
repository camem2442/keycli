// Package broker is the loopback HTTP surface behind `kc serve`.
//
// Contract: docs/contracts/derive-broker-v1.md. The broker answers one question
// ("what is the derived value for purpose P?") and never returns key material,
// never accepts caller-chosen key names or messages, and never falls back to a
// different purpose when the request is refused.
package broker

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/camem2442/keycli/internal/derive"
	"github.com/camem2442/keycli/internal/middleware/audit"
)

// Routes. Anything else is a 404: an unimplemented value-read endpoint must look
// absent rather than "off".
const (
	PathDerive   = "/v1/derive"
	PathPurposes = "/v1/purposes"
	PathHealth   = "/healthz"
)

// MaxBodyBytes caps the request body; a purpose name is the whole payload.
const MaxBodyBytes = 2048

// AgentName is what the broker records in the audit log.
const AgentName = "kc-serve"

// Server holds only what one serve run is allowed to do.
type Server struct {
	Token    string
	Purposes map[string]derive.Spec
	Getter   derive.Getter
	Audit    *audit.Writer
	Now      func() time.Time
	PID      int
}

type deriveRequest struct {
	Purpose string `json:"purpose"`
}

type deriveResponse struct {
	Purpose string `json:"purpose"`
	Hex     string `json:"hex"`
}

type errorResponse struct {
	Error string `json:"error"`
}

// Handler returns the broker's HTTP handler.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case PathHealth:
			s.handleHealth(w, r)
		case PathPurposes:
			s.handlePurposes(w, r)
		case PathDerive:
			s.handleDerive(w, r)
		default:
			writeError(w, http.StatusNotFound, "not_found")
		}
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.authorized(r) {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handlePurposes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.authorized(r) {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	names := make([]string, 0, len(s.Purposes))
	for name := range s.Purposes {
		names = append(names, name)
	}
	writeJSON(w, http.StatusOK, map[string][]string{"purposes": names})
}

func (s *Server) handleDerive(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.authorized(r) {
		s.record("-", "denied", "unauthorized")
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if !originAllowed(r) {
		s.record("-", "denied", "origin")
		writeError(w, http.StatusForbidden, "origin")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var req deriveRequest
	if err := dec.Decode(&req); err != nil {
		s.record("-", "error", "bad_request")
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	purpose := strings.ToLower(strings.TrimSpace(req.Purpose))
	if purpose == "" {
		s.record("-", "error", "bad_request")
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}

	spec, ok := s.Purposes[purpose]
	if !ok {
		s.record(purpose, "denied", "not_allowed")
		writeError(w, http.StatusForbidden, "not_allowed")
		return
	}

	hex, err := derive.Sum(r.Context(), s.Getter, spec)
	if err != nil {
		s.record(purpose, audit.OutcomeFor(err), reasonFor(err))
		switch {
		case errors.Is(err, derive.ErrKeyTooShort), errors.Is(err, derive.ErrKeyTooLong):
			writeError(w, http.StatusConflict, "key_rejected")
		default:
			writeError(w, http.StatusNotFound, "unavailable")
		}
		return
	}
	s.record(purpose, "ok", "")
	writeJSON(w, http.StatusOK, deriveResponse{Purpose: purpose, Hex: hex})
}

func (s *Server) authorized(r *http.Request) bool {
	if s.Token == "" {
		return false
	}
	got, ok := bearer(r.Header.Get("Authorization"))
	if !ok {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.Token)) == 1
}

// record writes one audit line. Values, tokens and material never appear.
func (s *Server) record(purpose, outcome, reason string) {
	if s.Audit == nil {
		return
	}
	pid := s.PID
	if pid == 0 {
		pid = os.Getpid()
	}
	ts := audit.NowTS()
	if s.Now != nil {
		ts = s.Now().UTC().Format(time.RFC3339Nano)
	}
	_ = s.Audit.Append(audit.Record{
		TS:      ts,
		Command: "serve.derive",
		Name:    purpose,
		Outcome: outcome,
		Reason:  reason,
		Agent:   AgentName,
		PID:     pid,
		CWD:     audit.CWD(),
	})
}

// reasonFor keeps resolver failures in the audit log without echoing values.
func reasonFor(err error) string {
	switch {
	case errors.Is(err, derive.ErrKeyTooShort):
		return "key_too_short"
	case errors.Is(err, derive.ErrKeyTooLong):
		return "key_too_long"
	case errors.Is(err, derive.ErrUnknownPurpose):
		return "not_allowed"
	case err == nil:
		return ""
	default:
		return "resolve_failed"
	}
}

func bearer(header string) (string, bool) {
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", false
	}
	return strings.TrimSpace(header[len(prefix):]), true
}

// originAllowed blocks DNS-rebinding style browser callers: a request that
// carries an Origin must come from a loopback page, and a request that carries
// none (a CLI) is accepted.
func originAllowed(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	host := u.Hostname()
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, errorResponse{Error: code})
}

// Serve runs srv on ln until ctx is done, then shuts it down.
func Serve(ctx context.Context, srv *http.Server, ln net.Listener) error {
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}
