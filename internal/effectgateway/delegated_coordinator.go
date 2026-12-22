package effectgateway

// Durable local coordinator for the delegated MockTimer release host. It owns
// the reservation identity and one-shot consume state for the two fixed Worker
// version operations. It is a separate delegated-release authority, not the
// workspace-infra Goal/Claim/Grant Authority and not a provider adapter.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sync"
	"time"

	"github.com/camem2442/keycli/internal/delivery/journal"
	"github.com/camem2442/keycli/internal/hostbridge"
	"golang.org/x/sys/unix"
)

const delegatedReservationLifetime = 55 * time.Second

var errDelegatedCoordinator = errors.New("delegated release coordinator unavailable")

type DelegatedReleaseCoordinatorOptions struct {
	Root          string
	SubjectSHA256 string
	Holder        string
	VersionPlan   []byte
	Now           func() time.Time
}

type DelegatedReleaseCoordinator struct {
	root               string
	now                func() time.Time
	previousVersionID  string
	upload, activation ReleaseEffectBinding
	mu                 sync.Mutex
}

type releaseCoordinatorRecord struct {
	Reservation ReleaseReservation `json:"reservation"`
	Consumed    bool               `json:"consumed"`
	ConsumedAt  *time.Time         `json:"consumedAt,omitempty"`
}

// NewDelegatedReleaseCoordinator pins the exact subject, holder and version
// plan. The protected coordinator root is created owner-only if absent.
func NewDelegatedReleaseCoordinator(opts DelegatedReleaseCoordinatorOptions) (*DelegatedReleaseCoordinator, error) {
	up, err := hostbridge.ReviewMockTimerVersionPlan(opts.VersionPlan, hostbridge.MockTimerUpload)
	if err != nil {
		return nil, errDelegatedCoordinator
	}
	ac, err := hostbridge.ReviewMockTimerVersionPlan(opts.VersionPlan, hostbridge.MockTimerActivate)
	if err != nil || up.Target != hostbridge.MockTimerProductionTarget || ac.Target != up.Target ||
		up.PlanDigest != ac.PlanDigest || up.ResourceDigest != ac.ResourceDigest ||
		up.MutationID == ac.MutationID || up.TargetDigest == ac.TargetDigest ||
		!journal.ValidDigest(opts.SubjectSHA256) || !releaseJournalID.MatchString(opts.Holder) ||
		!mockTimerVersionUUID.MatchString(up.PreviousVersionID) {
		return nil, errDelegatedCoordinator
	}
	dir, err := openOperationalDirectory(opts.Root, true)
	if err != nil {
		return nil, errDelegatedCoordinator
	}
	lock, err := openOperationalFile(dir, "lock", unix.O_RDWR|unix.O_CREAT)
	if err == nil && unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB) == nil {
		err = bindDelegatedCoordinatorIdentity(opts.Root, dir, coordinatorIdentity{
			Schema: "keycli-delegated-release-coordinator/v1", SubjectSHA256: opts.SubjectSHA256,
			Holder: opts.Holder, PlanDigest: up.PlanDigest, ResourceDigest: up.ResourceDigest,
			UploadMutationID: up.MutationID, ActivationMutation: ac.MutationID,
			PreviousVersionID: up.PreviousVersionID,
		})
		_ = unix.Flock(int(lock.Fd()), unix.LOCK_UN)
	} else if err == nil {
		err = errDelegatedCoordinator
	}
	if lock != nil {
		_ = lock.Close()
	}
	syncErr := dir.Sync()
	_ = dir.Close()
	if err != nil || syncErr != nil {
		return nil, errDelegatedCoordinator
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	base := ReleaseEffectBinding{
		SubjectSHA256: opts.SubjectSHA256, Head: up.SourceRevision, Holder: opts.Holder,
		PlanDigest: up.PlanDigest, ResourceDigest: up.ResourceDigest,
	}
	upload := base
	upload.Operation = hostbridge.MockTimerUpload
	upload.MutationID = up.MutationID
	upload.TargetDigest = up.TargetDigest
	activation := base
	activation.Operation = hostbridge.MockTimerActivate
	activation.MutationID = ac.MutationID
	activation.TargetDigest = ac.TargetDigest
	return &DelegatedReleaseCoordinator{
		root: opts.Root, now: now, previousVersionID: up.PreviousVersionID,
		upload: upload, activation: activation,
	}, nil
}

type coordinatorIdentity struct {
	Schema             string `json:"schema"`
	SubjectSHA256      string `json:"subjectSha256"`
	Holder             string `json:"holder"`
	PlanDigest         string `json:"planDigest"`
	ResourceDigest     string `json:"resourceDigest"`
	UploadMutationID   string `json:"uploadMutationId"`
	ActivationMutation string `json:"activationMutationId"`
	PreviousVersionID  string `json:"previousVersionId"`
}

func bindDelegatedCoordinatorIdentity(root string, dir *os.File, want coordinatorIdentity) error {
	const name = "identity.json"
	file, err := openOperationalFile(dir, name, unix.O_RDONLY)
	if errors.Is(err, os.ErrNotExist) {
		raw, marshalErr := json.Marshal(want)
		if marshalErr != nil {
			return errDelegatedCoordinator
		}
		return writeDelegatedReleaseMetadata(root, name, raw, false)
	}
	if err != nil {
		return errDelegatedCoordinator
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, 4097))
	if err != nil || len(raw) == 0 || len(raw) > 4096 {
		return errDelegatedCoordinator
	}
	var got coordinatorIdentity
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&got) != nil || dec.Decode(&struct{}{}) != io.EOF || got != want {
		return errDelegatedCoordinator
	}
	return nil
}

func (c *DelegatedReleaseCoordinator) matches(binding ReleaseEffectBinding) bool {
	if c == nil || binding.SubjectSHA256 != c.upload.SubjectSHA256 ||
		binding.Head != c.upload.Head || binding.Holder != c.upload.Holder ||
		binding.PlanDigest != c.upload.PlanDigest || binding.ResourceDigest != c.upload.ResourceDigest {
		return false
	}
	switch binding.Operation {
	case hostbridge.MockTimerUpload:
		return binding.MutationID == c.upload.MutationID && binding.TargetDigest == c.upload.TargetDigest &&
			binding.VersionID == ""
	case hostbridge.MockTimerActivate:
		if binding.MutationID != c.activation.MutationID || binding.TargetDigest != c.activation.TargetDigest {
			return false
		}
		return binding.VersionID == "" ||
			(mockTimerVersionUUID.MatchString(binding.VersionID) && binding.VersionID != c.previousVersionID)
	default:
		return false
	}
}

func (c *DelegatedReleaseCoordinator) recordName(mutationID string) (string, bool) {
	if mutationID == c.upload.MutationID || mutationID == c.activation.MutationID {
		return mutationID + ".json", true
	}
	return "", false
}

func (c *DelegatedReleaseCoordinator) withLock(ctx context.Context, run func(*os.File, time.Time) error) error {
	if c == nil || ctx == nil || ctx.Err() != nil {
		return errDelegatedCoordinator
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	dir, err := openOperationalDirectory(c.root, false)
	if err != nil {
		return errDelegatedCoordinator
	}
	defer dir.Close()
	lock, err := openOperationalFile(dir, "lock", unix.O_RDWR|unix.O_CREAT)
	if err != nil {
		return errDelegatedCoordinator
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return errDelegatedCoordinator
	}
	defer func() { _ = unix.Flock(int(lock.Fd()), unix.LOCK_UN) }()
	if ctx.Err() != nil {
		return errDelegatedCoordinator
	}
	return run(dir, c.now().UTC())
}

func (c *DelegatedReleaseCoordinator) load(dir *os.File, name string) (releaseCoordinatorRecord, bool, error) {
	file, err := openOperationalFile(dir, name, unix.O_RDONLY)
	if errors.Is(err, os.ErrNotExist) {
		return releaseCoordinatorRecord{}, false, nil
	}
	if err != nil {
		return releaseCoordinatorRecord{}, false, errDelegatedCoordinator
	}
	defer file.Close()
	var st unix.Stat_t
	if unix.Fstat(int(file.Fd()), &st) != nil || st.Size <= 0 || st.Size > 64<<10 {
		return releaseCoordinatorRecord{}, false, errDelegatedCoordinator
	}
	raw, err := io.ReadAll(io.LimitReader(file, (64<<10)+1))
	if err != nil || len(raw) > 64<<10 {
		return releaseCoordinatorRecord{}, false, errDelegatedCoordinator
	}
	var record releaseCoordinatorRecord
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&record) != nil || dec.Decode(&struct{}{}) != io.EOF {
		return releaseCoordinatorRecord{}, false, errDelegatedCoordinator
	}
	if !c.matches(record.Reservation.ReleaseEffectBinding) ||
		!releaseJournalID.MatchString(record.Reservation.JournalID) ||
		record.Reservation.ObservedAt.IsZero() || record.Reservation.ExpiresAt <= 0 ||
		(record.Consumed && (record.ConsumedAt == nil || record.ConsumedAt.IsZero())) ||
		(!record.Consumed && record.ConsumedAt != nil) {
		return releaseCoordinatorRecord{}, false, errDelegatedCoordinator
	}
	return record, true, nil
}

func (c *DelegatedReleaseCoordinator) save(dir *os.File, name string, record releaseCoordinatorRecord) error {
	raw, err := json.Marshal(record)
	if err != nil || len(raw) > 64<<10 {
		return errDelegatedCoordinator
	}
	if writeDelegatedReleaseMetadata(c.root, name, raw, true) != nil {
		return errDelegatedCoordinator
	}
	_ = dir
	return nil
}

func (c *DelegatedReleaseCoordinator) Check(ctx context.Context, binding ReleaseEffectBinding) (ReleaseReservation, error) {
	if !c.matches(binding) {
		return ReleaseReservation{}, errDelegatedCoordinator
	}
	name, ok := c.recordName(binding.MutationID)
	if !ok {
		return ReleaseReservation{}, errDelegatedCoordinator
	}
	var result ReleaseReservation
	err := c.withLock(ctx, func(dir *os.File, now time.Time) error {
		record, exists, err := c.load(dir, name)
		if err != nil {
			return err
		}
		if exists {
			stored := record.Reservation
			if record.Consumed || stored.ReleaseEffectBinding.SubjectSHA256 != binding.SubjectSHA256 ||
				stored.ReleaseEffectBinding.Head != binding.Head || stored.ReleaseEffectBinding.Holder != binding.Holder ||
				stored.ReleaseEffectBinding.Operation != binding.Operation ||
				stored.ReleaseEffectBinding.PlanDigest != binding.PlanDigest ||
				stored.ReleaseEffectBinding.MutationID != binding.MutationID ||
				stored.ReleaseEffectBinding.ResourceDigest != binding.ResourceDigest ||
				stored.ReleaseEffectBinding.TargetDigest != binding.TargetDigest ||
				(stored.ReleaseEffectBinding.VersionID != "" && stored.ReleaseEffectBinding.VersionID != binding.VersionID) {
				return errDelegatedCoordinator
			}
			if stored.ReleaseEffectBinding.VersionID == "" && binding.VersionID != "" {
				stored.ReleaseEffectBinding.VersionID = binding.VersionID
			}
			stored.ObservedAt = now
			stored.ExpiresAt = now.Add(delegatedReservationLifetime).UnixMilli()
			record.Reservation = stored
			if err := c.save(dir, name, record); err != nil {
				return err
			}
			result = stored
			return nil
		}
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return errDelegatedCoordinator
		}
		reservation := ReleaseReservation{
			ReleaseEffectBinding: binding,
			JournalID:            "release-" + hex.EncodeToString(nonce[:]),
			ObservedAt:           now,
			ExpiresAt:            now.Add(delegatedReservationLifetime).UnixMilli(),
		}
		record = releaseCoordinatorRecord{Reservation: reservation}
		if err := c.save(dir, name, record); err != nil {
			return err
		}
		result = reservation
		return nil
	})
	if err != nil {
		return ReleaseReservation{}, errDelegatedCoordinator
	}
	return result, nil
}

func (c *DelegatedReleaseCoordinator) Consume(ctx context.Context, reservation ReleaseReservation) error {
	if !c.matches(reservation.ReleaseEffectBinding) || !releaseJournalID.MatchString(reservation.JournalID) {
		return errDelegatedCoordinator
	}
	name, ok := c.recordName(reservation.MutationID)
	if !ok {
		return errDelegatedCoordinator
	}
	return c.withLock(ctx, func(dir *os.File, now time.Time) error {
		record, exists, err := c.load(dir, name)
		if err != nil || !exists || record.Consumed {
			return errDelegatedCoordinator
		}
		stored := record.Reservation
		if stored.ReleaseEffectBinding != reservation.ReleaseEffectBinding ||
			stored.JournalID != reservation.JournalID ||
			!stored.ObservedAt.Equal(reservation.ObservedAt) || stored.ExpiresAt != reservation.ExpiresAt ||
			!currentReservation(reservation) {
			return errDelegatedCoordinator
		}
		at := now
		record.Consumed = true
		record.ConsumedAt = &at
		return c.save(dir, name, record)
	})
}

func (c *DelegatedReleaseCoordinator) CheckRecovery(ctx context.Context, reservation ReleaseReservation) error {
	if !c.matches(reservation.ReleaseEffectBinding) || !releaseJournalID.MatchString(reservation.JournalID) {
		return errDelegatedCoordinator
	}
	name, ok := c.recordName(reservation.MutationID)
	if !ok {
		return errDelegatedCoordinator
	}
	return c.withLock(ctx, func(dir *os.File, _ time.Time) error {
		record, exists, err := c.load(dir, name)
		if err != nil || !exists {
			return errDelegatedCoordinator
		}
		stored := record.Reservation
		if stored.ReleaseEffectBinding != reservation.ReleaseEffectBinding ||
			stored.JournalID != reservation.JournalID ||
			!stored.ObservedAt.Equal(reservation.ObservedAt) || stored.ExpiresAt != reservation.ExpiresAt {
			return errDelegatedCoordinator
		}
		return nil
	})
}

var _ WorkerReleaseCoordinator = (*DelegatedReleaseCoordinator)(nil)
