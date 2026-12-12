package deliverycmd

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/camem2442/keycli/internal/githubissuer"
	"github.com/camem2442/keycli/internal/kcerrors"
)

const githubBindingSchema = "keycli.github-issuer-binding.v1"

type githubBinding struct {
	Schema string `json:"schema"`
	issuedReadTarget
	Ref string `json:"ref"`
}

func loadGitHubBinding(path string) (githubBinding, string, error) {
	var binding githubBinding
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 8192 {
		return binding, "", fmt.Errorf("%w: binding must be a readable regular JSON file within 8 KiB", kcerrors.ErrUsage)
	}
	f, err := os.Open(path)
	if err != nil {
		return binding, "", fmt.Errorf("%w: binding is unreadable", kcerrors.ErrUsage)
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 8193))
	if err != nil || len(raw) > 8192 || !decodeGitHubBinding(raw, &binding) {
		return binding, "", fmt.Errorf("%w: invalid binding JSON", kcerrors.ErrUsage)
	}
	if binding.Schema != githubBindingSchema || !binding.Scope.Valid() || binding.Ref != githubissuer.MainRef {
		return binding, "", fmt.Errorf("%w: binding must describe one private GitHub repository with read-only scope and main ref", kcerrors.ErrDenied)
	}
	if !binding.issuedReadTarget.valid() {
		return binding, "", fmt.Errorf("%w: binding requires App ID, installation ID, distinct issuer and caller UIDs, socket, boot digest and expected main SHA", kcerrors.ErrUsage)
	}
	return binding, fmt.Sprintf("%x", sha256.Sum256(raw)), nil
}

func decodeGitHubBinding(raw []byte, binding *githubBinding) bool {
	// The schema is flat. Reject duplicate names before decoding typed fields.
	keys := json.NewDecoder(bytes.NewReader(raw))
	start, err := keys.Token()
	if err != nil || start != json.Delim('{') {
		return false
	}
	seen := make(map[string]bool)
	for keys.More() {
		token, err := keys.Token()
		name, ok := token.(string)
		if err != nil || !ok || seen[name] || !asciiBindingKey(name) {
			return false
		}
		seen[name] = true
		if err := keys.Decode(new(json.RawMessage)); err != nil {
			return false
		}
	}
	values := json.NewDecoder(bytes.NewReader(raw))
	values.DisallowUnknownFields()
	return values.Decode(binding) == nil && values.Decode(new(json.RawMessage)) == io.EOF
}

func asciiBindingKey(s string) bool {
	for _, c := range s {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return s != ""
}

func (b githubBinding) matchesPreflight(p githubissuer.PreflightResult) bool {
	return p.AppID == b.AppID && p.InstallationID == b.InstallationID &&
		p.IssuerUID == b.IssuerUID && p.CallerUID == b.CallerUID &&
		p.Scope == b.Scope && p.Socket == b.Socket && p.BootSHA256 == b.BootSHA256
}
