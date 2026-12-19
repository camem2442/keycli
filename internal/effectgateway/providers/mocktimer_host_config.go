package providers

import (
	"crypto/subtle"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/camem2442/keycli/internal/effectgateway"
	"github.com/camem2442/keycli/internal/hostbridge"
	"github.com/camem2442/keycli/internal/target/cloudflare"
)

// Protected MockTimer version host configuration. This is the installed
// owner-host binding for the product port: it loads distinct read/write
// provider credentials, the protected original custody index and the pinned
// Wrangler executable/config from owner-only files. No environment from the
// gateway process is inherited and no credential or path is logged.
var (
	errMockTimerHostConfig = errors.New("invalid or unsafe MockTimer host configuration")
	mockTimerHostDigest    = regexp.MustCompile(`^[a-f0-9]{64}$`)
	// Non-secret values only. CLOUDFLARE_API_TOKEN and CLOUDFLARE_ACCOUNT_ID
	// are supplied from the separate write token file and the reviewed plan
	// target, never from host config env entries.
	mockTimerHostEnvKeys = map[string]bool{
		"PATH": true, "HOME": true, "TMPDIR": true, "XDG_CONFIG_HOME": true,
		"CI": true, "NODE_EXTRA_CA_CERTS": true, "SSL_CERT_FILE": true,
	}
)

func validMockTimerHostPath(path string) bool {
	return path != "" && len(path) <= 4096 && filepath.IsAbs(path) &&
		filepath.Clean(path) == path && path != "/" && !strings.ContainsRune(path, 0)
}

// LoadMockTimerVersionPortFactory reads one protected owner-only host
// configuration and returns the host-owned pinned port factory for
// LoadProduct(..., WithMockTimerVersionPort(factory)). Missing or unsafe pins,
// custody, credentials or target files fail closed before a port is built.
func LoadMockTimerVersionPortFactory(path string) (MockTimerVersionPortFactory, error) {
	var version int
	var readTokenFile, writeTokenFile, custodyFile string
	var wranglerPath, wranglerSHA256, configPath, workDirectory string
	var env []string
	if err := effectgateway.ReadPrivateConfig(path, map[string]any{
		"v": &version, "read_token_file": &readTokenFile, "write_token_file": &writeTokenFile,
		"original_custody_file": &custodyFile, "wrangler_path": &wranglerPath,
		"wrangler_sha256": &wranglerSHA256, "config_path": &configPath,
		"work_directory": &workDirectory, "env": &env,
	}); err != nil || version != 1 || env == nil || !mockTimerHostDigest.MatchString(wranglerSHA256) {
		return nil, errMockTimerHostConfig
	}
	for _, value := range []string{readTokenFile, writeTokenFile, custodyFile, wranglerPath, configPath, workDirectory} {
		if !validMockTimerHostPath(value) {
			return nil, errMockTimerHostConfig
		}
	}
	seenEnv := make(map[string]bool, len(env))
	for _, item := range env {
		key, value, ok := strings.Cut(item, "=")
		if !ok || !mockTimerHostEnvKeys[key] || seenEnv[key] ||
			strings.IndexByte(value, 0) >= 0 || strings.ContainsAny(value, "\r\n") {
			return nil, errMockTimerHostConfig
		}
		seenEnv[key] = true
	}
	for _, pinned := range []struct{ path, kind string }{
		{wranglerPath, "file"}, {configPath, "file"}, {workDirectory, "dir"},
	} {
		info, err := os.Lstat(pinned.path)
		if err != nil {
			return nil, errMockTimerHostConfig
		}
		if pinned.kind == "file" && (!info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0) {
			return nil, errMockTimerHostConfig
		}
		if pinned.kind == "dir" && (!info.IsDir() || info.Mode()&os.ModeSymlink != 0) {
			return nil, errMockTimerHostConfig
		}
	}
	readToken, err := loadBearer(readTokenFile)
	if err != nil {
		return nil, errMockTimerHostConfig
	}
	writeToken, err := loadBearer(writeTokenFile)
	if err != nil || subtle.ConstantTimeCompare([]byte(readToken), []byte(writeToken)) == 1 {
		return nil, errMockTimerHostConfig
	}
	verifier, err := effectgateway.LoadOriginalMockTimerVersionVerifier(custodyFile)
	if err != nil {
		return nil, errMockTimerHostConfig
	}
	configuredEnv := append([]string(nil), env...)
	factory := func(plan []byte) (effectgateway.MockTimerVersionPort, error) {
		review, err := hostbridge.ReviewMockTimerVersionPlan(plan, hostbridge.MockTimerUpload)
		if err != nil {
			return nil, errProductConfig
		}
		observer, err := cloudflare.NewVersionRESTObserver(readToken)
		if err != nil {
			return nil, errProductConfig
		}
		portEnv := append([]string(nil), configuredEnv...)
		portEnv = append(portEnv,
			"CLOUDFLARE_ACCOUNT_ID="+review.Target.AccountID,
			"CLOUDFLARE_API_TOKEN="+writeToken,
		)
		port, err := effectgateway.NewCloudflareMockTimerVersionPort(plan, effectgateway.MockTimerVersionPortOptions{
			Read: observer, Verify: verifier, WranglerPath: wranglerPath,
			ConfigPath: configPath, WorkDirectory: workDirectory,
			Env: portEnv, WranglerSHA256: wranglerSHA256,
		})
		if err != nil {
			return nil, errProductConfig
		}
		return port, nil
	}
	return factory, nil
}
