// Design: docs/architecture/storage-backends.md -- restore recovery follows the installed active stamp.

package storage

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/zefs"
)

// RestoreDurableState is the decision established from the installed active
// stamp and its durability barrier.
type RestoreDurableState uint8

const (
	RestoreDurableUnknown RestoreDurableState = iota
	RestoreDurablePrevious
	RestoreDurableCandidate
)

// LiveFilterRestore owns one staged candidate and its immutable captured
// view. Its coordinator uses short write guards around individual storage
// operations. Read and Lookup do not take a write guard or call into owners.
type LiveFilterRestore struct {
	target       Storage
	path         string
	stamp        string
	intent       restoreIntent
	selected     RestoreSelection
	captured     map[string]liveRestoreRecord
	ownerKeys    map[string][]string
	rebased      bool
	materialized bool
	settled      bool
}

type liveRestoreRecord struct {
	entry  restoreManifestEntry
	owners map[string]bool
}

// StageLiveFilterRestore stages the capture without looking at the target's
// current IRR generation or touching any active native filtering input.
func StageLiveFilterRestore(target Storage, path string, selected RestoreSelection, firewallBackend string) (*LiveFilterRestore, error) {
	if selected.name == "" {
		return nil, errors.New("live filter restore requires a validated saved input selection")
	}
	if !selected.HasFilterInputs() {
		return nil, errors.New("live filter restore has no saved input records")
	}
	var firewall *restoreFirewallIntent
	if firewallBackend != "" {
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return nil, err
		}
		firewall = &restoreFirewallIntent{Backend: firewallBackend, Receipt: hex.EncodeToString(nonce[:])}
	}
	guard, err := target.AcquireLock(path)
	if err != nil {
		return nil, err
	}
	if blob, ok := restoreBlobGuard(guard); ok {
		return nil, errors.Join(errors.New("live filter restore needs a daemon tree store; restore stopped ZeFS artifacts with ze data restore"), blob.release(blobReleaseDiscard))
	}
	intent, err := stageRestorePublication(target, guard, path, selected, false, firewall)
	if joined := errors.Join(err, guard.Release()); joined != nil {
		return nil, joined
	}
	captured := make(map[string]liveRestoreRecord, len(selected.inputs))
	for _, record := range selected.inputs {
		digest := contentDigest([]byte(record.key))
		view, exists := captured[digest]
		if !exists {
			view.entry = restoreManifestEntry{Owner: record.owner, Key: record.key, Digest: contentDigest(record.data), Size: len(record.data)}
			view.owners = make(map[string]bool)
			if writers := statestore.PluginKeyOwners(record.key); len(writers) == 1 {
				view.owners[writers[0]] = true
			}
		}
		view.owners[record.owner] = true
		captured[digest] = view
	}
	ownerKeys := make(map[string][]string)
	for _, record := range captured {
		for owner := range record.owners {
			if statestore.PluginKeyReadable(owner, record.entry.Key) {
				ownerKeys[owner] = append(ownerKeys[owner], record.entry.Key)
			}
		}
	}
	for _, keys := range ownerKeys {
		slices.Sort(keys)
	}
	return &LiveFilterRestore{target: target, path: path, stamp: intent.Stamp, intent: intent, selected: selected, captured: captured, ownerKeys: ownerKeys}, nil
}

// Stamp is the version which selects these captured inputs if accepted.
func (r *LiveFilterRestore) Stamp() string { return r.stamp }

// FirewallReceipt identifies this live intent in its backend's kernel state.
func (r *LiveFilterRestore) FirewallReceipt() string {
	if r.intent.Firewall == nil {
		return ""
	}
	return r.intent.Firewall.Receipt
}

// CheckCandidate confirms that the staged version and pointer still belong
// to this restore before the reload consumes its pre-parsed candidate.
func (r *LiveFilterRestore) CheckCandidate() error {
	return r.withGuard(func(g WriteGuard) error {
		stamp, found, err := readPointerLocked(r.target, g, r.path, pointerCandidate)
		if err != nil {
			return err
		}
		if !found {
			return errors.New("pending candidate is missing for the filter restore")
		}
		if stamp != r.stamp {
			return errors.New("pending candidate no longer belongs to the filter restore")
		}
		_, err = readRestoreCandidate(r.target, g, r.path, r.intent)
		return err
	})
}

// RefusePendingFilterRestore prevents an ordinary live reload from borrowing
// a staged filter candidate or inadvertently mutating its active owners.
func RefusePendingFilterRestore(target Storage, path string) error {
	g, err := target.AcquireLock(path)
	if err != nil {
		return err
	}
	err = refuseConfigIntentLocked(g, zefs.KeyConfigRestoreIntent.Key(), "filter restore")
	return errors.Join(err, g.Release())
}

// FilterOwners returns every captured value's reader and writer, in a stable
// order. The reload enrolls all of them even when the config text is unchanged.
func (s RestoreSelection) FilterOwners() ([]string, error) {
	owners := make(map[string]bool)
	for _, record := range s.inputs {
		owners[record.owner] = true
		writers := statestore.PluginKeyOwners(record.key)
		if len(writers) != 1 {
			return nil, fmt.Errorf("filter record %q needs one state writer, found %v", record.key, writers)
		}
		owners[writers[0]] = true
	}
	return slices.Sorted(maps.Keys(owners)), nil
}

// FilterPublishers names the native writers whose pending requests must drain
// before the destination generations can be planned.
func (s RestoreSelection) FilterPublishers() []string {
	writers := make(map[string]bool)
	for _, record := range s.inputs {
		for _, owner := range statestore.PluginKeyOwners(record.key) {
			writers[owner] = true
		}
	}
	return slices.Sorted(maps.Keys(writers))
}

// Lookup reads one saved record from the durable staged content object. The
// caller also checks the requesting plugin's captured process and connection.
func (r *LiveFilterRestore) Lookup(owner, digest string) (string, []byte, bool, error) {
	record, ok := r.captured[digest]
	if !ok {
		return "", nil, false, nil
	}
	if !record.owners[owner] {
		return "", nil, false, nil
	}
	if !statestore.PluginKeyReadable(owner, record.entry.Key) {
		return "", nil, false, nil
	}
	data, err := record.entry.readValue(r.target.ReadKey, r.stamp)
	return record.entry.Key, data, err == nil, err
}

// Read serves the same view to the daemon's registered firewall builders.
func (r *LiveFilterRestore) Read(owner, original string) ([]byte, bool, error) {
	key, data, found, err := r.Lookup(owner, contentDigest([]byte(original)))
	if found && key != original {
		return nil, false, fmt.Errorf("filter restore record %q does not match %q", key, original)
	}
	return data, found, err
}

// KeysPage supplies the bounded set of original records this owner can read
// from the immutable capture. It never lists destination-native records.
func (r *LiveFilterRestore) KeysPage(owner string, page int) ([]byte, bool, error) {
	// A 512-byte state key cannot exceed the default 1 MiB state value bound
	// in this encoding, even at the maximum number of keys per page.
	const pageSize = 1024
	keys := r.ownerKeys[owner]
	if page < 0 {
		return nil, false, errors.New("invalid negative filter restore key page")
	}
	if page > len(keys)/pageSize {
		return nil, false, nil
	}
	if page*pageSize >= len(keys) {
		return nil, false, nil
	}
	start := page * pageSize
	value, err := json.Marshal(keys[start:min(start+pageSize, len(keys))])
	return value, err == nil, err
}

// Rebase plans native generations while all participating refresh publishers
// are frozen. The active stamp still selects the previous policy if this
// operation stops between writing the private manifest and its intent.
func (r *LiveFilterRestore) Rebase() error {
	return r.withGuard(func(g WriteGuard) error {
		native, err := prepareRestoreNativeInputs(g, r.selected.inputs)
		if err != nil {
			return err
		}
		objects, err := buildRestoreObjects(r.intent.Stamp, r.selected.inputs, native)
		if err != nil {
			return err
		}
		if err := objects.write(g, r.intent.Stamp); err != nil {
			return err
		}
		intent := r.intent
		intent.ManifestDigest = contentDigest(objects.manifest)
		encoded, err := json.Marshal(intent)
		if err != nil {
			return err
		}
		if err := g.WriteKey(zefs.KeyConfigRestoreIntent.Key(), encoded); err != nil {
			return err
		}
		r.rebased = true
		r.intent = intent
		return nil
	})
}

// Publish selects and materializes this restore, leaving the intent available
// until owner completion. An installed stamp whose durability could not be
// confirmed returns RestoreDurableUnknown and never authorizes compensation.
func (r *LiveFilterRestore) Publish() (state RestoreDurableState, result error) {
	if !r.rebased {
		return RestoreDurablePrevious, errors.New("saved inputs were not rebased under the refresh fence")
	}
	result = r.withGuard(func(g WriteGuard) error {
		candidate, err := readRestoreCandidate(r.target, g, r.path, r.intent)
		if err != nil {
			return err
		}
		if _, err := checkRestoreLooseFile(r.target, r.intent, candidate); err != nil {
			state = RestoreDurablePrevious
			return err
		}
		state, err = r.resolve(g)
		if err != nil {
			return err
		}
		if state == RestoreDurableCandidate {
			return r.materialize(g, candidate)
		}
		writeErr := selectActiveVersionLocked(r.target, g, r.path, r.intent.Stamp, r.intent.AdoptedRollback)
		state, err = r.resolve(g)
		if state == RestoreDurableCandidate {
			return r.materialize(g, candidate)
		}
		if writeErr == nil && err == nil {
			err = errors.New("active version remained unchanged after publishing the restore")
		}
		return errors.Join(writeErr, err)
	})
	if result != nil && state != RestoreDurablePrevious {
		result = restoreRecoveryError(r.path, result)
	}
	return state, result
}

// Resolve reports the durable selection without retrying a candidate write.
// If the candidate won, Resolve also finishes installing its native records.
func (r *LiveFilterRestore) Resolve() (state RestoreDurableState, result error) {
	result = r.withGuard(func(g WriteGuard) error {
		var err error
		state, err = r.resolve(g)
		if err != nil {
			return err
		}
		if state == RestoreDurablePrevious {
			return nil
		}
		candidate, err := readRestoreCandidate(r.target, g, r.path, r.intent)
		if err != nil {
			return err
		}
		return r.materialize(g, candidate)
	})
	return state, restoreRecoveryError(r.path, result)
}

func (r *LiveFilterRestore) materialize(g WriteGuard, candidate []byte) error {
	if r.materialized {
		return nil
	}
	if err := settleSelectedRestore(r.target, g, r.path, r.intent, candidate); err != nil {
		return err
	}
	r.materialized = true
	return nil
}

func (r *LiveFilterRestore) resolve(g WriteGuard) (RestoreDurableState, error) {
	active, _, err := readPointerLocked(r.target, g, r.path, pointerActive)
	if err != nil {
		return RestoreDurableUnknown, err
	}
	switch active {
	case r.intent.Stamp:
		if err := syncRestoreActivePointer(r.target, r.path); err != nil {
			return RestoreDurableUnknown, err
		}
		return RestoreDurableCandidate, nil
	case r.intent.PreviousActive:
		return RestoreDurablePrevious, nil
	default:
		return RestoreDurableUnknown, fmt.Errorf("active version %q matches neither side of restore %q", active, r.intent.Stamp)
	}
}

// Settle retires the owned intent after the runtime acknowledges the selected
// policy, or withdraws only this restore's candidate when the old stamp won.
func (r *LiveFilterRestore) Settle() error {
	if r.settled {
		return nil
	}
	err := r.withGuard(func(g WriteGuard) error {
		if r.materialized {
			state, err := r.resolve(g)
			if err != nil {
				return err
			}
			if state != RestoreDurableCandidate {
				return errors.New("the active restore selection changed after materialization")
			}
			// Owners have acknowledged the candidate and may already have
			// published a fresh generation. Retirement must not rewrite it.
			return retireRestoreIntent(g, r.stamp)
		}
		return recoverRestoreIntent(r.target, g, r.path, r.intent)
	})
	if err == nil {
		r.settled = true
	}
	return restoreRecoveryError(r.path, err)
}

func (r *LiveFilterRestore) withGuard(use func(WriteGuard) error) error {
	g, err := r.target.AcquireLock(r.path)
	if err != nil {
		return err
	}
	data, exists, err := readAdmissionKeyLocked(g, zefs.KeyConfigRestoreIntent.Key())
	if err == nil {
		intent, decodeErr := decodeRestoreIntent(data, r.path)
		switch {
		case !exists:
			err = errors.New("filter restore publication intent is missing")
		case decodeErr != nil:
			err = decodeErr
		case intent.Stamp != r.intent.Stamp:
			err = errors.New("filter restore no longer owns its publication intent")
		default:
			err = use(g)
		}
	}
	return errors.Join(err, g.Release())
}
