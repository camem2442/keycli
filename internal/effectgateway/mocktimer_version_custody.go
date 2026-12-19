package effectgateway

// Protected host custody loading for MockTimer Worker version originals.
// This binds an exact owner-only custody index to protected MockTimer build
// receipts and module manifests, then returns the in-memory original verifier.
// It performs no provider, credential or source-build I/O and opens no operating
// path.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/camem2442/keycli/internal/hostbridge"
	"github.com/camem2442/keycli/internal/target/cloudflare"
)

const (
	maxMockTimerCustodyConfig   = 64 << 10
	maxMockTimerReceiptBytes    = 1 << 20
	maxMockTimerConfigBytes     = 256 << 10
	maxMockTimerModuleManifest  = 256 << 10
	maxMockTimerCustodyOriginal = 16
	maxMockTimerCustodyPath     = 4096
	maxMockTimerModules         = 128
)

var (
	errMockTimerVersionCustody = errors.New("MockTimer original custody unavailable or invalid")
	// ErrMockTimerR4CustodyUnsupported fails closed when a custody index names
	// the reviewed R4 rehearsal target. Its preview build receipt has no
	// configSha256/Production kind and original-160 assets are injected after
	// the receipt, so Production receipt assumptions cannot be reused.
	ErrMockTimerR4CustodyUnsupported = errors.New("MockTimer R4 rehearsal original custody unsupported: preview build receipt and post-receipt original-160 injection are not covered by the Production custody contract")
	mockTimerReceiptRevision         = regexp.MustCompile(`^[a-f0-9]{40}$`)
	mockTimerReceiptDigest           = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// LoadOriginalMockTimerVersionVerifier reads a protected host-owned custody
// index. Each entry binds the exact bytes of one owner-only MockTimer
// production build receipt, one owner-only deployment config and one owner-only
// Worker module manifest. The receipt files inventory digest is recomputed from
// the protected receipt, the protected config must hash to the indexed digest,
// and its path-normalized deployment digest must also equal the receipt's
// configSha256 before the verifier is used. The artifact/config digests and
// tag/message pair come only from that receipt. The returned verifier is
// explicitly bound to the pinned Production target; an R4 rehearsal custody
// index fails closed with ErrMockTimerR4CustodyUnsupported because its preview
// receipt has no configSha256 and original-160 assets are injected after the
// receipt. Any missing, unsafe, inconsistent or duplicate input fails closed
// before a verifier is returned.
func LoadOriginalMockTimerVersionVerifier(path string) (MockTimerVersionEvidenceVerifier, error) {
	rawConfig, err := ReadPrivateFile(path, maxMockTimerCustodyConfig)
	if err != nil {
		return nil, errMockTimerVersionCustody
	}
	var version int
	var entries []json.RawMessage
	if !utf8.Valid(rawConfig) || !decodeAuthorityObject(rawConfig, map[string]any{
		"v": &version, "originals": &entries,
	}, nil) || version != 1 || len(entries) == 0 || len(entries) > maxMockTimerCustodyOriginal {
		return nil, errMockTimerVersionCustody
	}
	originals := make([]MockTimerVersionOriginal, 0, len(entries))
	for _, raw := range entries {
		original, err := loadMockTimerVersionOriginalCustody(raw)
		if err != nil {
			if errors.Is(err, ErrMockTimerR4CustodyUnsupported) {
				return nil, ErrMockTimerR4CustodyUnsupported
			}
			return nil, errMockTimerVersionCustody
		}
		originals = append(originals, original)
	}
	verifier, err := NewOriginalMockTimerVersionVerifier(originals)
	if err != nil {
		return nil, errMockTimerVersionCustody
	}
	return verifier, nil
}

func loadMockTimerVersionOriginalCustody(raw json.RawMessage) (MockTimerVersionOriginal, error) {
	var result MockTimerVersionOriginal
	var receiptFile, receiptSHA256, configFile, configSHA256, configRoot string
	var manifestFile, manifestSHA256 string
	if !decodeAuthorityObject(raw, map[string]any{
		"receipt_file": &receiptFile, "receipt_sha256": &receiptSHA256,
		"config_file": &configFile, "config_sha256": &configSHA256, "config_root": &configRoot,
		"module_manifest_file": &manifestFile, "module_manifest_sha256": &manifestSHA256,
	}, nil) || !validMockTimerCustodyPath(receiptFile) || !validMockTimerCustodyPath(configFile) ||
		!validMockTimerCustodyPath(manifestFile) || !validMockTimerCustodyRoot(configRoot) ||
		receiptFile == configFile || receiptFile == manifestFile || configFile == manifestFile ||
		!mockTimerReceiptDigest.MatchString(receiptSHA256) ||
		!mockTimerReceiptDigest.MatchString(configSHA256) ||
		!mockTimerReceiptDigest.MatchString(manifestSHA256) {
		return result, errMockTimerVersionCustody
	}

	receiptRaw, err := ReadPrivateFile(receiptFile, maxMockTimerReceiptBytes)
	if err != nil || sha256Hex(receiptRaw) != receiptSHA256 {
		return result, errMockTimerVersionCustody
	}
	configRaw, err := ReadPrivateFile(configFile, maxMockTimerConfigBytes)
	if err != nil || sha256Hex(configRaw) != configSHA256 {
		return result, errMockTimerVersionCustody
	}
	normalizedConfigSHA256, configTree, err := mockTimerDeployConfigDigest(configRaw, configRoot)
	if err != nil {
		return result, errMockTimerVersionCustody
	}
	identity, err := mockTimerProductionConfigIdentity(configTree)
	if err != nil {
		return result, errMockTimerVersionCustody
	}
	target, knownTarget := hostbridge.ResolveMockTimerTarget(identity.AccountID, identity.WorkerName)
	if !knownTarget {
		return result, errMockTimerVersionCustody
	}
	if target == hostbridge.MockTimerR4RehearsalTarget {
		return result, ErrMockTimerR4CustodyUnsupported
	}
	if target != hostbridge.MockTimerProductionTarget || identity.Environment != "production" {
		return result, errMockTimerVersionCustody
	}
	original, receiptBinding, err := originalMockTimerVersionFromReceipt(receiptRaw)
	if err != nil || normalizedConfigSHA256 != original.ConfigSHA256 {
		return result, errMockTimerVersionCustody
	}
	original.Target = target
	manifestRaw, err := ReadPrivateFile(manifestFile, maxMockTimerModuleManifest)
	if err != nil || sha256Hex(manifestRaw) != manifestSHA256 {
		return result, errMockTimerVersionCustody
	}
	mainModule, modules, err := decodeMockTimerModuleManifest(manifestRaw, mockTimerModuleManifestBinding{
		Target: target, SourceRevision: receiptBinding.SourceRevision, ReceiptSHA256: receiptSHA256,
		ProfileSHA256: receiptBinding.ProfileSHA256, ConfigSHA256: original.ConfigSHA256,
		ArtifactsSHA256: original.ArtifactsSHA256,
	})
	if err != nil {
		return result, errMockTimerVersionCustody
	}
	original.MainModule, original.Modules = mainModule, modules
	return original, nil
}

func validMockTimerCustodyPath(path string) bool {
	return path != "" && len(path) <= maxMockTimerCustodyPath && filepath.IsAbs(path) &&
		filepath.Clean(path) == path && !strings.ContainsRune(path, 0)
}

func validMockTimerCustodyRoot(path string) bool {
	// The root is only a lexical base for path normalization; the normalized
	// config digest binds it. Do not require the original checkout to exist.
	return validMockTimerCustodyPath(path) && path != "/" && !strings.ContainsRune(path, '\\')
}

func sha256Hex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

type mockTimerReceiptBinding struct {
	SourceRevision, ProfileSHA256 string
}

func originalMockTimerVersionFromReceipt(raw []byte) (MockTimerVersionOriginal, mockTimerReceiptBinding, error) {
	var result MockTimerVersionOriginal
	var binding mockTimerReceiptBinding
	var kind, revision, fingerprint, artifacts, config string
	var sourceDirty *bool
	var filesRaw, sourceDateEpoch, priorRetention json.RawMessage
	var profileSHA256, recoveryEntry, priorRetentionSHA256, buildEnvironment string
	var preservedRecoveryEntries []string
	if len(raw) == 0 || !utf8.Valid(raw) || !decodeAuthorityObject(raw, map[string]any{
		"kind": &kind, "sourceRevision": &revision, "sourceFingerprint": &fingerprint,
		"sourceDirty": &sourceDirty, "artifactsSha256": &artifacts, "configSha256": &config,
		"files": &filesRaw,
	}, map[string]any{
		"sourceDateEpoch": &sourceDateEpoch, "profileSha256": &profileSHA256,
		"recoveryEntry": &recoveryEntry, "preservedRecoveryEntries": &preservedRecoveryEntries,
		"priorReleaseRetention": &priorRetention, "priorReleaseRetentionSha256": &priorRetentionSHA256,
		"buildEnvironment": &buildEnvironment,
	}) || kind != "members-production-build-v1" || sourceDirty == nil || *sourceDirty ||
		!mockTimerReceiptRevision.MatchString(revision) || !mockTimerReceiptDigest.MatchString(fingerprint) ||
		!mockTimerReceiptDigest.MatchString(artifacts) || !mockTimerReceiptDigest.MatchString(config) ||
		!mockTimerReceiptDigest.MatchString(profileSHA256) ||
		verifyMockTimerReceiptFiles(filesRaw, artifacts) != nil {
		return result, binding, errMockTimerVersionCustody
	}
	return MockTimerVersionOriginal{
		Tag: revision[:12], Message: fingerprint[:12] + " artifacts:" + artifacts[:12],
		ArtifactsSHA256: artifacts, ConfigSHA256: config,
	}, mockTimerReceiptBinding{SourceRevision: revision, ProfileSHA256: profileSHA256}, nil
}

// verifyMockTimerReceiptFiles reproduces MockTimer's compact
// JSON.stringify(receipt.files) digest while preserving the key order stored in
// the protected receipt. Keys are restricted to unescaped printable ASCII so
// the Go projection and JavaScript serialization cannot diverge.
func verifyMockTimerReceiptFiles(raw []byte, expected string) error {
	if len(raw) == 0 {
		return errMockTimerVersionCustody
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return errMockTimerVersionCustody
	}
	hash := sha256.New()
	_, _ = hash.Write([]byte("{"))
	seen := make(map[string]bool)
	first := true
	for decoder.More() {
		token, err := decoder.Token()
		key, ok := token.(string)
		if err != nil || !ok || seen[key] || !validMockTimerReceiptFilePath(key) {
			return errMockTimerVersionCustody
		}
		seen[key] = true
		var value string
		var rawValue json.RawMessage
		if decoder.Decode(&rawValue) != nil || bytes.Equal(rawValue, []byte("null")) ||
			json.Unmarshal(rawValue, &value) != nil || !mockTimerReceiptDigest.MatchString(value) {
			return errMockTimerVersionCustody
		}
		if !first {
			_, _ = hash.Write([]byte(","))
		}
		first = false
		_, _ = hash.Write([]byte(`"` + key + `":"` + value + `"`))
	}
	end, err := decoder.Token()
	if err != nil || end != json.Delim('}') || len(seen) == 0 {
		return errMockTimerVersionCustody
	}
	if _, err := decoder.Token(); err != io.EOF {
		return errMockTimerVersionCustody
	}
	_, _ = hash.Write([]byte("}"))
	if hex.EncodeToString(hash.Sum(nil)) != expected {
		return errMockTimerVersionCustody
	}
	return nil
}

func validMockTimerReceiptFilePath(name string) bool {
	if name == "" || len(name) > maxMockTimerCustodyPath || strings.HasPrefix(name, "/") ||
		strings.ContainsRune(name, '\\') {
		return false
	}
	for i := 0; i < len(name); i++ {
		if name[i] < 0x20 || name[i] > 0x7e || name[i] == '"' || name[i] == '\\' {
			return false
		}
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

type mockTimerModuleManifestBinding struct {
	Target                                                                      hostbridge.MockTimerTarget
	SourceRevision, ReceiptSHA256, ProfileSHA256, ConfigSHA256, ArtifactsSHA256 string
}

func decodeMockTimerModuleManifest(raw []byte, binding mockTimerModuleManifestBinding) (string, []cloudflare.WorkerModuleEvidence, error) {
	var version int
	var accountID, workerName, sourceRevision, receiptSHA256 string
	var profileSHA256, configSHA256, artifactsSHA256, mainModule string
	var entries []json.RawMessage
	if len(raw) == 0 || !utf8.Valid(raw) || !decodeAuthorityObject(raw, map[string]any{
		"v": &version, "account_id": &accountID, "worker_name": &workerName,
		"source_revision": &sourceRevision, "build_receipt_sha256": &receiptSHA256,
		"profile_sha256": &profileSHA256, "config_sha256": &configSHA256,
		"artifacts_sha256": &artifactsSHA256, "main_module": &mainModule, "modules": &entries,
	}, nil) || version != 1 || len(entries) == 0 || len(entries) > maxMockTimerModules ||
		accountID != binding.Target.AccountID || workerName != binding.Target.WorkerName ||
		sourceRevision != binding.SourceRevision || receiptSHA256 != binding.ReceiptSHA256 ||
		profileSHA256 != binding.ProfileSHA256 || configSHA256 != binding.ConfigSHA256 ||
		artifactsSHA256 != binding.ArtifactsSHA256 {
		return "", nil, errMockTimerVersionCustody
	}
	modules := make([]cloudflare.WorkerModuleEvidence, 0, len(entries))
	for _, entry := range entries {
		var name, contentType, digest string
		var size int
		if !decodeAuthorityObject(entry, map[string]any{
			"name": &name, "content_type": &contentType, "size": &size, "sha256": &digest,
		}, nil) {
			return "", nil, errMockTimerVersionCustody
		}
		modules = append(modules, cloudflare.WorkerModuleEvidence{
			Name: name, ContentType: contentType, Size: size, SHA256: digest,
		})
	}
	if cloudflare.ValidateOriginalWorkerModules(mainModule, modules) != nil {
		return "", nil, errMockTimerVersionCustody
	}
	return mainModule, modules, nil
}
