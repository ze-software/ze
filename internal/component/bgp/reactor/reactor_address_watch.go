// Design: docs/architecture/bgp/interface-event-reactions.md -- BGP reactions to interface address changes
// RFC: standards/rfc/short/rfc2545.md — the Section 3 connected subnets follow the address table
// Overview: reactor.go — Reactor struct and lifecycle
// Related: reactor_iface.go — handleAddressAdded, handleAddressRemoved and refreshPeerLinkScopes, what a change runs
// Related: reactor_table_watch.go — superviseTableWatch, which keeps the watch open
// Related: local_addresses.go -- announceChangedAddresses, which tells bgp-rib of a change

package reactor

import (
	"context"
	"errors"
	"maps"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/core/network"
)

// watchAddressTable is the watch addressWatchWorker starts. It is
// network.WatchAddresses; a test replaces it and restores it in t.Cleanup,
// because the watcher registry is a one-shot slot filled by the kernel
// backend's init().
var watchAddressTable = network.WatchAddresses

// readAddressTable is the address table read a watch signal repeats for the
// default instance. It is network.InterfacePrefixes, the read
// refreshPeerLinkScopes makes too; a test replaces it and restores it in
// t.Cleanup.
var readAddressTable = network.InterfacePrefixes

// readAddressTableInInstance reads the interface address table scoped to
// instance. For the default instance ("") it delegates to readAddressTable so
// existing default-instance tests keep working.
var readAddressTableInInstance = func(instance string) ([]netip.Prefix, error) {
	if canonicalInstance(instance) == "" {
		return readAddressTable()
	}
	return network.InterfacePrefixesInInstance(instance)
}

// waitAddressWatch is the wait between two address watch starts. It is
// waitTableWatchRetry; a test replaces it to skip the delay, and restores it
// in t.Cleanup.
var waitAddressWatch = waitTableWatchRetry

// errAddressWatchEnded is the reason of a watch that closed its channel while
// the reactor ran: its kernel subscription failed. The worker starts a new one
// after a delay.
var errAddressWatchEnded = errors.New("the interface address watch ended; ze starts it again")

// startAddressWatch opens the address watch and reads the table it watches,
// then hands both to addressWatchWorker on the reactor's wait group. The watch
// opens BEFORE the read, so an address that moves after the read is a signal
// the worker sees, and both happen before the listeners start, so an address
// removed while they start still stops its listener. MUST be called after
// r.ctx is set and before the listeners start, from StartWithContext.
//
// The watch needs no event bus and no interface config: a BGP-only config has
// no interface monitor, and the reactor still owes a listener to an address
// added after start and RFC 2545 Section 3's condition against the subnets the
// host holds now.
func (r *Reactor) startAddressWatch() {
	ctx := r.ctx
	changes, err := watchAddressTable(ctx)
	table := &addressSync{r: r}
	// The table is recorded even when the watch could not open: the
	// listeners are built against it, and the worker's first successful watch
	// then applies what changed during the outage instead of recording it.
	table.record()
	r.wg.Go(func() { r.addressWatchWorker(ctx, table, changes, err) })
}

// addressWatchWorker is the long-lived worker that applies each change of the
// kernel address table: a listener for a peer's local address that appeared,
// the end of the listener for one that went away, and RFC 2545 Section 3's
// condition re-settled for every live peer. A signal names no address, so the
// worker reads the table whole and compares it with the one it last applied
// (addressSync). superviseTableWatch keeps the watch open and starts it again
// after a failure; changes and err are the first start's answer.
func (r *Reactor) addressWatchWorker(ctx context.Context, table *addressSync, changes <-chan struct{}, err error) {
	var published *neighborWatchState
	defer func() { r.addressWatch.CompareAndSwap(published, nil) }()
	status := addressWatchStatusUnknown
	r.superviseTableWatch(ctx, tableWatch{
		start: watchAddressTable,
		wait:  waitAddressWatch,
		ended: errAddressWatchEnded,
		running: func() {
			if status != addressWatchStatusRunning {
				reactorLogger().Info("watching the kernel interface address table for BGP listeners and RFC 2545 connected subnets")
			}
			published = &neighborWatchState{status: neighborWatchRunning}
			r.addressWatch.Store(published)
			status = addressWatchStatusRunning
			// The table may have moved while no watch ran.
			table.apply()
		},
		changed: table.apply,
		wake:    r.addressAwaited,
		stopped: func(err error) {
			published = &neighborWatchState{status: neighborWatchStopped, err: err}
			r.addressWatch.Store(published)
			if status != addressWatchStatusStopped {
				reactorLogger().Warn("the kernel interface address table is not watched: an address added after start gets no BGP listener, and RFC 2545 next hops are judged against the subnets read at session establishment and reload",
					"code", codeDoctorBGPAddressWatchStopped, "error", err, "remedy", addressWatchRemedy(err), "fix", addressWatchFix(err))
			}
			status = addressWatchStatusStopped
		},
	}, changes, err)
}

// addressWatchStatus is what addressWatchWorker last logged, so a retry that
// fails the same way logs nothing new. The zero value is unknown: nothing was
// logged yet.
type addressWatchStatus uint8

const (
	addressWatchStatusUnknown addressWatchStatus = iota
	addressWatchStatusRunning
	addressWatchStatusStopped
)

// addressWatchFix is the command that inspects the failed backend.
func addressWatchFix(err error) string {
	if errors.Is(err, network.ErrAddressWatchNotRegistered) {
		return "ze show interface | summary"
	}
	return reactorLogInspection
}

func addressWatchRemedy(err error) string {
	if errors.Is(err, network.ErrAddressWatchNotRegistered) {
		return "run ze on Linux, where the kernel interface backend watches the address table; on another platform restart the BGP sessions after an address change"
	}
	return "none if the watch starts again, which ze logs; if this repeats, look for the netlink error ze logged just before this line, and for kernel messages with: dmesg | grep -i netlink"
}

// instanceAddressSync holds the address table addressWatchWorker last applied
// for one network instance.
type instanceAddressSync struct {
	// applied is every local address the worker has acted on in this instance.
	applied map[netip.Addr]struct{}
	// prefixes is the table as last read in this instance, host bits and
	// lengths kept, so a change of prefix length alone re-settles connected
	// subnets.
	prefixes []netip.Prefix
}

// addressSync holds the per-instance address tables addressWatchWorker last
// applied. Only that worker reads or writes it once startAddressWatch handed
// it over, so it needs no lock.
//
// applied aliases the default instance's applied map so single-instance callers
// and tests can inspect the default table directly.
type addressSync struct {
	r          *Reactor
	applied    map[netip.Addr]struct{}
	byInstance map[string]*instanceAddressSync
}

func (s *addressSync) stateFor(inst string) *instanceAddressSync {
	if s.byInstance == nil {
		s.byInstance = make(map[string]*instanceAddressSync)
	}
	st := s.byInstance[inst]
	if st == nil {
		st = &instanceAddressSync{}
		s.byInstance[inst] = st
	}
	return st
}

// apply reads the per-instance address tables for every active network
// instance and acts on what changed since the last read: each address that
// went away, one re-settling of every live peer's link scope when any
// instance's table differs, each address that appeared, waking dormant peers
// across all instances, and one announcement of the addresses to bgp-rib. MUST be
// called without r.mu held.
func (s *addressSync) apply() {
	awaitedByInst := s.r.awaitedAddressesByInstance()
	instances := s.r.activeInstances()

	activeSet := make(map[string]struct{}, len(instances))
	for _, inst := range instances {
		activeSet[inst] = struct{}{}
	}
	for inst := range s.byInstance {
		if _, ok := activeSet[inst]; !ok {
			delete(s.byInstance, inst)
		}
	}

	type instRead struct {
		inst    string
		st      *instanceAddressSync
		current map[netip.Addr]struct{}
	}
	byInstance, _ := s.r.readAddressTablePass(instances)
	reads := make([]instRead, 0, len(instances))
	anyChanged := false
	anyRead := false
	announce := false // A table differs, or an instance is read for the first time.

	for _, inst := range instances {
		prefixes, ok := byInstance[inst]
		if !ok {
			continue
		}
		anyRead = true
		st := s.stateFor(inst)
		current := addressSet(prefixes)
		if st.applied == nil {
			announce = true
			st.prefixes = prefixes
			st.applied = maps.Clone(current)
			if inst == "" {
				s.applied = st.applied
			}
		}
		for addr := range st.applied {
			if _, present := current[addr]; present {
				continue
			}
			delete(st.applied, addr)
			s.r.handleAddressRemovedInInstance(inst, addr)
		}
		if !slices.Equal(st.prefixes, prefixes) {
			st.prefixes = prefixes
			anyChanged = true
			announce = true
		}
		reads = append(reads, instRead{inst: inst, st: st, current: current})
	}
	if !anyRead {
		return
	}
	// RFC 2545 Section 3: an address added or removed changes which subnets
	// this host is attached to in that instance, so the condition is re-settled
	// before a listener accepts a session.
	if anyChanged {
		s.r.refreshPeerLinkScopes()
	}
	for _, rd := range reads {
		awaited := awaitedByInst[rd.inst]
		for addr := range awaited {
			delete(rd.st.applied, addr.Unmap())
		}
		for addr := range rd.current {
			if _, known := rd.st.applied[addr]; known {
				continue
			}
			if s.r.handleAddressAddedInInstance(rd.inst, addr) {
				rd.st.applied[addr] = struct{}{}
			}
		}
		// The table has no zones, so an address with one never matches it above.
		for addr := range awaited {
			if addr.Zone() == "" {
				continue
			}
			if _, present := rd.current[addr.WithZone("")]; present {
				s.r.handleAddressAddedInInstance(rd.inst, addr)
			}
		}
	}
	s.r.wakeAddressWaits()
	// Last, because a full queue of bgp-rib holds the send up, and no listener of a
	// new address may wait for that.
	if announce || s.r.localAddressesRetryNeeded() {
		s.r.announceChangedAddresses()
	}
}

// wakeAddressWaits makes every peer without an Established session across all
// network instances ask about its local address. An Established session is left
// alone: the loss of its address ends it through its own timers. MUST be called
// without r.mu held.
func (r *Reactor) wakeAddressWaits() {
	r.mu.RLock()
	defer r.mu.RUnlock()
	r.forEachPeerLocked(func(_ peerKey, peer *Peer) {
		if peer.State() != PeerStateEstablished {
			peer.wakeAddress()
		}
	})
}

// record makes the first read, on which the listeners of the start are built:
// startAddressWatch calls it before they start, with r.mu held (respecting
// mu -> addressTableReadMu), and acts on nothing.
func (s *addressSync) record() {
	instances := s.r.activeInstancesLocked()
	byInstance, _ := s.r.readAddressTablePass(instances)
	for _, inst := range instances {
		prefixes, ok := byInstance[inst]
		if !ok {
			continue
		}
		st := s.stateFor(inst)
		st.prefixes = prefixes
		st.applied = addressSet(prefixes)
		if inst == "" {
			s.applied = st.applied
		}
	}
}

// readAddressTablePass reads the address table of every instance in instances
// under the leaf mutex addressTableReadMu (taking no other lock) and records
// the pass-level failure in addressTableFailure so neither a later successful
// instance nor an older concurrent pass can overwrite a newer pass's status.
func (r *Reactor) readAddressTablePass(instances []string) (map[string][]netip.Prefix, error) {
	r.addressTableReadMu.Lock()
	defer r.addressTableReadMu.Unlock()

	byInstance := make(map[string][]netip.Prefix, len(instances))
	var passErr error
	for _, inst := range instances {
		prefixes, err := r.readInstanceAddresses(inst)
		if err != nil {
			if passErr == nil {
				passErr = err
			}
			continue
		}
		byInstance[inst] = prefixes
	}
	r.recordAddressTablePass(passErr)
	return byInstance, passErr
}

// readInstanceAddresses reads the address table for inst. It logs and returns
// the error when the table cannot be read; readAddressTablePass records the
// pass result with recordAddressTablePass so one successful instance cannot
// clear another's failure.
func (r *Reactor) readInstanceAddresses(inst string) ([]netip.Prefix, error) {
	prefixes, err := readAddressTableInInstance(inst)
	if err != nil {
		reactorLogger().Error("read the interface address table", "network-instance", metricInstanceLabel(inst), "error", err, "code", codeDoctorBGPAddressReadFailed, "fix", "ze show interface | summary")
		return nil, err
	}
	return prefixes, nil
}

// recordAddressTablePass records whether the latest pass across all active
// network instances read every instance's address table cleanly.
func (r *Reactor) recordAddressTablePass(passErr error) {
	if passErr != nil {
		r.addressTableFailure.Store(&watchRefreshFailure{passErr})
		return
	}
	r.addressTableFailure.Store(nil)
}

// addressSet answers the addresses of prefixes, host bits kept.
func addressSet(prefixes []netip.Prefix) map[netip.Addr]struct{} {
	set := make(map[netip.Addr]struct{}, len(prefixes))
	for _, prefix := range prefixes {
		set[prefix.Addr().Unmap()] = struct{}{}
	}
	return set
}
