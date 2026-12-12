package config

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/camem2442/keycli/internal/statefile"
)

// BackendSpec configures one named backend instance.
type BackendSpec struct {
	Type          string `toml:"type"`
	Path          string `toml:"path"`
	ServicePrefix string `toml:"service_prefix"`
	Plugin        string `toml:"plugin"`  // external: short name → kc-backend-<plugin>
	Command       string `toml:"command"` // external: explicit path or binary name (plugins dir, then PATH)
	Timeout       string `toml:"timeout"` // external: e.g. "30s"
	Enabled       *bool  `toml:"enabled"` // external: default true when listed in config
}

// AuditSettings configures the audit middleware (JSONL at ~/.kc/audit.log by default).
type AuditSettings struct {
	Enabled  *bool  `toml:"enabled"`
	Required bool   `toml:"required"`
	Path     string `toml:"path"`
	MaxBytes int64  `toml:"max_bytes"`
}

// PolicyAgentSettings is a per-agent allowlist (globs allowed).
//
// Deny is evaluated before Allow, so a narrow exception list can sit under a
// broad allow (e.g. allow = ["*"], deny = ["github"]).
type PolicyAgentSettings struct {
	Allow []string `toml:"allow"`
	Deny  []string `toml:"deny"`
}

// PolicyPatternErrors lists malformed allow/deny globs and ambiguous aliases.
// The existing method name is retained for callers of the policy preflight.
//
// A bad pattern is not inert: path.Match fails on it, so a malformed deny rule
// would match nothing and the broad allow beneath it would silently apply.
// Reporting every entry (not just the first) is what `kc policy validate` needs.
func (c Config) PolicyPatternErrors() []string {
	out := c.AliasErrors()
	for agent, spec := range c.Policy.Agent {
		for _, list := range []struct {
			kind     string
			patterns []string
		}{
			{"allow", spec.Allow},
			{"deny", spec.Deny},
		} {
			for _, raw := range list.patterns {
				pattern := strings.TrimSpace(raw)
				if pattern == "" {
					out = append(out, fmt.Sprintf("policy.agent.%s.%s: empty pattern", agent, list.kind))
					continue
				}
				if _, err := path.Match(strings.ToLower(pattern), "probe"); err != nil {
					out = append(out, fmt.Sprintf("policy.agent.%s.%s: invalid glob %q: %v", agent, list.kind, raw, err))
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

// ValidatePolicyPatterns returns the first policy/alias preflight error, or nil.
func (c Config) ValidatePolicyPatterns() error {
	if errs := c.PolicyPatternErrors(); len(errs) > 0 {
		return errors.New(errs[0])
	}
	return nil
}

// PolicySettings groups agent allowlists.
type PolicySettings struct {
	Agent map[string]PolicyAgentSettings `toml:"agent"`
}

// GitHostSpec configures `kc git-credential` for one host.
//
// Secret is resolved through the normal resolver (so audit/policy apply).
// Username defaults to "git". When Command is set, the secret is exported to
// that command through the environment variables kc derives from the secret
// name (resolve.EnvNames) and the command's stdout becomes the password.
// kc itself never uses the network on this path; only a user-configured
// command may.
type GitHostSpec struct {
	Secret   string `toml:"secret"`
	Username string `toml:"username"`
	Command  string `toml:"command"`

	// Repository restricts a GitHub HTTPS credential to OWNER/REPOSITORY.
	Repository string `toml:"repository"`

	// Implicit marks the built-in github.com fallback that exists without a
	// [git."github.com"] section. Only explicit mappings are enforced: an
	// implicit mapping stays silent when its secret is missing.
	Implicit bool `toml:"-"`
}

// DeriveSpec is one owner-approved derivation purpose for the remote broker.
// The child command never chooses the key or the material: both come from this
// file, so a caller cannot turn the broker into a chosen-message HMAC oracle.
type DeriveSpec struct {
	Key      string `toml:"key"`
	Material string `toml:"material"`
}

// Config is ~/.config/kc/config.toml.
type Config struct {
	Order          []string               `toml:"order"`
	Middleware     []string               `toml:"middleware"`
	Audit          AuditSettings          `toml:"audit"`
	Policy         PolicySettings         `toml:"policy"`
	Backend        map[string]BackendSpec `toml:"backend"`
	Alias          map[string][]string    `toml:"alias"`
	Link           map[string]LinkTarget  `toml:"link"`
	Git            map[string]GitHostSpec `toml:"git"`
	Login          map[string]LoginSite   `toml:"login"`
	Passkey        map[string]PasskeySite `toml:"passkey"`
	Derive         map[string]DeriveSpec  `toml:"derive"`
	AllowTestHooks bool                   `toml:"allow_test_hooks"`
}

// Default returns sensible defaults when no file exists.
func Default(home string) Config {
	storePath := filepath.Join(home, ".kc", "store.age")
	return Config{
		Order: []string{"link", "env", "store"},
		Backend: map[string]BackendSpec{
			"link":  {Type: "link"},
			"env":   {Type: "env"},
			"store": {Type: "file", Path: storePath},
		},
		Alias: map[string][]string{
			"github":         {"gh", "GITHUB_TOKEN", "GH_TOKEN"},
			"cursor-api-key": {"cursor_api_key"},
		},
		// Git mappings are explicit only. GitHost still falls back to the
		// built-in github.com mapping so a fresh install keeps working, but
		// that fallback is never written to config and stays silent when the
		// github secret does not exist.
	}
}

// defaultGitHost is the host kc configures when the user does not say otherwise.
const defaultGitHost = "github.com"

func defaultGitSpec() GitHostSpec {
	return GitHostSpec{Secret: "github", Username: "git", Implicit: true}
}

// ConfigPath resolves the config file path (KC_CONFIG or ~/.config/kc/config.toml).
func ConfigPath(home string) string {
	if p := os.Getenv("KC_CONFIG"); p != "" {
		return expandHome(p, home)
	}
	return filepath.Join(home, ".config", "kc", "config.toml")
}

// Load reads config from path or returns defaults.
func Load(home string) (Config, string, error) {
	path := ConfigPath(home)
	c, err := loadPath(path, home)
	return c, path, err
}

// loadPath reads one explicit config path. It never takes the write lock:
// callers that read-modify-write must use Update.
func loadPath(path, home string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Default(home), nil
		}
		return Config{}, err
	}
	var c Config
	if _, err := toml.Decode(string(data), &c); err != nil {
		return Config{}, err
	}
	if len(c.Order) == 0 {
		def := Default(home)
		c.Order = def.Order
	}
	if c.Backend == nil {
		c.Backend = Default(home).Backend
	}
	if c.Alias == nil {
		c.Alias = map[string][]string{}
	}
	ensureBuiltinAliases(&c)
	if c.Link == nil {
		c.Link = map[string]LinkTarget{}
	}
	if c.Git == nil {
		c.Git = map[string]GitHostSpec{}
	}
	if c.Login == nil {
		c.Login = map[string]LoginSite{}
	}
	if c.Passkey == nil {
		c.Passkey = map[string]PasskeySite{}
	}
	if c.Derive == nil {
		c.Derive = map[string]DeriveSpec{}
	}
	if len(c.Derive) > 0 {
		normalized := make(map[string]DeriveSpec, len(c.Derive))
		for purpose, spec := range c.Derive {
			key := strings.ToLower(strings.TrimSpace(purpose))
			if key == "" {
				continue
			}
			spec.Key = strings.TrimSpace(spec.Key)
			normalized[key] = spec
		}
		c.Derive = normalized
	}
	if len(c.Passkey) > 0 {
		normalized := make(map[string]PasskeySite, len(c.Passkey))
		for host, site := range c.Passkey {
			key := strings.ToLower(strings.TrimSpace(host))
			if key != "" {
				normalized[key] = site
			}
		}
		c.Passkey = normalized
	}
	if len(c.Login) > 0 {
		normalized := make(map[string]LoginSite, len(c.Login))
		for host, site := range c.Login {
			key := strings.ToLower(strings.TrimSpace(host))
			if key != "" {
				normalized[key] = site
			}
		}
		c.Login = normalized
	}
	if c.Policy.Agent == nil {
		c.Policy.Agent = map[string]PolicyAgentSettings{}
	}
	if c.Audit.Path != "" {
		c.Audit.Path = expandHome(c.Audit.Path, home)
	}
	EnsureLinkBackend(&c)
	for name, spec := range c.Backend {
		if spec.Path != "" {
			spec.Path = expandHome(spec.Path, home)
			c.Backend[name] = spec
		}
	}
	return c, nil
}

// Save writes config to path (0600).
//
// config.toml is a human-owned trust input: a partial write can remove
// approvals or change which commands are executable. The write therefore goes
// through the atomic temp+fsync+rename path and takes the same sidecar lock
// used by other state writers. Save rewrites the caller's whole document;
// callers that need to merge with the current file must use Update.
func Save(path string, c Config) error {
	return statefile.WithLock(path, func() error {
		return saveUnlocked(path, c)
	})
}

// ErrNoChange tells Update that fn did not modify the config, so the file is
// not re-encoded. Without it a no-op command would rewrite the user's TOML and
// drop comments and fields the Go struct does not model.
var ErrNoChange = errors.New("config unchanged")

// Update loads the current config under the write lock, applies fn and writes
// the result atomically. Concurrent approvals of different sites therefore
// merge instead of overwriting each other's read-modify-write result.
//
// fn runs while the lock is held and must not call Load/Save/Update again.
// Returning ErrNoChange skips the write and returns the current config.
func Update(home string, fn func(*Config) error) (Config, error) {
	path := ConfigPath(home)
	var out Config
	err := statefile.WithLock(path, func() error {
		c, err := loadPath(path, home)
		if err != nil {
			return err
		}
		if err := fn(&c); err != nil {
			if errors.Is(err, ErrNoChange) {
				out = c
				return nil
			}
			return err
		}
		if err := saveUnlocked(path, c); err != nil {
			return err
		}
		out = c
		return nil
	})
	if err != nil {
		return Config{}, err
	}
	return out, nil
}

func saveUnlocked(path string, c Config) error {
	var buf strings.Builder
	if err := toml.NewEncoder(&buf).Encode(c); err != nil {
		return err
	}
	return statefile.WriteAtomicString(path, buf.String(), 0o600)
}

// EnsureLinkBackend adds the link backend to order when links exist.
func EnsureLinkBackend(c *Config) {
	if len(c.Link) == 0 {
		return
	}
	if c.Backend == nil {
		c.Backend = map[string]BackendSpec{}
	}
	if _, ok := c.Backend["link"]; !ok {
		c.Backend["link"] = BackendSpec{Type: "link"}
	}
	hasLink := false
	for _, name := range c.Order {
		if name == "link" {
			hasLink = true
			break
		}
	}
	if !hasLink {
		c.Order = append([]string{"link"}, c.Order...)
	}
}

// ensureBuiltinAliases adds built-in name mappings when the user has not defined them.
func ensureBuiltinAliases(c *Config) {
	if _, ok := c.Alias["cursor-api-key"]; !ok {
		c.Alias["cursor-api-key"] = []string{"cursor_api_key"}
	}
}

func expandHome(p, home string) string {
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, strings.TrimPrefix(p, "~/"))
	}
	if p == "~" {
		return home
	}
	return p
}
