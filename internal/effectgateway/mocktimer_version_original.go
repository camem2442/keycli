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
// to that receipt, deployment config and pinned Production target.
type MockTimerVersionOriginal struct {
	Tag, Message                  string
	MainModule                    string
	Modules                       []cloudflare.WorkerModuleEvidence
	ArtifactsSHA256, ConfigSHA256 string
}

type originalMockTimerVersionVerifier struct {
	originals []MockTimerVersionOriginal
}

// NewOriginalMockTimerVersionVerifier validates host-held originals and returns
// a verifier for the MockTimer version port. Original tag/message pairs must be
// unique; every digest and module manifest is checked before use. This does not
// read custody, prove possession of original bytes or authorize any effect.
func NewOriginalMockTimerVersionVerifier(originals []MockTimerVersionOriginal) (MockTimerVersionEvidenceVerifier, error) {
	if len(originals) == 0 {
		return nil, errMockTimerVersionOriginal
	}
	copied := make([]MockTimerVersionOriginal, 0, len(originals))
	seen := make(map[string]bool, len(originals))
	for _, original := range originals {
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
	return &originalMockTimerVersionVerifier{originals: copied}, nil
}

func (v *originalMockTimerVersionVerifier) VerifyVersion(ctx context.Context,
	metadata cloudflare.VersionMetadata, artifact cloudflare.WorkerArtifactEvidence) (string, string, bool, error) {
	if v == nil || ctx == nil || ctx.Err() != nil ||
		!mockTimerVersionUUID.MatchString(metadata.ID) || artifact.VersionID != metadata.ID ||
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
