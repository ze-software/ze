// Design: docs/architecture/bgp/filter-irr.md -- one state per list the policies enforce
// Related: policy.go -- datasetRef, the key of a state
// Related: stored.go -- the reader that fills a state from the irr plugin's store

package filter_irr

import (
	"time"

	"github.com/ze-software/ze/internal/component/resolve/irr/store"
)

// storedCopy is one stored list as the filter enforces it. The list is never
// written after it is built, so every state, snapshot and pass that names the
// same stored copy shares it.
type storedCopy struct {
	list        *irrPrefixList // nil while nothing is stored
	pointer     store.Pointer
	checkedAt   time.Time
	refreshedAt time.Time
	v4Count     int
	v6Count     int
}

// datasetState is one list the configuration's policies enforce. The irr
// plugin fetches and stores it; the reader (stored.go) reads it in. Sessions of
// one AS number have one state for each set they enforce, and sessions of
// different AS numbers on one set share its state.
type datasetState struct {
	ref datasetRef
	// keyErr is why the configured as-set cannot name a stored copy: the state
	// then never has a list. Empty for every name the config verifier admits.
	keyErr string
	// asSet is the set enforced: the reference's, or the one its binding names,
	// empty before a binding is read. `show bgp irr` reports it.
	asSet string
	// unconfirmed is true while the binding was made without an answer from
	// PeeringDB, so asSet is AS<asn> for want of one.
	unconfirmed bool
	storedCopy
	// readErr is why the last read could not use a stored value: the list, if
	// any, is the copy read before. Empty when the list is current.
	readErr string
	// attempts counts completed reads. Zero means the first has not finished,
	// and doctor-bgp-irr-list-missing does not report the list yet.
	attempts uint64
	// lastOK is the last time a list with a prefix was loaded, kept across
	// clears and failed reads so doctor can report it.
	lastOK time.Time
}

func newDatasetState(ref datasetRef) *datasetState {
	st := &datasetState{ref: ref, asSet: ref.asSet}
	if ref.asSet == "" {
		return st
	}
	if _, err := store.ASSetName(ref.asSet); err != nil {
		st.keyErr = err.Error()
	}
	return st
}

// newDatasets builds the state, with no list yet, of every list the configs can
// name before a listen range has a member: each configured session's, and each set
// a listen range's chain or group names. followLocked adds the lists of members.
// Configure, completion and restore share it.
func newDatasets(configs ...*irrConfig) map[datasetRef]*datasetState {
	states := make(map[datasetRef]*datasetState)
	for _, cfg := range configs {
		for i := range cfg.Peers {
			peer := &cfg.Peers[i]
			for _, policy := range peer.Policies {
				if !policy.optedOut() {
					enroll(states, policy.dataset(peer.RemoteASN))
				}
			}
		}
		for i := range cfg.Groups {
			for _, policy := range cfg.Groups[i].Policies {
				// A set PeeringDB chooses for a member is known only from the AS
				// number in that member's OPEN.
				if policy.asSet != "" {
					enroll(states, datasetRef{asSet: policy.asSet})
				}
			}
		}
	}
	return states
}

// enroll gives ref a state, with no list yet, unless it has one.
func enroll(states map[datasetRef]*datasetState, ref datasetRef) {
	if _, enrolled := states[ref]; !enrolled {
		states[ref] = newDatasetState(ref)
	}
}

// hasPrefixes reports whether a list with at least one prefix is enforced. An
// empty list authorizes nothing, and is reported like a missing one.
func (st *datasetState) hasPrefixes() bool {
	if st.list == nil {
		return false
	}
	return len(st.list.entries) > 0
}

// problem is why the stored value cannot be used, empty when it can.
func (st *datasetState) problem() string {
	if st.keyErr != "" {
		return st.keyErr
	}
	return st.readErr
}

// enforce installs a copy the reader read for asSet.
func (st *datasetState) enforce(asSet string, unconfirmed bool, stored storedCopy) {
	st.asSet, st.unconfirmed, st.storedCopy = asSet, unconfirmed, stored
	st.readErr = ""
	st.attempts++
	if !st.hasPrefixes() {
		return
	}
	st.lastOK = st.checkedAt
	if st.lastOK.IsZero() {
		st.lastOK = time.Now().UTC()
	}
}

// drop records that nothing is stored: not fetched yet, or `clear irr` removed
// it. asSet is empty when no binding names a set either.
func (st *datasetState) drop(asSet string, unconfirmed bool) {
	if asSet != "" {
		st.asSet, st.unconfirmed = asSet, unconfirmed
	}
	st.storedCopy = storedCopy{}
	st.readErr = ""
	st.attempts++
}

// keep records that a stored value exists and cannot be used: what is enforced
// stays enforced.
func (st *datasetState) keep(err error) {
	st.readErr = err.Error()
	st.attempts++
}
