package effectgateway

// In-process Worker version writer for the delegated release owner. It reads
// only protected, owner-only module and dist trees bound to the original
// custody receipt, reconstructs the exact version bindings from the pinned
// deployment config, and calls the documented Worker version/deployment API
// directly. No token value is retained or passed to a child process.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/camem2442/keycli/internal/hostbridge"
	"github.com/camem2442/keycli/internal/target/cloudflare"
	"golang.org/x/sys/unix"
)

var (
	errReleaseWriter        = errors.New("in-process Worker release writer unavailable")
	releaseWriterBinding    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	releaseWriterUUID       = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)
	releaseWriterHex32      = regexp.MustCompile(`^[a-f0-9]{32}$`)
	releaseWriterSecretName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	releaseWriterEnvName    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
)

// ReleaseVersionAPIWriter is the provider call boundary used by the in-process
// release writer. It is implemented by cloudflare.VersionAPIWriter and may be
// replaced only by a trusted host/test transport.
type ReleaseVersionAPIWriter interface {
	CreateWorkerVersion(context.Context, string, cloudflare.WorkerVersionAPICreateRequest, func(context.Context) error) (string, error)
	CreateWorkerDeployment(context.Context, string, string, string, string, func(context.Context) error) (string, error)
}

type InProcessReleaseWriterOptions struct {
	Plan           []byte
	CustodyFile    string
	ModuleRoot     string
	AssetRoot      string
	WorkerID       string
	InheritSecrets []string
	API            ReleaseVersionAPIWriter
}

type inProcessReleaseWriter struct {
	up             hostbridge.MockTimerBindingReview
	workerID       string
	original       loadedMockTimerOriginal
	moduleRoot     string
	assetRoot      string
	inheritSecrets []string
	bindings       []cloudflare.WorkerVersionAPIBinding
	assetsConfig   cloudflare.WorkerVersionAPIAssetsConfig
	configDate     string
	configFlags    []string
	api            ReleaseVersionAPIWriter
}

// NewInProcessReleaseWriter validates the pinned plan, protected original
// custody, deployment config bindings and protected module/dist trees. It does
// not issue credentials or contact a provider.
func NewInProcessReleaseWriter(opts InProcessReleaseWriterOptions) (WorkerReleaseWrite, error) {
	if len(opts.Plan) == 0 || len(opts.Plan) > 8192 || opts.API == nil ||
		!releaseWriterHex32.MatchString(opts.WorkerID) ||
		!validProtectedReleaseRoot(opts.ModuleRoot) || !validProtectedReleaseRoot(opts.AssetRoot) {
		return nil, errReleaseWriter
	}
	up, err := hostbridge.ReviewMockTimerVersionPlan(opts.Plan, hostbridge.MockTimerUpload)
	if err != nil || up.Target != hostbridge.MockTimerProductionTarget {
		return nil, errReleaseWriter
	}
	activation, err := hostbridge.ReviewMockTimerVersionPlan(opts.Plan, hostbridge.MockTimerActivate)
	if err != nil || activation.Target != up.Target || activation.Tag != up.Tag || activation.Message != up.Message ||
		activation.ArtifactsSHA256 != up.ArtifactsSHA256 || activation.ConfigSHA256 != up.ConfigSHA256 {
		return nil, errReleaseWriter
	}
	loaded, err := loadMockTimerVersionCustody(opts.CustodyFile)
	if err != nil {
		return nil, errReleaseWriter
	}
	var matches []loadedMockTimerOriginal
	for _, item := range loaded {
		if item.Original.Target == up.Target && item.Original.Tag == up.Tag &&
			item.Original.Message == up.Message && item.Original.ArtifactsSHA256 == up.ArtifactsSHA256 &&
			item.Original.ConfigSHA256 == up.ConfigSHA256 {
			matches = append(matches, item)
		}
	}
	if len(matches) != 1 {
		return nil, errReleaseWriter
	}
	original := matches[0]
	if original.Original.Target != hostbridge.MockTimerProductionTarget ||
		len(original.ConfigRaw) == 0 || original.Config == nil || len(original.Files) == 0 {
		return nil, errReleaseWriter
	}
	identity, err := mockTimerProductionConfigIdentity(original.Config)
	if err != nil || identity.AccountID != original.Original.Target.AccountID ||
		identity.WorkerName != original.Original.Target.WorkerName || identity.Environment != "production" {
		return nil, errReleaseWriter
	}
	bindings, assetsConfig, err := releaseWriterBindings(original.Config, opts.InheritSecrets)
	if err != nil {
		return nil, errReleaseWriter
	}
	secrets := make([]string, len(opts.InheritSecrets))
	copy(secrets, opts.InheritSecrets)
	configDate, _ := mockTimerConfigStringMember(original.Config, "compatibility_date")
	configFlags := configStringArray(original.Config, "compatibility_flags")
	writer := &inProcessReleaseWriter{
		up: up, workerID: opts.WorkerID, original: original, moduleRoot: opts.ModuleRoot, assetRoot: opts.AssetRoot,
		inheritSecrets: secrets, bindings: bindings, assetsConfig: assetsConfig,
		configDate: configDate, configFlags: configFlags, api: opts.API,
	}
	if _, err := writer.buildCreateRequest(); err != nil {
		return nil, errReleaseWriter
	}
	return writer, nil
}

func validProtectedReleaseRoot(root string) bool {
	return root != "" && len(root) <= 4096 && filepath.IsAbs(root) && filepath.Clean(root) == root &&
		root != "/" && !strings.ContainsAny(root, "\\\x00")
}

func (w *inProcessReleaseWriter) UploadInactive(ctx context.Context, secret []byte, fence func(context.Context) error) error {
	if w == nil || w.api == nil || ctx == nil || fence == nil || !validReleaseWriterToken(secret) {
		return errReleaseWriter
	}
	req, err := w.buildCreateRequest()
	if err != nil {
		return errReleaseWriter
	}
	token := string(secret)
	versionID, err := w.api.CreateWorkerVersion(ctx, token, req, fence)
	if err != nil || versionID == "" {
		return errReleaseWriter
	}
	return nil
}

func (w *inProcessReleaseWriter) ActivateExact(ctx context.Context, secret []byte, versionID string, fence func(context.Context) error) error {
	if w == nil || w.api == nil || ctx == nil || fence == nil || !validReleaseWriterToken(secret) ||
		!releaseWriterUUID.MatchString(versionID) {
		return errReleaseWriter
	}
	token := string(secret)
	id, err := w.api.CreateWorkerDeployment(ctx, token, w.up.Target.AccountID, w.up.Target.WorkerName, versionID, fence)
	if err != nil || id == "" {
		return errReleaseWriter
	}
	return nil
}

func validReleaseWriterToken(secret []byte) bool {
	return len(secret) > 0 && len(secret) <= 4096 && !strings.ContainsAny(string(secret), "\r\n \t")
}

func (w *inProcessReleaseWriter) buildCreateRequest() (cloudflare.WorkerVersionAPICreateRequest, error) {
	var zero cloudflare.WorkerVersionAPICreateRequest
	modulesExpected := make(map[string]string, len(w.original.Original.Modules))
	for _, module := range w.original.Original.Modules {
		if module.Name == "" || module.SHA256 == "" {
			return zero, errReleaseWriter
		}
		if _, exists := modulesExpected[module.Name]; exists {
			return zero, errReleaseWriter
		}
		modulesExpected[module.Name] = module.SHA256
	}
	moduleBytes, err := readProtectedReleaseTree(w.moduleRoot, modulesExpected, 24<<20, 25<<20)
	if err != nil {
		return zero, errReleaseWriter
	}
	modules := make([]cloudflare.WorkerVersionAPIModule, 0, len(w.original.Original.Modules)+2)
	moduleNames := make(map[string]bool, len(w.original.Original.Modules)+2)
	for _, module := range w.original.Original.Modules {
		content := moduleBytes[module.Name]
		if len(content) != module.Size {
			return zero, errReleaseWriter
		}
		if !validReleaseModuleContentType(module.ContentType) {
			return zero, errReleaseWriter
		}
		modules = append(modules, cloudflare.WorkerVersionAPIModule{
			Name: module.Name, ContentType: module.ContentType, Content: content,
		})
		moduleNames[module.Name] = true
	}

	assetBytes, err := readProtectedReleaseTree(w.assetRoot, w.original.Files, 128<<20, 25<<20)
	if err != nil {
		return zero, errReleaseWriter
	}
	ignored, err := releaseAssetIgnoreMatcher(assetBytes[".assetsignore"])
	if err != nil {
		return zero, errReleaseWriter
	}
	assetFiles := make([]cloudflare.WorkerVersionAPIAssetFile, 0, len(assetBytes))
	for name, content := range assetBytes {
		if name == "_headers" || name == "_redirects" {
			if moduleNames[name] {
				found := false
				for _, module := range modules {
					if module.Name == name && string(module.Content) == string(content) {
						found = true
					}
				}
				if !found {
					return zero, errReleaseWriter
				}
			} else {
				modules = append(modules, cloudflare.WorkerVersionAPIModule{
					Name: name, ContentType: "text/plain", Content: content,
				})
				moduleNames[name] = true
			}
			continue
		}
		if ignored(name) {
			continue
		}
		assetFiles = append(assetFiles, cloudflare.WorkerVersionAPIAssetFile{Path: name, Content: content})
	}
	sort.Slice(assetFiles, func(i, j int) bool { return assetFiles[i].Path < assetFiles[j].Path })
	if len(assetFiles) == 0 {
		return zero, errReleaseWriter
	}
	main := w.original.Original.MainModule
	if !moduleNames[main] {
		return zero, errReleaseWriter
	}
	req := cloudflare.WorkerVersionAPICreateRequest{
		AccountID: w.up.Target.AccountID, WorkerID: w.workerID,
		WorkerName: w.up.Target.WorkerName, Tag: w.up.Tag, Message: w.up.Message,
		CompatibilityDate: w.configDate, CompatibilityFlags: w.compatibilityFlags(),
		MainModule: main, Modules: modules, Bindings: w.bindings,
		Assets: &cloudflare.WorkerVersionAPIAssets{Config: w.assetsConfig, Files: assetFiles},
	}
	return req, nil
}

func (w *inProcessReleaseWriter) compatibilityFlags() []string {
	return append([]string(nil), w.configFlags...)
}

func validReleaseModuleContentType(value string) bool {
	switch value {
	case "application/javascript+module", "application/javascript", "text/javascript",
		"text/plain", "application/json", "text/css", "text/html":
		return true
	default:
		return false
	}
}

func readProtectedReleaseTree(root string, expected map[string]string, maxTotal, maxFile int64) (map[string][]byte, error) {
	if !validProtectedReleaseRoot(root) || len(expected) == 0 {
		return nil, errReleaseWriter
	}
	var rootStat unix.Stat_t
	if err := unix.Lstat(root, &rootStat); err != nil || rootStat.Mode&unix.S_IFMT != unix.S_IFDIR ||
		rootStat.Uid != uint32(os.Geteuid()) || rootStat.Mode&07777 != 0700 {
		return nil, errReleaseWriter
	}
	out := make(map[string][]byte, len(expected))
	var total int64
	err := filepath.WalkDir(root, func(p string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return errReleaseWriter
		}
		if p == root {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil || rel == "." || strings.ContainsRune(rel, '\\') {
			return errReleaseWriter
		}
		rel = filepath.ToSlash(rel)
		var st unix.Stat_t
		if err := unix.Lstat(p, &st); err != nil {
			return errReleaseWriter
		}
		if st.Uid != uint32(os.Geteuid()) {
			return errReleaseWriter
		}
		switch st.Mode & unix.S_IFMT {
		case unix.S_IFDIR:
			if st.Mode&07777 != 0700 {
				return errReleaseWriter
			}
			return nil
		case unix.S_IFREG:
			if st.Mode&07777 != 0600 || st.Nlink != 1 || entry.Type()&os.ModeSymlink != 0 {
				return errReleaseWriter
			}
		default:
			return errReleaseWriter
		}
		want, ok := expected[rel]
		if !ok || st.Size < 0 || st.Size > maxFile {
			return errReleaseWriter
		}
		content, err := ReadPrivateFile(p, int(maxFile))
		if err != nil || int64(len(content)) != st.Size {
			return errReleaseWriter
		}
		sum := sha256.Sum256(content)
		if hex.EncodeToString(sum[:]) != want {
			return errReleaseWriter
		}
		total += int64(len(content))
		if total > maxTotal {
			return errReleaseWriter
		}
		out[rel] = content
		return nil
	})
	if err != nil || len(out) != len(expected) {
		return nil, errReleaseWriter
	}
	return out, nil
}

type releaseAssetIgnore struct {
	anchored bool
	dirOnly  bool
	pattern  string
}

func releaseAssetIgnoreMatcher(raw []byte) (func(string) bool, error) {
	patterns := []releaseAssetIgnore{
		{anchored: true, pattern: ".assetsignore"},
		{anchored: true, pattern: "_redirects"},
		{anchored: true, pattern: "_headers"},
	}
	if len(raw) > 0 {
		for _, line := range strings.Split(string(raw), "\n") {
			line = strings.TrimSuffix(line, "\r")
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if strings.HasPrefix(line, "!") {
				return nil, errReleaseWriter
			}
			if len(line) > 256 || strings.ContainsAny(line, "\\[]\x00 \t") || strings.Contains(line, "**") {
				return nil, errReleaseWriter
			}
			pattern := line
			dirOnly := strings.HasSuffix(pattern, "/")
			if dirOnly {
				pattern = strings.TrimSuffix(pattern, "/")
			}
			anchored := strings.HasPrefix(pattern, "/")
			if anchored {
				pattern = strings.TrimPrefix(pattern, "/")
			}
			if pattern == "" || pattern == "." || pattern == ".." || strings.HasPrefix(pattern, "../") {
				return nil, errReleaseWriter
			}
			patterns = append(patterns, releaseAssetIgnore{
				anchored: anchored || strings.Contains(pattern, "/"), dirOnly: dirOnly, pattern: pattern,
			})
		}
	}
	return func(rel string) bool {
		if rel == "" || strings.HasPrefix(rel, "/") {
			return true
		}
		parts := strings.Split(rel, "/")
		prefixes := make([]string, 0, len(parts))
		for i := 1; i <= len(parts); i++ {
			prefixes = append(prefixes, strings.Join(parts[:i], "/"))
		}
		for _, pattern := range patterns {
			for i, prefix := range prefixes {
				isDir := i < len(parts)-1
				if pattern.dirOnly && !isDir {
					continue
				}
				target := prefix
				if !pattern.anchored {
					target = parts[i]
				}
				if matched, err := path.Match(pattern.pattern, target); err != nil || matched {
					return true
				}
			}
		}
		return false
	}, nil
}

func releaseWriterBindings(root *mockTimerConfigValue, inheritSecrets []string) ([]cloudflare.WorkerVersionAPIBinding, cloudflare.WorkerVersionAPIAssetsConfig, error) {
	var assetsConfig cloudflare.WorkerVersionAPIAssetsConfig
	if root == nil || root.kind != 'o' {
		return nil, assetsConfig, errReleaseWriter
	}
	allowedTop := map[string]bool{
		"name": true, "account_id": true, "main": true, "compatibility_date": true,
		"compatibility_flags": true, "workers_dev": true, "triggers": true, "services": true,
		"assets": true, "observability": true, "vars": true, "d1_databases": true,
	}
	seenTop := map[string]bool{}
	for _, member := range root.object {
		if !allowedTop[member.key] || seenTop[member.key] {
			return nil, assetsConfig, errReleaseWriter
		}
		seenTop[member.key] = true
	}
	if len(seenTop) != len(allowedTop) {
		return nil, assetsConfig, errReleaseWriter
	}
	for _, key := range []string{"name", "account_id", "main", "compatibility_date"} {
		value, ok := mockTimerConfigStringMember(root, key)
		if !ok || value == "" {
			return nil, assetsConfig, errReleaseWriter
		}
	}
	workersDev, ok := configBool(root, "workers_dev")
	if !ok || workersDev {
		return nil, assetsConfig, errReleaseWriter
	}
	flags := configStringArray(root, "compatibility_flags")
	if flags == nil {
		return nil, assetsConfig, errReleaseWriter
	}
	// Validate triggers and observability shapes even though the version API
	// does not carry Worker-level settings; the host must still pin them.
	if err := validateReleaseTriggers(root); err != nil {
		return nil, assetsConfig, errReleaseWriter
	}
	if err := validateReleaseObservability(root); err != nil {
		return nil, assetsConfig, errReleaseWriter
	}

	bindings := make([]cloudflare.WorkerVersionAPIBinding, 0, 16)
	names := map[string]bool{}
	add := func(binding cloudflare.WorkerVersionAPIBinding) error {
		if !releaseWriterBinding.MatchString(binding.Name) || names[binding.Name] {
			return errReleaseWriter
		}
		names[binding.Name] = true
		bindings = append(bindings, binding)
		return nil
	}

	varsIndex, ok := root.objectMember("vars")
	if !ok || root.object[varsIndex].value.kind != 'o' || len(root.object[varsIndex].value.object) == 0 {
		return nil, assetsConfig, errReleaseWriter
	}
	for _, member := range root.object[varsIndex].value.object {
		if !releaseWriterEnvName.MatchString(member.key) || member.value.kind != 's' {
			return nil, assetsConfig, errReleaseWriter
		}
		if err := add(cloudflare.WorkerVersionAPIBinding{Type: "plain_text", Name: member.key, Text: member.value.str}); err != nil {
			return nil, assetsConfig, errReleaseWriter
		}
	}

	d1Index, ok := root.objectMember("d1_databases")
	if !ok || root.object[d1Index].value.kind != 'a' || len(root.object[d1Index].value.array) == 0 {
		return nil, assetsConfig, errReleaseWriter
	}
	for _, entry := range root.object[d1Index].value.array {
		if entry.kind != 'o' {
			return nil, assetsConfig, errReleaseWriter
		}
		seen := map[string]bool{}
		for _, member := range entry.object {
			switch member.key {
			case "binding", "database_id":
			case "database_name", "migrations_dir":
				if member.value.kind != 's' {
					return nil, assetsConfig, errReleaseWriter
				}
			default:
				return nil, assetsConfig, errReleaseWriter
			}
			if seen[member.key] {
				return nil, assetsConfig, errReleaseWriter
			}
			seen[member.key] = true
		}
		binding, okBinding := mockTimerConfigStringMember(entry, "binding")
		databaseID, okDatabase := mockTimerConfigStringMember(entry, "database_id")
		if !okBinding || !okDatabase || !releaseWriterUUID.MatchString(databaseID) {
			return nil, assetsConfig, errReleaseWriter
		}
		if err := add(cloudflare.WorkerVersionAPIBinding{Type: "d1", Name: binding, DatabaseID: databaseID}); err != nil {
			return nil, assetsConfig, errReleaseWriter
		}
	}

	servicesIndex, ok := root.objectMember("services")
	if !ok || root.object[servicesIndex].value.kind != 'a' {
		return nil, assetsConfig, errReleaseWriter
	}
	for _, entry := range root.object[servicesIndex].value.array {
		if entry.kind != 'o' || len(entry.object) != 2 {
			return nil, assetsConfig, errReleaseWriter
		}
		binding, okBinding := mockTimerConfigStringMember(entry, "binding")
		service, okService := mockTimerConfigStringMember(entry, "service")
		if !okBinding || !okService || service == "" {
			return nil, assetsConfig, errReleaseWriter
		}
		if err := add(cloudflare.WorkerVersionAPIBinding{Type: "service", Name: binding, Service: service}); err != nil {
			return nil, assetsConfig, errReleaseWriter
		}
	}

	assetsIndex, ok := root.objectMember("assets")
	if !ok || root.object[assetsIndex].value.kind != 'o' {
		return nil, assetsConfig, errReleaseWriter
	}
	assetsNode := root.object[assetsIndex].value
	assetsKeys := map[string]bool{"directory": true, "binding": true, "html_handling": true, "not_found_handling": true, "run_worker_first": true}
	if len(assetsNode.object) != len(assetsKeys) {
		return nil, assetsConfig, errReleaseWriter
	}
	for _, member := range assetsNode.object {
		if !assetsKeys[member.key] {
			return nil, assetsConfig, errReleaseWriter
		}
	}
	directory, okDir := mockTimerConfigStringMember(assetsNode, "directory")
	assetsBinding, okBinding := mockTimerConfigStringMember(assetsNode, "binding")
	htmlHandling, okHTML := mockTimerConfigStringMember(assetsNode, "html_handling")
	notFound, okNotFound := mockTimerConfigStringMember(assetsNode, "not_found_handling")
	runWorkerFirst, okRun := configBool(assetsNode, "run_worker_first")
	if !okDir || !okBinding || !okHTML || !okNotFound || !okRun || (directory != "./dist" && directory != "dist") {
		return nil, assetsConfig, errReleaseWriter
	}
	assetsConfig = cloudflare.WorkerVersionAPIAssetsConfig{
		BasePath: "/", HTMLHandling: htmlHandling, NotFoundHandling: notFound, RunWorkerFirst: runWorkerFirst,
	}
	if err := add(cloudflare.WorkerVersionAPIBinding{Type: "assets", Name: assetsBinding}); err != nil {
		return nil, assetsConfig, errReleaseWriter
	}

	for _, secret := range inheritSecrets {
		if !releaseWriterSecretName.MatchString(secret) || names[secret] {
			return nil, assetsConfig, errReleaseWriter
		}
		names[secret] = true
		bindings = append(bindings, cloudflare.WorkerVersionAPIBinding{Type: "inherit", Name: secret})
	}
	sort.Slice(bindings, func(i, j int) bool { return bindings[i].Name < bindings[j].Name })
	return bindings, assetsConfig, nil
}

func configBool(node *mockTimerConfigValue, key string) (bool, bool) {
	if node == nil || node.kind != 'o' {
		return false, false
	}
	index, ok := node.objectMember(key)
	if !ok || node.object[index].value.kind != 'b' {
		return false, false
	}
	return node.object[index].value.truth, true
}

func configStringArray(node *mockTimerConfigValue, key string) []string {
	if node == nil || node.kind != 'o' {
		return nil
	}
	index, ok := node.objectMember(key)
	if !ok || node.object[index].value.kind != 'a' {
		return nil
	}
	out := make([]string, 0, len(node.object[index].value.array))
	for _, item := range node.object[index].value.array {
		if item.kind != 's' {
			return nil
		}
		out = append(out, item.str)
	}
	return out
}

func validateReleaseTriggers(root *mockTimerConfigValue) error {
	index, ok := root.objectMember("triggers")
	if !ok || root.object[index].value.kind != 'o' || len(root.object[index].value.object) != 1 {
		return errReleaseWriter
	}
	crons := configStringArray(root.object[index].value, "crons")
	if crons == nil || len(crons) == 0 {
		return errReleaseWriter
	}
	for _, cron := range crons {
		if cron == "" || len(cron) > 128 {
			return errReleaseWriter
		}
	}
	return nil
}

func validateReleaseObservability(root *mockTimerConfigValue) error {
	index, ok := root.objectMember("observability")
	if !ok || root.object[index].value.kind != 'o' || len(root.object[index].value.object) != 2 {
		return errReleaseWriter
	}
	if _, ok := configBool(root.object[index].value, "enabled"); !ok {
		return errReleaseWriter
	}
	logsIndex, ok := root.object[index].value.objectMember("logs")
	if !ok || root.object[index].value.object[logsIndex].value.kind != 'o' ||
		len(root.object[index].value.object[logsIndex].value.object) != 2 {
		return errReleaseWriter
	}
	logs := root.object[index].value.object[logsIndex].value
	if _, ok := configBool(logs, "enabled"); !ok {
		return errReleaseWriter
	}
	if _, ok := configBool(logs, "invocation_logs"); !ok {
		return errReleaseWriter
	}
	return nil
}
