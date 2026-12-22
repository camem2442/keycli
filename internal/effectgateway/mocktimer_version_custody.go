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
	// Pinned R4 rehearsal original-160 injection contract shared with MockTimer.
	mockTimerPreviewOriginalPrefix = "/__r4-original-160"
	mockTimerPreviewOriginalFiles  = 71
	mockTimerPreviewOriginalBytes  = 2853286
)

var (
	errMockTimerVersionCustody = errors.New("MockTimer original custody unavailable or invalid")
	mockTimerReceiptRevision   = regexp.MustCompile(`^[a-f0-9]{40}$`)
	mockTimerReceiptDigest     = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// LoadOriginalMockTimerVersionVerifier reads a protected host-owned custody
// index. Each entry binds the exact bytes of one owner-only MockTimer build
// receipt, one owner-only deployment config and one owner-only Worker module
// manifest. Production entries bind a clean members-production-build-v1 receipt
// whose configSha256 must equal the normalized protected config digest. R4
// rehearsal entries additionally bind a final members-preview-custody-v1
// receipt (custody_file/custody_sha256) that extends the clean
// members-preview-build-v1 candidate receipt with the path-normalized config
// digest, raw config/build-receipt hashes, final post-injection dist inventory
// and pinned original-160 prefix/list hash. The artifact/config digests and
// tag/message pair come only from those protected receipts. The returned
// verifier is explicitly bound to the pinned target; any missing, unsafe,
// inconsistent or duplicate input fails closed before a verifier is returned.
// loadedMockTimerOriginal is the in-package projection of one validated
// original custody entry. It is used by the in-process writer to re-verify the
// protected deployment config and receipt inventory bytes; it is never exposed
// outside the trusted host.
type loadedMockTimerOriginal struct {
	Original      MockTimerVersionOriginal
	Config        *mockTimerConfigValue
	ConfigRaw     []byte
	Files         map[string]string
	ReceiptSHA256 string
	ProfileSHA256 string
}

func loadMockTimerVersionCustody(path string) ([]loadedMockTimerOriginal, error) {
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
	originals := make([]loadedMockTimerOriginal, 0, len(entries))
	for _, raw := range entries {
		original, err := loadMockTimerVersionOriginalCustody(raw)
		if err != nil {
			return nil, errMockTimerVersionCustody
		}
		originals = append(originals, original)
	}
	return originals, nil
}

func LoadOriginalMockTimerVersionVerifier(path string) (MockTimerVersionEvidenceVerifier, error) {
	loaded, err := loadMockTimerVersionCustody(path)
	if err != nil {
		return nil, errMockTimerVersionCustody
	}
	originals := make([]MockTimerVersionOriginal, 0, len(loaded))
	for _, item := range loaded {
		originals = append(originals, item.Original)
	}
	verifier, err := NewOriginalMockTimerVersionVerifier(originals)
	if err != nil {
		return nil, errMockTimerVersionCustody
	}
	return verifier, nil
}

func loadMockTimerVersionOriginalCustody(raw json.RawMessage) (loadedMockTimerOriginal, error) {
	var result loadedMockTimerOriginal
	var receiptFile, receiptSHA256, configFile, configSHA256, configRoot string
	var manifestFile, manifestSHA256 string
	var custodyFile, custodySHA256 *string
	if !decodeAuthorityObject(raw, map[string]any{
		"receipt_file": &receiptFile, "receipt_sha256": &receiptSHA256,
		"config_file": &configFile, "config_sha256": &configSHA256, "config_root": &configRoot,
		"module_manifest_file": &manifestFile, "module_manifest_sha256": &manifestSHA256,
	}, map[string]any{
		"custody_file": &custodyFile, "custody_sha256": &custodySHA256,
	}) || !validMockTimerCustodyPath(receiptFile) || !validMockTimerCustodyPath(configFile) ||
		!validMockTimerCustodyPath(manifestFile) || !validMockTimerCustodyRoot(configRoot) ||
		receiptFile == configFile || receiptFile == manifestFile || configFile == manifestFile ||
		!mockTimerReceiptDigest.MatchString(receiptSHA256) ||
		!mockTimerReceiptDigest.MatchString(configSHA256) ||
		!mockTimerReceiptDigest.MatchString(manifestSHA256) ||
		(custodyFile == nil) != (custodySHA256 == nil) {
		return result, errMockTimerVersionCustody
	}
	if custodyFile != nil && (!validMockTimerCustodyPath(*custodyFile) || !mockTimerReceiptDigest.MatchString(*custodySHA256) ||
		*custodyFile == receiptFile || *custodyFile == configFile || *custodyFile == manifestFile) {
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
	var original MockTimerVersionOriginal
	var receiptBinding mockTimerReceiptBinding
	var files map[string]string
	switch target {
	case hostbridge.MockTimerProductionTarget:
		if custodyFile != nil || identity.Environment != "production" {
			return result, errMockTimerVersionCustody
		}
		original, receiptBinding, files, err = originalMockTimerVersionFromReceipt(receiptRaw)
		if err != nil || normalizedConfigSHA256 != original.ConfigSHA256 {
			return result, errMockTimerVersionCustody
		}
	case hostbridge.MockTimerR4RehearsalTarget:
		if custodyFile == nil || identity.Environment != "preview" {
			return result, errMockTimerVersionCustody
		}
		custodyRaw, err := ReadPrivateFile(*custodyFile, maxMockTimerReceiptBytes)
		if err != nil || sha256Hex(custodyRaw) != *custodySHA256 {
			return result, errMockTimerVersionCustody
		}
		original, receiptBinding, err = originalMockTimerR4VersionFromCustody(custodyRaw, receiptRaw, configRaw, normalizedConfigSHA256)
		if err != nil {
			return result, errMockTimerVersionCustody
		}
	default:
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
	return loadedMockTimerOriginal{
		Original: original, Config: configTree, ConfigRaw: bytes.Clone(configRaw),
		Files: files, ReceiptSHA256: receiptSHA256, ProfileSHA256: receiptBinding.ProfileSHA256,
	}, nil
}

// originalMockTimerR4VersionFromCustody binds the immutable preview candidate
// receipt and protected deployment config to the final post-injection custody
// receipt. It derives artifact/config digests, the final dist inventory digest
// and the pinned original-160 prefix/list hash only from those protected bytes.
func originalMockTimerR4VersionFromCustody(custodyRaw, receiptRaw, configRaw []byte, normalizedConfigSHA256 string) (MockTimerVersionOriginal, mockTimerReceiptBinding, error) {
	var result MockTimerVersionOriginal
	var binding mockTimerReceiptBinding
	var previewKind, previewRevision, previewFingerprint, previewProfileSHA256, previewConfigSHA256, previewArtifactsSHA256 string
	var previewDirty *bool
	var previewFilesRaw, previewSourceDateEpoch, previewBuildEnvironment, previewRecoveryEntry json.RawMessage
	if len(receiptRaw) == 0 || !utf8.Valid(receiptRaw) || !decodeAuthorityObject(receiptRaw, map[string]any{
		"kind": &previewKind, "sourceRevision": &previewRevision, "sourceFingerprint": &previewFingerprint,
		"sourceDirty": &previewDirty, "profileSha256": &previewProfileSHA256,
		"configSha256": &previewConfigSHA256, "artifactsSha256": &previewArtifactsSHA256,
		"files": &previewFilesRaw,
	}, map[string]any{
		"sourceDateEpoch": &previewSourceDateEpoch, "buildEnvironment": &previewBuildEnvironment,
		"recoveryEntry": &previewRecoveryEntry,
	}) || previewKind != "members-preview-build-v1" || previewDirty == nil || *previewDirty ||
		!mockTimerReceiptRevision.MatchString(previewRevision) || !mockTimerReceiptDigest.MatchString(previewFingerprint) ||
		!mockTimerReceiptDigest.MatchString(previewProfileSHA256) || !mockTimerReceiptDigest.MatchString(previewConfigSHA256) ||
		!mockTimerReceiptDigest.MatchString(previewArtifactsSHA256) ||
		verifyMockTimerReceiptFiles(previewFilesRaw, previewArtifactsSHA256) != nil {
		return result, binding, errMockTimerVersionCustody
	}
	var kind, revision, fingerprint, profileSHA256, configSHA256, wranglerConfigSHA256, buildReceiptSHA256, artifactsSHA256 string
	var dirty *bool
	var filesRaw, originalRaw json.RawMessage
	if len(custodyRaw) == 0 || !utf8.Valid(custodyRaw) || !decodeAuthorityObject(custodyRaw, map[string]any{
		"kind": &kind, "sourceRevision": &revision, "sourceDirty": &dirty,
		"sourceFingerprint": &fingerprint, "profileSha256": &profileSHA256,
		"configSha256": &configSHA256, "wranglerConfigSha256": &wranglerConfigSHA256,
		"buildReceiptSha256": &buildReceiptSHA256, "artifactsSha256": &artifactsSHA256,
		"files": &filesRaw, "original": &originalRaw,
	}, nil) || kind != "members-preview-custody-v1" || dirty == nil || *dirty ||
		!mockTimerReceiptRevision.MatchString(revision) || !mockTimerReceiptDigest.MatchString(fingerprint) ||
		!mockTimerReceiptDigest.MatchString(profileSHA256) || !mockTimerReceiptDigest.MatchString(configSHA256) ||
		!mockTimerReceiptDigest.MatchString(wranglerConfigSHA256) || !mockTimerReceiptDigest.MatchString(buildReceiptSHA256) ||
		!mockTimerReceiptDigest.MatchString(artifactsSHA256) ||
		verifyMockTimerReceiptFiles(filesRaw, artifactsSHA256) != nil {
		return result, binding, errMockTimerVersionCustody
	}
	var schema, prefix, listSHA256 string
	var originalFiles, originalBytes int
	if !decodeAuthorityObject(originalRaw, map[string]any{
		"schema": &schema, "prefix": &prefix, "files": &originalFiles, "bytes": &originalBytes,
		"listSha256": &listSHA256,
	}, nil) || schema != "r4-original-160-injection/v1" || prefix != mockTimerPreviewOriginalPrefix ||
		originalFiles != mockTimerPreviewOriginalFiles || originalBytes != mockTimerPreviewOriginalBytes ||
		!mockTimerReceiptDigest.MatchString(listSHA256) {
		return result, binding, errMockTimerVersionCustody
	}
	if revision != previewRevision || fingerprint != previewFingerprint ||
		profileSHA256 != previewProfileSHA256 || configSHA256 != previewConfigSHA256 ||
		configSHA256 != normalizedConfigSHA256 ||
		wranglerConfigSHA256 != sha256Hex(configRaw) ||
		buildReceiptSHA256 != sha256Hex(receiptRaw) {
		return result, binding, errMockTimerVersionCustody
	}
	return MockTimerVersionOriginal{
		Tag: revision[:12], Message: fingerprint[:12] + " artifacts:" + artifactsSHA256[:12],
		ArtifactsSHA256: artifactsSHA256, ConfigSHA256: configSHA256,
	}, mockTimerReceiptBinding{SourceRevision: revision, ProfileSHA256: profileSHA256}, nil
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

func originalMockTimerVersionFromReceipt(raw []byte) (MockTimerVersionOriginal, mockTimerReceiptBinding, map[string]string, error) {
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
		!mockTimerReceiptDigest.MatchString(profileSHA256) {
		return result, binding, nil, errMockTimerVersionCustody
	}
	files, err := decodeMockTimerReceiptFiles(filesRaw, artifacts)
	if err != nil {
		return result, binding, nil, errMockTimerVersionCustody
	}
	return MockTimerVersionOriginal{
		Tag: revision[:12], Message: fingerprint[:12] + " artifacts:" + artifacts[:12],
		ArtifactsSHA256: artifacts, ConfigSHA256: config,
	}, mockTimerReceiptBinding{SourceRevision: revision, ProfileSHA256: profileSHA256}, files, nil
}

// verifyMockTimerReceiptFiles reproduces MockTimer's compact
// JSON.stringify(receipt.files) digest while preserving the key order stored in
// the protected receipt. Keys are restricted to unescaped printable ASCII so
// the Go projection and JavaScript serialization cannot diverge.
func verifyMockTimerReceiptFiles(raw []byte, expected string) error {
	_, err := decodeMockTimerReceiptFiles(raw, expected)
	return err
}

func decodeMockTimerReceiptFiles(raw []byte, expected string) (map[string]string, error) {
	if len(raw) == 0 {
		return nil, errMockTimerVersionCustody
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return nil, errMockTimerVersionCustody
	}
	hash := sha256.New()
	_, _ = hash.Write([]byte("{"))
	files := make(map[string]string)
	first := true
	for decoder.More() {
		token, err := decoder.Token()
		key, ok := token.(string)
		if err != nil || !ok || files[key] != "" || !validMockTimerReceiptFilePath(key) {
			return nil, errMockTimerVersionCustody
		}
		var value string
		var rawValue json.RawMessage
		if decoder.Decode(&rawValue) != nil || bytes.Equal(rawValue, []byte("null")) ||
			json.Unmarshal(rawValue, &value) != nil || !mockTimerReceiptDigest.MatchString(value) {
			return nil, errMockTimerVersionCustody
		}
		files[key] = value
		if !first {
			_, _ = hash.Write([]byte(","))
		}
		first = false
		_, _ = hash.Write([]byte(`"` + key + `":"` + value + `"`))
	}
	end, err := decoder.Token()
	if err != nil || end != json.Delim('}') || len(files) == 0 {
		return nil, errMockTimerVersionCustody
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errMockTimerVersionCustody
	}
	_, _ = hash.Write([]byte("}"))
	if hex.EncodeToString(hash.Sum(nil)) != expected {
		return nil, errMockTimerVersionCustody
	}
	return files, nil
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
