// Design: docs/architecture/bgp/filter-irr.md -- the filter's config and lists, and every write of them
// Overview: filter_irr.go -- irrPlugin, whose mu guards what this file writes
// Related: stored.go -- the reader that calls readTargets and apply
// Related: snapshot.go -- what publishLocked builds
// Related: window.go -- the configurations that judge a route while a commit applies
// Related: members.go -- the members of listen ranges, whose AS numbers followLocked follows
// Related: readmission.go -- what handleConfigure warns about

package filter_irr

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// handleConfigure installs a configuration, at boot and on every applied or
// rolled-back reload. The new policies and lists are published under plug.mu in
// one swap, so a concurrent filter UPDATE reads the old state or the new one,
// never a mix. Inside a transaction the configuration it replaces keeps judging
// too, until the transaction completes (window.go). It reads and writes no store:
// the reader does, on its own worker, once the plugin has started.
func (plug *irrPlugin) handleConfigure(delivery irrDelivery) {
	cfg := parseIRRConfig(delivery.bgp)

	// All mutable plugin fields are published under plug.mu so a concurrent
	// `show bgp irr` or reader pass never reads a half-updated configure.
	plug.mu.Lock()
	alone := plug.window.step == windowIdle
	cfg = plug.window.install(cfg)
	plug.config = cfg
	plug.followLocked()
	judging, lists := plug.judgingLocked(), len(plug.datasets)
	plug.mu.Unlock()

	// A session keeps what it holds while it has an IRR reference, whichever
	// reference that is now. One that has none left, or a peer the config
	// dropped, has no list to be judged against again.
	plug.retainHeld(judging)
	for i := range cfg.Peers {
		cfg.Peers[i].readmission().warn()
	}
	for i := range cfg.Groups {
		cfg.Groups[i].readmission().warn()
	}

	// A reload reads the stored copies of the sets it newly names and tells
	// the irr plugin, which fetches at once a set it holds nothing for. An
	// UPDATE arriving for such a peer meanwhile is judged at once against no
	// list: its announced prefixes take the filter's on-error reject, are
	// held, and the readmitter asks the peer for them again once the list is
	// published (AC-5, AC-32). The first configure leaves this to OnStarted.
	plug.readAgain()
	// A session moved to a reference whose list is already here has prefixes to
	// ask for again, and no list will arrive to say so. Inside a transaction the
	// completion wakes the worker: the engine refuses it the peer rows before.
	if alone {
		plug.readmitAfterPublish()
	}

	// "peers" counts the peers ENROLLED for IRR filtering, not every BGP peer:
	// an operator reading this line is asking how much IRR work was set up.
	enrolledPeers := 0
	for i := range cfg.Peers {
		if cfg.Peers[i].enrolled() {
			enrolledPeers++
		}
	}
	logger().Debug("configured", "peers", enrolledPeers, "listen-ranges", len(cfg.Groups), "lists", lists)
}

// followLocked makes the members, the lists and the snapshot those of the
// configurations that judge a route now. A list is carried over by what it is the
// list of, never by the session that enforces it: a session moved to another set
// starts from that set's list, or from none, and every other session keeps its
// own. A list no judging configuration and no member names any more is dropped
// with its state. The caller MUST hold plug.mu for writing.
func (plug *irrPlugin) followLocked() {
	judging := plug.judgingLocked()
	following := plug.keepMembersLocked(judging)
	datasets := newDatasets(judging...)
	for _, member := range following {
		enroll(datasets, datasetRef{asn: member.asn})
	}
	for ref, running := range plug.datasets {
		if _, named := datasets[ref]; named {
			kept := *running
			datasets[ref] = &kept
		}
	}
	plug.datasets = datasets
	plug.countMembersLocked(len(following))
	plug.publishLocked()
}

// readAgain asks the reader for every list and for the interest key, once the
// plugin has started: before that no state RPC is served, and OnStarted asks.
func (plug *irrPlugin) readAgain() {
	plug.mu.RLock()
	started := plug.started
	plug.mu.RUnlock()
	if started && plug.reader != nil {
		plug.reader.readAll()
	}
}

// publishLocked publishes the judging configurations, the lists and the members as
// the snapshot the evaluator reads. Every writer of one of them calls it before
// releasing mu, so the snapshot never lags the state show bgp irr reports.
// The caller MUST hold plug.mu for writing.
func (plug *irrPlugin) publishLocked() {
	plug.snapshot.Store(snapshotOf(plug.judgingLocked(), plug.datasets, plug.memberMarksLocked()))
	// A list or a configuration that changed can be the one a peer waits for
	// (peer_waits.go).
	plug.waits.poke()
}

// copyKey names one stored copy: an AS-SET, and the server and digest its
// pointer carries.
type copyKey struct {
	asSet  string
	server string
	digest string
}

func copyKeyOf(asSet string, pointer store.Pointer) copyKey {
	return copyKey{asSet: asSet, server: pointer.Server, digest: pointer.Digest}
}

// readTargets captures, under mu, what the reader needs: the lists wanted
// selects, and every copy any state enforces now, so a pass that meets one of
// them again shares its list in place of compiling a second one. A list whose
// configured as-set cannot name a stored copy is left out: it never has one.
func (plug *irrPlugin) readTargets(wanted func(datasetRef) bool) ([]datasetRef, map[copyKey]storedCopy) {
	plug.mu.RLock()
	defer plug.mu.RUnlock()
	targets := make([]datasetRef, 0, len(plug.datasets))
	copies := make(map[copyKey]storedCopy, len(plug.datasets))
	for ref, st := range plug.datasets {
		if st.list != nil {
			copies[copyKeyOf(st.asSet, st.pointer)] = st.storedCopy
		}
		if st.keyErr != "" {
			continue
		}
		if wanted(ref) {
			targets = append(targets, ref)
		}
	}
	return targets, copies
}

// apply installs what the reader read and publishes it, in one swap under mu. A
// list a reload stopped naming while the reader read is left out: no session
// enforces it. It reports whether a list changed, so the readmitter checks what
// it holds.
func (plug *irrPlugin) apply(outcomes map[datasetRef]readOutcome) bool {
	plug.mu.Lock()
	changed := false
	var failures []readFailure
	for ref := range outcomes {
		outcome := outcomes[ref]
		st := plug.datasets[ref]
		if st == nil {
			continue
		}
		if outcome.err != nil {
			// A stored value exists and cannot be used: keep what is enforced
			// (AC-22) and say so.
			st.keep(outcome.err)
			failures = append(failures, readFailure{
				ref: ref, asSet: st.asSet, err: outcome.err, hasList: st.hasPrefixes(), peers: plug.config.peersOf(ref),
			})
			continue
		}
		before := st.list
		if outcome.notStored {
			st.drop(outcome.asSet, outcome.unconfirmed)
		} else {
			st.enforce(outcome.asSet, outcome.unconfirmed, outcome.stored)
		}
		changed = changed || st.list != before
	}
	plug.publishLocked()
	plug.mu.Unlock()
	for _, failure := range failures {
		failure.warn()
	}
	return changed
}

// readFailure is one list whose stored value apply could not use.
type readFailure struct {
	ref     datasetRef
	asSet   string
	err     error
	hasList bool
	peers   []string // the configured peers that enforce the list
}

func (f *readFailure) warn() {
	var peers textbuf.Buffer
	writePeerNames(&peers, f.peers)
	if f.hasList {
		logger().Warn("irr: a stored IRR list cannot be read, the list read before stays enforced",
			"reference", f.ref.String(), "as-set", f.asSet, "peers", peers.String(), "error", f.err,
			"code", codeIRRStoredCopyUnreadable, "fix", fixFetchAgain(f.asSet))
		return
	}
	logger().Warn("irr: an IRR prefix list cannot be read and no previous list is loaded; every prefix filtered by it is rejected",
		"reference", f.ref.String(), "as-set", f.asSet, "peers", peers.String(), "error", f.err,
		"code", codeIRRListMissing, "fix", fixShowBGPIRR)
}

// peersShownMax bounds the peers one message lists, so a large configuration
// cannot flood the operator's terminal.
const peersShownMax = 16

// writePeerNames writes at most peersShownMax names, then how many more there
// are.
func writePeerNames(b *textbuf.Buffer, names []string) {
	shown := names[:min(len(names), peersShownMax)]
	b.Str(strings.Join(shown, ", "))
	if more := len(names) - len(shown); more > 0 {
		b.Str(" and ").Int(int64(more)).Str(" more")
	}
}

// interest is what the filter tells the irr plugin it enforces: every AS-SET a
// policy names, and every AS number whose set PeeringDB chooses.
func (plug *irrPlugin) interest() store.Interest {
	plug.mu.RLock()
	defer plug.mu.RUnlock()
	in := store.Interest{ASSets: []string{}, ASNs: []uint32{}}
	for ref, st := range plug.datasets {
		if st.keyErr != "" {
			continue
		}
		if ref.asSet == "" {
			in.ASNs = append(in.ASNs, ref.asn)
			continue
		}
		in.ASSets = append(in.ASSets, ref.asSet)
	}
	slices.Sort(in.ASSets)
	slices.Sort(in.ASNs)
	return in
}

// heldLists serves the re-admission worker the list of every reference s has
// now (readmitSource). ready is false while a restore holds the cutover.
func (plug *irrPlugin) heldLists(s session) (lists []*irrPrefixList, ready bool) {
	epoch, allowed := plug.restore.Generation()
	// refuse-by-default: guards due -- the readmitter skips a session whose lists are unavailable while cutover is held
	if !allowed {
		return nil, false
	}
	plug.restore.Publish(epoch, func() { lists, ready = plug.snapshot.Load().lists(s) })
	return lists, ready
}

// retainHeld drops what a session none of the judging configurations filters holds.
func (plug *irrPlugin) retainHeld(judging []*irrConfig) {
	if plug.readmit != nil {
		plug.readmit.retain(heldRetentionOf(judging))
	}
}
