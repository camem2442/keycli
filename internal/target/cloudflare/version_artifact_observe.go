package cloudflare

// Immutable Worker code readback, separate from full Static Assets custody.
// Do not use annotation strings as evidence of executable bytes.
import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/camem2442/keycli/internal/hostbridge"
)

const (
	mockTimerArtifactAccount    = hostbridge.MockTimerAccountID
	mockTimerArtifactProduction = hostbridge.MockTimerProductionWorkerName
	mockTimerArtifactRehearsal  = hostbridge.MockTimerR4RehearsalWorkerName
	maxArtifactResponse         = 24 << 20
	maxArtifactModules          = 128
)

var errArtifactRead = errors.New("Worker artifact evidence unavailable or invalid")

type WorkerModuleEvidence struct {
	Name        string
	ContentType string
	Size        int
	SHA256      string
}

// WorkerStaticAssetConfigEvidence is the bounded assets.config routing surface
// returned by Get Worker Version. It carries no file inventory or content and
// does not prove static-asset completeness or full Worker configuration.
type WorkerStaticAssetConfigEvidence struct {
	BasePath, HTMLHandling, NotFoundHandling string
	RunWorkerFirst                           bool
}

// WorkerArtifactEvidence represents exactly one version-scoped code response.
// It does not contain source bytes, secret bindings, tokens or provider authors.
// Local dist/config digests are intentionally not synthesized from this result.
// StaticAssetConfigPresent only reports that the bounded assets.config fields
// were present and structurally valid; AssetsUploadTokenPresent only reports
// field presence after discarding the token, so both remain unverified evidence
// and never set static-asset, full-config or provider-to-artifact binding flags.
type WorkerArtifactEvidence struct {
	AccountID, Worker, VersionID      string
	DeploymentID, ActiveVersionID     string
	MainModule, ModuleInventorySHA256 string
	Modules                           []WorkerModuleEvidence
	Tag, Message                      string
	TagPresent, MessagePresent        bool
	StaticAssetConfig                 WorkerStaticAssetConfigEvidence
	StaticAssetConfigPresent          bool
	AssetsUploadTokenPresent          bool
	StaticAssetInventoryVerified      bool
	FullConfigVerified                bool
	ProviderToArtifactBindingVerified bool
}

var mockTimerVersionHTMLHandling = map[string]bool{
	"auto-trailing-slash": true, "force-trailing-slash": true,
	"drop-trailing-slash": true, "none": true,
}

var mockTimerVersionNotFoundHandling = map[string]bool{
	"none": true, "404-page": true, "single-page-application": true,
}

func validArtifactModuleName(name string) bool {
	return name != "" && len(name) <= 256 && path.Clean(name) == name &&
		name != "." && name != ".." && !strings.HasPrefix(name, "/") &&
		!strings.HasPrefix(name, "../") && !strings.ContainsAny(name, "\\\x00\r\n")
}

func moduleInventoryDigest(modules []WorkerModuleEvidence) (string, error) {
	if len(modules) == 0 || len(modules) > maxArtifactModules {
		return "", errArtifactRead
	}
	ordered := slices.Clone(modules)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Name < ordered[j].Name })
	for i, v := range ordered {
		if !validArtifactModuleName(v.Name) || v.ContentType == "" ||
			len(v.ContentType) > 128 || strings.ContainsAny(v.ContentType, "\x00\r\n") ||
			!stageDigest.MatchString(v.SHA256) || v.Size < 0 ||
			(i > 0 && ordered[i-1].Name == v.Name) {
			return "", errArtifactRead
		}
	}
	encoded, err := json.Marshal(ordered)
	if err != nil {
		return "", errArtifactRead
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// MatchOriginalWorkerModules compares code modules only against a host-held
// original bundle manifest. It is not an assertion about dist, the complete
// configuration, custody of the original manifest, or provider authority.
func MatchOriginalWorkerModules(observed WorkerArtifactEvidence, expected []WorkerModuleEvidence) bool {
	a, err := moduleInventoryDigest(observed.Modules)
	b, err2 := moduleInventoryDigest(expected)
	return err == nil && err2 == nil && a == observed.ModuleInventorySHA256 && a == b
}

// ValidateOriginalWorkerModules checks the structural validity of a host-held
// original module manifest and requires mainModule to name one of its entries.
// It does not verify bytes, custody or provider authority.
func ValidateOriginalWorkerModules(mainModule string, modules []WorkerModuleEvidence) error {
	if !validArtifactModuleName(mainModule) {
		return errArtifactRead
	}
	if _, err := moduleInventoryDigest(modules); err != nil {
		return err
	}
	for _, module := range modules {
		if module.Name == mainModule {
			return nil
		}
	}
	return errArtifactRead
}

type mockTimerVersionAssetsConfig struct {
	BasePath         *string `json:"base_path"`
	HTMLHandling     *string `json:"html_handling"`
	NotFoundHandling *string `json:"not_found_handling"`
	RunWorkerFirst   *bool   `json:"run_worker_first"`
}

type mockTimerVersionAssets struct {
	Config *mockTimerVersionAssetsConfig `json:"config"`
	JWT    *string                       `json:"jwt"`
}

// parseMockTimerVersionAssets validates only the assets.config fields actually
// exposed by Get Worker Version. The response has no complete static asset file
// manifest, so this cannot prove asset completeness. The upload completion JWT
// is checked for basic shape and discarded; its presence is not upload
// provenance and its claims/signature are never trusted.
func parseMockTimerVersionAssets(assets *mockTimerVersionAssets) (WorkerStaticAssetConfigEvidence, bool, error) {
	var config WorkerStaticAssetConfigEvidence
	if assets == nil || assets.Config == nil || assets.Config.BasePath == nil ||
		assets.Config.HTMLHandling == nil || assets.Config.NotFoundHandling == nil ||
		assets.Config.RunWorkerFirst == nil {
		return config, false, errArtifactRead
	}
	config = WorkerStaticAssetConfigEvidence{
		BasePath: *assets.Config.BasePath, HTMLHandling: *assets.Config.HTMLHandling,
		NotFoundHandling: *assets.Config.NotFoundHandling, RunWorkerFirst: *assets.Config.RunWorkerFirst,
	}
	if config.BasePath != "/" || !mockTimerVersionHTMLHandling[config.HTMLHandling] ||
		!mockTimerVersionNotFoundHandling[config.NotFoundHandling] {
		return WorkerStaticAssetConfigEvidence{}, false, errArtifactRead
	}
	uploadTokenPresent := false
	if assets.JWT != nil {
		if *assets.JWT == "" || len(*assets.JWT) > 64<<10 || strings.ContainsAny(*assets.JWT, "\r\n") {
			return WorkerStaticAssetConfigEvidence{}, false, errArtifactRead
		}
		uploadTokenPresent = true
	}
	return config, uploadTokenPresent, nil
}

// ObserveMockTimerArtifact reads the real immutable Worker Version endpoint
// with include=modules, bracketed by existing deployment/inventory reads.
// Both Production and R4 targets are hard-coded. It strictly parses the bounded
// assets.config routing fields and discards any assets upload token bytes, but
// it does not implement the write port, prove static-asset inventory or full
// configuration completeness, establish upload provenance, or populate the
// full artifact/config digests required by Gateway.
func (o *VersionRESTObserver) ObserveMockTimerArtifact(ctx context.Context, worker, id string) (WorkerArtifactEvidence, error) {
	target, ok := hostbridge.ResolveMockTimerTarget(mockTimerArtifactAccount, worker)
	if o == nil || o.client == nil || ctx == nil || ctx.Err() != nil || !ok ||
		!versionUUID.MatchString(id) || strings.ToLower(id) != id {
		return WorkerArtifactEvidence{}, errArtifactRead
	}
	before, err := o.Observe(ctx, mockTimerArtifactAccount, worker)
	if err != nil || len(before.Versions) != 1 || before.Versions[0].Percentage != 100 ||
		!slices.Contains(before.LatestVersionIDs, id) {
		return WorkerArtifactEvidence{}, errArtifactRead
	}
	var raw struct {
		ID          string                  `json:"id"`
		MainModule  string                  `json:"main_module"`
		Annotations map[string]string       `json:"annotations"`
		Assets      *mockTimerVersionAssets `json:"assets"`
		Modules     []struct {
			Name        string  `json:"name"`
			ContentType string  `json:"content_type"`
			Content     *string `json:"content_base64"`
		} `json:"modules"`
	}
	endpoint := "/accounts/" + mockTimerArtifactAccount + "/workers/workers/" + worker + "/versions/" + id + "?include=modules"
	if err := o.getBounded(ctx, endpoint, &raw, maxArtifactResponse); err != nil ||
		raw.ID != id || !validArtifactModuleName(raw.MainModule) ||
		len(raw.Modules) == 0 || len(raw.Modules) > maxArtifactModules {
		return WorkerArtifactEvidence{}, errArtifactRead
	}
	assetsConfig, uploadTokenPresent, err := parseMockTimerVersionAssets(raw.Assets)
	if err != nil {
		return WorkerArtifactEvidence{}, errArtifactRead
	}
	modules := make([]WorkerModuleEvidence, 0, len(raw.Modules))
	mainFound := false
	for _, module := range raw.Modules {
		if !validArtifactModuleName(module.Name) || module.Content == nil ||
			module.ContentType == "" || module.ContentType == "application/source-map" ||
			strings.ContainsAny(*module.Content, "\r\n") {
			return WorkerArtifactEvidence{}, errArtifactRead
		}
		decoded, err := base64.StdEncoding.Strict().DecodeString(*module.Content)
		if err != nil {
			return WorkerArtifactEvidence{}, errArtifactRead
		}
		sum := sha256.Sum256(decoded)
		size := len(decoded)
		clearVersionBytes(decoded)
		if module.Name == raw.MainModule {
			mainFound = true
		}
		modules = append(modules, WorkerModuleEvidence{module.Name, module.ContentType, size, hex.EncodeToString(sum[:])})
	}
	digest, err := moduleInventoryDigest(modules)
	if err != nil || !mainFound {
		return WorkerArtifactEvidence{}, errArtifactRead
	}
	after, err := o.Observe(ctx, mockTimerArtifactAccount, worker)
	if err != nil || before.DeploymentID != after.DeploymentID ||
		!slices.Equal(before.Versions, after.Versions) || !slices.Equal(before.LatestVersionIDs, after.LatestVersionIDs) {
		return WorkerArtifactEvidence{}, errArtifactRead
	}
	sort.Slice(modules, func(i, j int) bool { return modules[i].Name < modules[j].Name })
	return WorkerArtifactEvidence{AccountID: target.AccountID, Worker: target.WorkerName, VersionID: id,
		DeploymentID: before.DeploymentID, ActiveVersionID: strings.ToLower(before.Versions[0].VersionID),
		MainModule: raw.MainModule, ModuleInventorySHA256: digest, Modules: modules,
		Tag: raw.Annotations["workers/tag"], Message: raw.Annotations["workers/message"],
		TagPresent: raw.Annotations["workers/tag"] != "", MessagePresent: raw.Annotations["workers/message"] != "",
		StaticAssetConfig: assetsConfig, StaticAssetConfigPresent: true,
		AssetsUploadTokenPresent:     uploadTokenPresent,
		StaticAssetInventoryVerified: false, FullConfigVerified: false, ProviderToArtifactBindingVerified: false}, nil
}
