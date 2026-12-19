package effectgateway

// Host-supplied original evidence verifier for the MockTimer Worker version
// port. It compares provider-observed module bytes with protected original
// module manifests and returns the host-attested full artifact/config digests.
// This in-memory verifier performs no filesystem, provider or credential I/O;
// LoadOriginalMockTimerVersionVerifier builds it from protected host custody.

import (
	"context"
	"errors"
	"regexp"

	"github.com/camem2442/keycli/internal/delivery/journal"
	"github.com/camem2442/keycli/internal/hostbridge"
	"github.com/camem2442/keycli/internal/target/cloudflare"
)

var (
	errMockTimerVersionOriginal = errors.New("MockTimer original version evidence invalid")
	mockTimerOriginalTag        = regexp.MustCompile(`^[a-f0-9]{12}$`)
	mockTimerOriginalMessage    = regexp.MustCompile(`^[a-f0-9]{12} artifacts:[a-f0-9]{12}$`)
)

// MockTimerVersionOriginal is protected original custody for one Worker
// version. It carries only hashes and a module manifest, never source bytes,
// credentials or local paths. ArtifactsSHA256/ConfigSHA256 must come from the
// original build receipt owned by the host, not from provider annotations;
// LoadOriginalMockTimerVersionVerifier additionally binds the module manifest
// to that receipt, deployment config and pinned Production target. Target is
// the exact reviewed MockTimer target these originals belong to; one verifier
// never carries originals for more than one target.
type MockTimerVersionOriginal struct {
	Target                        hostbridge.MockTimerTarget
	Tag, Message                  string
	MainModule                    string
	Modules                       []cloudflare.WorkerModuleEvidence
	ArtifactsSHA256, ConfigSHA256 string
}

type originalMockTimerVersionVerifier struct {
	target    hostbridge.MockTimerTarget
	originals []MockTimerVersionOriginal
}

// NewOriginalMockTimerVersionVerifier validates host-held originals and returns
// a verifier for the MockTimer version port. Every original must belong to the
// same exact reviewed target; original tag/message pairs must be unique; every
// digest and module manifest is checked before use. This does not read custody,
// prove possession of original bytes or authorize any effect.
func NewOriginalMockTimerVersionVerifier(originals []MockTimerVersionOriginal) (MockTimerVersionEvidenceVerifier, error) {
	if len(originals) == 0 {
		return nil, errMockTimerVersionOriginal
	}
	var target hostbridge.MockTimerTarget
	copied := make([]MockTimerVersionOriginal, 0, len(originals))
	seen := make(map[string]bool, len(originals))
	for i, original := range originals {
		canonical, ok := hostbridge.ResolveMockTimerTarget(original.Target.AccountID, original.Target.WorkerName)
		if !ok || canonical != original.Target {
			return nil, errMockTimerVersionOriginal
		}
		if i == 0 {
			target = original.Target
		} else if original.Target != target {
			return nil, errMockTimerVersionOriginal
		}
		if !mockTimerOriginalTag.MatchString(original.Tag) ||
			!mockTimerOriginalMessage.MatchString(original.Message) ||
			!journal.ValidDigest(original.ArtifactsSHA256) ||
			!journal.ValidDigest(original.ConfigSHA256) ||
			cloudflare.ValidateOriginalWorkerModules(original.MainModule, original.Modules) != nil {
			return nil, errMockTimerVersionOriginal
		}
		key := original.Tag + "\x00" + original.Message
		if seen[key] {
			return nil, errMockTimerVersionOriginal
		}
		seen[key] = true
		original.Modules = append([]cloudflare.WorkerModuleEvidence(nil), original.Modules...)
		copied = append(copied, original)
	}
	return &originalMockTimerVersionVerifier{target: target, originals: copied}, nil
}

// Target returns the single reviewed MockTimer target bound to these protected
// originals. The port requires it to equal the reviewed plan target.
func (v *originalMockTimerVersionVerifier) Target() hostbridge.MockTimerTarget {
	if v == nil {
		return hostbridge.MockTimerTarget{}
	}
	return v.target
}

func (v *originalMockTimerVersionVerifier) VerifyVersion(ctx context.Context,
	metadata cloudflare.VersionMetadata, artifact cloudflare.WorkerArtifactEvidence) (string, string, bool, error) {
	if v == nil || ctx == nil || ctx.Err() != nil ||
		!mockTimerVersionUUID.MatchString(metadata.ID) || artifact.VersionID != metadata.ID ||
		artifact.AccountID != v.target.AccountID || artifact.Worker != v.target.WorkerName ||
		!artifact.TagPresent || !artifact.MessagePresent ||
		metadata.Tag == "" || metadata.Message == "" ||
		artifact.Tag != metadata.Tag || artifact.Message != metadata.Message {
		return "", "", false, errMockTimerVersionOriginal
	}
	for _, original := range v.originals {
		if original.Tag != metadata.Tag || original.Message != metadata.Message {
			continue
		}
		if artifact.MainModule != original.MainModule ||
			!cloudflare.MatchOriginalWorkerModules(artifact, original.Modules) {
			return "", "", false, errMockTimerVersionOriginal
		}
		return original.ArtifactsSHA256, original.ConfigSHA256, true, nil
	}
	// No protected original matches this provider annotation pair; leave the
	// version unbound instead of synthesizing or guessing digests.
	return "", "", false, nil
}

var _ MockTimerVersionEvidenceVerifier = (*originalMockTimerVersionVerifier)(nil)
