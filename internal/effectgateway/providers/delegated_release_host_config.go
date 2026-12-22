package providers

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/camem2442/keycli/internal/effectgateway"
	"github.com/camem2442/keycli/internal/hostbridge"
	"github.com/camem2442/keycli/internal/rotation/provideridentity"
	"github.com/camem2442/keycli/internal/rotation/providerlifecycle"
	"github.com/camem2442/keycli/internal/target/cloudflare"
)

var (
	errDelegatedHostConfig = errors.New("invalid or unsafe delegated release host configuration")
	delegatedHolderPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{3,100}$`)
	delegatedHex32         = regexp.MustCompile(`^[a-f0-9]{32}$`)
	delegatedHex64         = regexp.MustCompile(`^[a-f0-9]{64}$`)
	delegatedUUID          = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)
)

// DelegatedReleaseHost is the loaded protected installed owner host. It holds
// the release authority, provider clients and protected socket pins; it does
// not open the socket or perform provider I/O by itself.
type DelegatedReleaseHost struct {
	Release    *effectgateway.DelegatedRelease
	SocketPath string
	SocketUID  uint32
}

type delegatedProviderShapeReceipt struct {
	Version    int                                       `json:"v"`
	Kind       string                                    `json:"kind"`
	Plan       effectgateway.WorkerReleaseCredentialPlan `json:"plan"`
	PlanSHA256 string                                    `json:"planSha256"`
	Accepted   bool                                      `json:"accepted"`
}

// LoadDelegatedReleaseHost reads one protected owner-only host configuration
// and constructs the complete delegated release host: credential owner,
// coordinator, independent observer, original-custody verifier, lifecycle
// issuer/revoker and in-process Worker version writer. Missing, overlapping,
// unsafe or unbound pins fail closed before any provider request.
func LoadDelegatedReleaseHost(path string) (*DelegatedReleaseHost, error) {
	var version int
	var socketPath string
	var socketUID uint32
	var planFile, subjectSHA256, holder, previousDeploymentID string
	var worker, workerID, permissionGroup string
	var journalRoot, coordinatorRoot, custodyFile, moduleRoot, assetRoot string
	var readTokenFile, issueTokenFile, revokeTokenFile, shapeReceiptFile string
	var inheritSecrets []string
	if err := effectgateway.ReadPrivateConfig(path, map[string]any{
		"v": &version, "socket_path": &socketPath, "socket_uid": &socketUID,
		"plan_file": &planFile, "subject_sha256": &subjectSHA256, "holder": &holder,
		"previous_deployment_id": &previousDeploymentID, "worker": &worker,
		"worker_id": &workerID, "permission_group_id": &permissionGroup,
		"journal_root": &journalRoot, "coordinator_root": &coordinatorRoot,
		"custody_file": &custodyFile, "module_root": &moduleRoot, "asset_root": &assetRoot,
		"read_token_file": &readTokenFile, "issue_token_file": &issueTokenFile,
		"revoke_token_file": &revokeTokenFile, "provider_shape_receipt_file": &shapeReceiptFile,
		"inherit_secrets": &inheritSecrets,
	}); err != nil || version != 1 || inheritSecrets == nil ||
		!validMockTimerHostPath(socketPath) || len(socketPath) > 103 ||
		uint32(os.Geteuid()) != socketUID || !delegatedHex64.MatchString(subjectSHA256) ||
		!delegatedHolderPattern.MatchString(holder) || !delegatedUUID.MatchString(previousDeploymentID) ||
		worker != hostbridge.MockTimerProductionWorkerName ||
		!delegatedHex32.MatchString(workerID) || !delegatedHex32.MatchString(permissionGroup) {
		return nil, errDelegatedHostConfig
	}
	paths := []string{socketPath, planFile, journalRoot, coordinatorRoot, custodyFile,
		moduleRoot, assetRoot, readTokenFile, issueTokenFile, revokeTokenFile, shapeReceiptFile}
	for _, value := range paths {
		if !validMockTimerHostPath(value) {
			return nil, errDelegatedHostConfig
		}
	}
	roots := []string{journalRoot, coordinatorRoot, moduleRoot, assetRoot}
	for i := range roots {
		for j := i + 1; j < len(roots); j++ {
			if roots[i] == roots[j] || strings.HasPrefix(roots[i], roots[j]+"/") ||
				strings.HasPrefix(roots[j], roots[i]+"/") {
				return nil, errDelegatedHostConfig
			}
		}
	}
	for _, root := range roots {
		info, err := os.Lstat(root)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, errDelegatedHostConfig
		}
	}
	for _, file := range []string{planFile, custodyFile, shapeReceiptFile, readTokenFile, issueTokenFile, revokeTokenFile} {
		info, err := os.Lstat(file)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return nil, errDelegatedHostConfig
		}
	}

	plan, err := effectgateway.ReadPrivateFile(planFile, 8192)
	if err != nil || len(plan) == 0 {
		return nil, errDelegatedHostConfig
	}
	up, err := hostbridge.ReviewMockTimerVersionPlan(plan, hostbridge.MockTimerUpload)
	if err != nil || up.Target != hostbridge.MockTimerProductionTarget ||
		up.MutationID != "web-"+subjectSHA256[:48]+"-upload" || up.PreviousVersionID == "" ||
		worker != up.Target.WorkerName {
		return nil, errDelegatedHostConfig
	}
	if _, err := hostbridge.ReviewMockTimerVersionPlan(plan, hostbridge.MockTimerActivate); err != nil {
		return nil, errDelegatedHostConfig
	}
	expectedPlan, err := effectgateway.ExpectedWorkerReleaseCredentialPlan(plan, workerID, permissionGroup)
	if err != nil {
		return nil, errDelegatedHostConfig
	}

	readToken, err := loadBearer(readTokenFile)
	if err != nil {
		return nil, errDelegatedHostConfig
	}
	issueToken, err := loadBearer(issueTokenFile)
	if err != nil {
		return nil, errDelegatedHostConfig
	}
	revokeToken, err := loadBearer(revokeTokenFile)
	if err != nil {
		return nil, errDelegatedHostConfig
	}
	if subtle.ConstantTimeCompare([]byte(readToken), []byte(issueToken)) == 1 ||
		subtle.ConstantTimeCompare([]byte(readToken), []byte(revokeToken)) == 1 ||
		subtle.ConstantTimeCompare([]byte(issueToken), []byte(revokeToken)) == 1 {
		return nil, errDelegatedHostConfig
	}

	receipt, err := loadDelegatedShapeReceipt(shapeReceiptFile)
	if err != nil || !reflect.DeepEqual(receipt.Plan, expectedPlan) {
		return nil, errDelegatedHostConfig
	}

	identity, err := provideridentity.NewReader(authenticateBearer(readToken), nil)
	if err != nil {
		return nil, errDelegatedHostConfig
	}
	issuer, err := providerlifecycle.NewClient(authenticateBearer(issueToken), nil)
	if err != nil {
		return nil, errDelegatedHostConfig
	}
	revoker, err := providerlifecycle.NewClient(authenticateBearer(revokeToken), nil)
	if err != nil {
		return nil, errDelegatedHostConfig
	}
	observer, err := cloudflare.NewVersionRESTObserver(readToken)
	if err != nil {
		return nil, errDelegatedHostConfig
	}
	apiWriter, err := cloudflare.NewVersionRESTWriter()
	if err != nil {
		return nil, errDelegatedHostConfig
	}
	verifier, err := effectgateway.LoadOriginalMockTimerVersionVerifier(custodyFile)
	if err != nil {
		return nil, errDelegatedHostConfig
	}
	writer, err := effectgateway.NewInProcessReleaseWriter(effectgateway.InProcessReleaseWriterOptions{
		Plan: plan, CustodyFile: custodyFile, ModuleRoot: moduleRoot, AssetRoot: assetRoot,
		WorkerID: workerID, InheritSecrets: inheritSecrets, API: apiWriter,
	})
	if err != nil {
		return nil, errDelegatedHostConfig
	}
	coordinator, err := effectgateway.NewDelegatedReleaseCoordinator(effectgateway.DelegatedReleaseCoordinatorOptions{
		Root: coordinatorRoot, SubjectSHA256: subjectSHA256, Holder: holder, VersionPlan: plan,
	})
	if err != nil {
		return nil, errDelegatedHostConfig
	}

	tokenName := "kc-rot-web-" + subjectSHA256
	account := up.Target.AccountID
	acceptShape := func(_ context.Context, spec effectgateway.WorkerReleaseCredentialPlan) error {
		if !reflect.DeepEqual(spec, expectedPlan) {
			return errDelegatedHostConfig
		}
		return nil
	}
	findIssued := func(ctx context.Context, spec effectgateway.WorkerReleaseCredentialPlan, name string, expiry time.Time) (string, error) {
		if !reflect.DeepEqual(spec, expectedPlan) || name != tokenName {
			return "", errDelegatedHostConfig
		}
		return identity.FindIssuedWorkerToken(ctx, spec.AccountID, spec.Worker, spec.WorkerID,
			spec.PermissionGroupID, name, expiry)
	}
	verifyInactive := func(ctx context.Context, accountID, tokenID string) error {
		if accountID != account || !delegatedHex32.MatchString(tokenID) {
			return errDelegatedHostConfig
		}
		return identity.VerifyInactiveAccountToken(ctx, accountID, tokenID)
	}
	authorizeIssue := func(ctx context.Context, provider, action, target string) error {
		if ctx == nil || ctx.Err() != nil || provider != "cloudflare" || action != "create-account-token" ||
			target != account+"/tokens/"+tokenName+"/permission-group/"+permissionGroup+"/worker/"+workerID {
			return errDelegatedHostConfig
		}
		return nil
	}
	authorizeRevoke := func(ctx context.Context, provider, action, target string) error {
		if ctx == nil || ctx.Err() != nil || provider != "cloudflare" || action != "delete-exact-account-token" ||
			!strings.HasPrefix(target, account+"/tokens/") {
			return errDelegatedHostConfig
		}
		id := strings.TrimPrefix(target, account+"/tokens/")
		if !delegatedHex32.MatchString(id) {
			return errDelegatedHostConfig
		}
		return nil
	}
	release, err := effectgateway.NewDelegatedRelease(effectgateway.WorkerReleaseHostOptions{
		JournalRoot: journalRoot, SubjectSHA256: subjectSHA256, Holder: holder,
		VersionPlan: plan, PreviousDeploymentID: previousDeploymentID,
		Worker: worker, WorkerID: workerID, PermissionGroup: permissionGroup,
		Issuer: issuer, Revoker: revoker,
		AuthorizeIssue: authorizeIssue, AuthorizeRevoke: authorizeRevoke,
		ProviderShapeAccepted: acceptShape, Identity: identity,
		FindIssuedToken: findIssued, VerifyInactive: verifyInactive,
		Write: writer, Coordinator: coordinator,
	}, observer, verifier)
	if err != nil {
		return nil, errDelegatedHostConfig
	}
	return &DelegatedReleaseHost{Release: release, SocketPath: socketPath, SocketUID: socketUID}, nil
}

func loadDelegatedShapeReceipt(path string) (delegatedProviderShapeReceipt, error) {
	var result delegatedProviderShapeReceipt
	var version int
	var kind, planSHA256 string
	var accepted bool
	var plan effectgateway.WorkerReleaseCredentialPlan
	if err := effectgateway.ReadPrivateConfig(path, map[string]any{
		"v": &version, "kind": &kind, "plan": &plan, "planSha256": &planSHA256, "accepted": &accepted,
	}); err != nil || version != 1 || kind != "keycli-delegated-release-provider-shape/v1" ||
		!accepted || !delegatedHex64.MatchString(planSHA256) {
		return result, errDelegatedHostConfig
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		return result, errDelegatedHostConfig
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != planSHA256 {
		return result, errDelegatedHostConfig
	}
	result.Version, result.Kind, result.Plan, result.PlanSHA256, result.Accepted = version, kind, plan, planSHA256, accepted
	return result, nil
}
