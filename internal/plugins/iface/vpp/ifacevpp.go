// Design: docs/research/vpp-deployment-reference.md -- VPP interface management via GoVPP
// Detail: naming.go -- ze name to VPP SwIfIndex bidirectional map
// Detail: channels.go -- one channel per request, and what a missing answer is
// Detail: apply_view.go -- the view of one step of a commit
// Detail: query.go -- ListInterfaces, GetInterface, Get/SetMACAddress
// Detail: monitor.go -- interface event delivery via WantInterfaceEvents
// Detail: fib.go -- ListKernelRoutes via ip_route_v2_dump
// Detail: neighbor.go -- ListNeighbors via ip_neighbor_dump
// Detail: mtu.go -- SetMTU through the hardware link and protocol MTUs
// Detail: delete.go -- DeleteInterface and the per-index state it releases
// Detail: qos_vlan.go -- UpdateVLANQoSMap, the QoS record, map and mark of a VLAN
// Detail: dad.go -- VPP IPv6 Duplicate Address Detection state and duplicate removal
//
// ifacevpp implements iface.Backend for VPP via GoVPP binary API.
// Registered via iface.RegisterBackend("vpp", factory) in init().
// All Backend methods translate to GoVPP API calls.
package ifacevpp

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ethernet_types"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/component/vpp/incarnation"
	"github.com/ze-software/ze/internal/core/identity"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// allSwIfIndex is the VPP sentinel meaning "match every interface". Passed to
// sw_interface_clear_stats to clear counters on every interface in one call
// (binapi field is a uint32 cast of ~0, matching the same convention used by
// sw_interface_dump in query.go).
const allSwIfIndex = interface_types.InterfaceIndex(^uint32(0))

// loopbackMACDomain version-tags the SHA-256 input used to derive
// deterministic locally-administered unicast MAC addresses for VPP loopbacks.
const loopbackMACDomain = "ze:vpp:loopback-mac:v1"

// nextBridgeDomainID is an auto-incrementing bridge domain ID counter.
var nextBridgeDomainID atomic.Uint32

// liveBackend tracks the open *vppBackendImpl created through the registered
// backend factory, cleared when Close runs. Runtime doctor checks read this
// directly instead of calling iface.GetBackend() across the plugin boundary.
var liveBackend atomic.Pointer[vppBackendImpl]

// logger returns the package logger. This package is a backend, not a plugin
// with its own registration, so no ConfigureEngineLogger callback reaches it
// and it names its own subsystem, as internal/plugins/iface/netlink does.
// LazyLogger waits for the first log call, so it reads the level the
// configuration sets.
var logger = slogutil.LazyLoggerWithDesc("iface.vpp", "VPP binary-API interface management backend")

func init() {
	nextBridgeDomainID.Store(1) // BD 0 is reserved
}

// vppBackendImpl implements iface.Backend using GoVPP.
//
// Channel acquisition is lazy. newVPPBackend does NOT dial VPP: the iface
// component loads backends during its OnConfigure phase, which can run
// before the vpp component finishes its GoVPP handshake. Eager dialing
// there would fail with "govpp: not connected" and poison the whole iface
// configuration. ensureChannel acquires the channel on the first method
// call that needs it, at which point vpp has had time to connect.
//
// It is a handle: a channel and the state behind it. The backend itself is one
// handle, whose channel is the channel set. OpenCommitView makes another one on
// the same state, whose channel keeps what a commit missed. A method MUST NOT
// store its receiver in the state, or a view would outlive its step there.
type vppBackendImpl struct {
	*backendState
	ch   api.Channel
	view *commitChannel // nil unless this handle is a view
}

// backendState is what every handle on one backend shares.
type backendState struct {
	// opMu serializes mutating, querying-by-name, and deleting VPP interface
	// operations across resolveVerifiedLocked and the follow-up RPC so no two
	// Ze operations can race on a reused sw_if_index.
	//
	// Strict lock order (outermost to innermost):
	//   opMu -> ensureChannel (chMu, namesMu) -> {addressMu, inputMu, qosMu} ->
	//   {hostSides.mu, bondMu, mirMu, delMu, wgRoutes.mu} -> monMu ->
	//   publicationMu -> names.mu -> dad.mu.
	// monLifecycleMu serializes StartMonitor and StopMonitor outside addressMu
	// and MUST NEVER be taken under opMu; StopMonitor releases addressMu before
	// joining monitor workers so duplicate removal can acquire opMu -> addressMu.
	// opMu MUST NOT be acquired inside monitor.handleEvent,
	// monitor.handleDADEvent, StartMonitor, StopMonitor, nameMap.mu,
	// hostSideState.mu, or dadTracker.mu.
	opMu sync.Mutex

	// chMu guards the channel of the shared handle, chReady, closed and
	// firstGeneration.
	chMu sync.Mutex
	// qosMu serializes installVLANQoS and clearNewVLANQoS, which each send
	// several requests (R-17). Taken after resolveVerifiedLocked.
	qosMu sync.Mutex
	// inputMu serializes DeleteInterface, ReplaceMPLSInput, ReplaceIPv4RPF,
	// and clearNewInputFeaturesLocked. Each reads what VPP has turned on and
	// then changes it. Never taken under qosMu.
	inputMu sync.Mutex
	chReady bool // ch acquired (may be nil in tests that inject directly)
	closed  bool // Close ran
	// firstGeneration names the connection the channel set was opened on.
	firstGeneration uint64

	// populate is done once VPP answered the read of the names it holds. namesMu
	// guards it with namesErr, the outcome of the last read, plus retained
	// namesPopulated and namesLastErr for runtime doctor diagnostics. nameReads
	// counts the reads, so a caller that waited for one takes its outcome.
	namesMu        sync.Mutex
	populate       sync.Once
	namesErr       error
	namesPopulated bool
	namesLastErr   error
	nameReads      atomic.Uint64

	// hold is the LinkHold coordinating whether links wait before going admin
	// up. Nil means vppcomp.ActiveLinkHold(). Tests inject an isolated hold.
	hold      *vppcomp.LinkHold
	linkOwner vppcomp.LinkOwner
	// Test-only hooks for deny-ACL binding, hold-off release, and monitor adoption.
	bindDenyACLFn  func(swIfIndex uint32) error
	releaseConnFn  func() *vppcomp.Connector
	adoptChannelFn func() (api.Channel, error)

	// Late-port look worker state (D-12).
	lateMu        sync.Mutex
	absentPorts   []iface.AbsentPortSpec
	appearedPorts map[string]bool
	lateWake      chan struct{}
	lateStop      chan struct{}
	lateDone      chan struct{}
	lateStarted   bool

	names         *nameMap
	bridgeDomains map[string]uint32                         // bridge name -> BD ID (separate from SwIfIndex space)
	bridgeBVIs    map[interface_types.InterfaceIndex]string // BVI SwIfIndex -> bridge name

	// made holds the name of every interface Ze made in the VPP connected now,
	// an earlier Ze included (kept.go). Guarded by delMu. Lazily initialized.
	made map[string]struct{}

	// delMu guards deleters, made, denyACLTunnels, and vlanParents. Tunnels,
	// VXLAN, WireGuard, and LCP pairs each need a kind-specific VPP delete
	// message (there is no generic "delete interface" in VPP). Each Create*
	// method records a closure that performs the matching teardown;
	// DeleteInterface looks the name up here before falling back to the
	// loopback/sub-interface delete path.
	delMu          sync.Mutex
	deleters       map[string]deleter                            // ze name -> kind-specific delete
	denyACLTunnels map[uint32]bool                               // sw_if_index -> tunnel requiring deny ACL while waiting
	vlanParents    map[uint32]uint32                             // sub-interface sw_if_index -> parent sw_if_index
	pipes          map[interface_types.InterfaceIndex]pipePair   // parent sw_if_index -> pipe pair
	xcVLANs        map[interface_types.InterfaceIndex]xcVLANMeta // per-VLAN pipe end -> cross-connect VLAN metadata
	pipeBVIs       map[string]pipeBVI                            // promoted pipe end Ze name -> private BVI state
	pipeBVIByLoop  map[interface_types.InterfaceIndex]pipeBVI    // promoted BVI loopback index -> private BVI state
	pipeBVIByEnd   map[interface_types.InterfaceIndex]pipeBVI    // wrapped physical pipe end -> private BVI state

	// monLifecycleMu serializes StartMonitor and StopMonitor outside addressMu.
	monLifecycleMu sync.Mutex

	// monMu guards mon and waitedBeforeMonitor; both are only mutated under
	// the lock.
	monMu               sync.Mutex
	mon                 *monitor
	waitedBeforeMonitor map[uint32]string
	// addressMu serializes monitor seeding with complete address API changes,
	// including publication. It MUST be acquired before monMu.
	addressMu sync.Mutex

	// dad tracks per-(sw_if_index, addr) VPP IPv6 DAD state while ip6_dad
	// monitoring is active. Its mutex is strictly a leaf lock.
	dad dadTracker

	// mirMu guards mirrors. VPP's sw_interface_span_enable_disable delete
	// path is keyed on the (from, to, is_l2) triple, but RemoveMirror only
	// receives the source name. mirrors records, per source ze name, the set
	// of destination ze name -> is_l2 SPAN entries installed by SetupMirror
	// so RemoveMirror can replay each with state DISABLED. The destination is
	// held as a NAME, never as a SwIfIndex: a recreated interface keeps its
	// name and takes a new index, so a stored index would disable SPAN on a
	// dead one. names is the only resolver, and RemoveMirror reads it fresh.
	// Lazily initialized.
	mirMu   sync.Mutex
	mirrors map[string]map[string]bool

	// hostSides records the LCP pairs VPP holds and the interfaces that got none.
	// It has a lock of its own (host_side_state.go).
	hostSides hostSideState

	// bondMu guards bondMembers (member ze name -> bond ze name) so role
	// guards refuse LCP, mirror, and bridge attachments on enslaved members.
	bondMu      sync.Mutex
	bondMembers map[string]string

	// wgRoutes records the routes to the peers of the WireGuard interfaces. It
	// has a lock of its own (wireguard_routes.go).
	wgRoutes wireguardRouteState

	// mainTableID holds fib.vpp.table-id (0 by default) for TableInstanceBackend.
	// ifTablesMu guards ifTables mapping sw_if_index -> VPP table ID for address
	// event classification (instance-addr-added vs addr-added). Guarded as a leaf lock.
	mainTableID atomic.Uint32
	ifTablesMu  sync.RWMutex
	ifTables    map[uint32]uint32

	// machineIDFn and machineID cache the host identity used to derive VPP
	// loopback MAC addresses. Guarded by opMu; shared by the backend and every
	// OpenCommitView handle. Resolved lazily on first CreateDummy because
	// statestore.SetStore runs during daemon startup after package init and
	// backend construction.
	machineIDFn func() string
	machineID   string
}

// deleter deletes one interface through the handle and verified sw_if_index
// it is given. It outlives the commit that recorded it, so it MUST NOT capture
// a handle or a raw sw_if_index: the view of that commit is closed when the
// interface is deleted, and resolveVerifiedLocked supplies the verified index.
type deleter func(on *vppBackendImpl, idx interface_types.InterfaceIndex) error

// recordDeleter registers a kind-specific teardown closure for a created
// netdev. Lazily initializes the map so tests that construct vppBackendImpl
// directly (without newVPPBackend) still work.
func (b *vppBackendImpl) recordDeleter(name string, fn deleter) {
	b.delMu.Lock()
	if b.deleters == nil {
		b.deleters = make(map[string]deleter)
	}
	b.deleters[name] = fn
	b.delMu.Unlock()
}

// takeDeleter removes and returns the teardown closure for name, if any.
func (b *vppBackendImpl) takeDeleter(name string) (deleter, bool) {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	fn, ok := b.deleters[name]
	if ok {
		delete(b.deleters, name)
	}
	return fn, ok
}

// getActiveConnector returns the VPP connector. Tests override this to
// inject connector state (nil, disconnected, or a ready mock).
var getActiveConnector = func() vppConnector {
	c := vppcomp.GetActiveConnector()
	if c == nil {
		return nil
	}
	return c
}

// getActiveStatsProvider returns the VPP stats reader. Tests override this
// to inject a fake stats provider.
var getActiveStatsProvider = vppcomp.GetActiveStatsProvider

// vppConnector is the subset of vppcomp.Connector ifacevpp depends on,
// isolated so tests can supply fakes.
type vppConnector interface {
	IsConnected() bool
	NewChannel() (api.Channel, error)
}

// openLiveVPPBackend is the factory registered with iface.RegisterBackend. It
// records the opened backend in liveBackend so package-local doctor checks can
// inspect it without calling iface.GetBackend().
func openLiveVPPBackend() (iface.Backend, error) {
	impl := newVPPBackend()
	liveBackend.Store(impl)
	return impl, nil
}

func newVPPBackend() *vppBackendImpl {
	// Do NOT acquire the GoVPP channel yet -- see the comment on
	// vppBackendImpl. ensureChannel handles first-use acquisition.
	return &vppBackendImpl{backendState: &backendState{
		names:         newNameMap(),
		bridgeDomains: make(map[string]uint32),
		bridgeBVIs:    make(map[interface_types.InterfaceIndex]string),
		pipeBVIs:      make(map[string]pipeBVI),
		pipeBVIByLoop: make(map[interface_types.InterfaceIndex]pipeBVI),
		pipeBVIByEnd:  make(map[interface_types.InterfaceIndex]pipeBVI),
		deleters:      make(map[string]deleter),
		machineIDFn:   defaultMachineID,
	}}
}

// ensureChannel acquires the GoVPP channel on first use and reads the names VPP
// holds, until VPP has answered that read once. A read that VPP leaves
// unanswered is an error, because a caller that went on would take an interface
// VPP holds for a missing one. In a view it also refuses a step that has missed
// an answer, or whose connection is gone.
func (b *vppBackendImpl) ensureChannel() error {
	if b.view != nil {
		if err := b.view.refusal(); err != nil {
			return err
		}
	}
	if err := b.shared().acquireChannel(); err != nil {
		return b.keep(err)
	}
	if b.view != nil {
		if _, _, err := b.view.connect(); err != nil {
			return err
		}
	}
	return b.readNames()
}

// acquireChannel opens the channel set on first use. b MUST be the shared
// handle. When the vpp component has not finished its handshake the call returns
// iface.ErrBackendNotReady without caching, so a later call (triggered by
// vppevents.EventConnected) can retry. Tests that inject a channel directly
// (ch set before first call) short-circuit the connector lookup.
func (b *vppBackendImpl) acquireChannel() error {
	b.chMu.Lock()
	if b.closed {
		b.chMu.Unlock()
		return errBackendClosed
	}
	if b.chReady {
		b.chMu.Unlock()
		return nil
	}
	// Test-injected channel: just mark ready.
	if b.ch != nil {
		b.chReady = true
		b.chMu.Unlock()
		return nil
	}
	b.chMu.Unlock()

	// Not ready? Return sentinel WITHOUT caching so the next call retries.
	// "Not ready" spans two cases: no connector registered yet (vpp plugin
	// not yet in OnStarted) and connector registered but GoVPP handshake
	// still in flight.
	connector := getActiveConnector()
	if connector == nil || !connector.IsConnected() {
		return fmt.Errorf("ifacevpp: VPP connector not ready: %w", iface.ErrBackendNotReady)
	}

	// Recorded before the channel opens: a VPP that restarts in between is then
	// seen as another process, which costs a full apply and loses nothing.
	var connection func() (uint64, error)
	var first uint64
	if source, ok := connector.(incarnation.Source); ok {
		connection = source.ConnectionGeneration
		var err error
		if first, err = connection(); err != nil {
			return fmt.Errorf("ifacevpp: VPP connector not ready: %w: %w", iface.ErrBackendNotReady, err)
		}
		lease, err := source.RetainProcessForGeneration(first)
		if err != nil {
			reportUnidentified(err)
		} else if lease != nil {
			if closeErr := lease.Close(); closeErr != nil {
				logger().Warn("ifacevpp: close checked process lease", "code", codeDoctorVPPIdentity, "err", closeErr)
			}
		}
	}

	ch, err := connector.NewChannel()
	if err != nil {
		return fmt.Errorf("ifacevpp: GoVPP channel: %w", err)
	}

	b.chMu.Lock()
	if b.closed {
		b.chMu.Unlock()
		ch.Close()
		return errBackendClosed
	}
	// Another goroutine may have won the race while we were dialing.
	if b.chReady {
		b.chMu.Unlock()
		ch.Close()
	} else {
		set := newChannelSet(ch, connector.NewChannel)
		set.generation = connection
		b.ch = set
		b.firstGeneration = first
		b.chReady = true
		b.chMu.Unlock()
	}
	return nil
}

// errBackendClosed answers a call on a backend that a VPP reconnect or a backend
// switch replaced. Its caller held it too long: the live one is
// iface.GetBackend().
var errBackendClosed = errors.New("ifacevpp: this backend is closed, a newer one replaced it")

// DataplaneRestarted reports whether the VPP connected now is another process
// than the one this backend programmed. It delegates to the shared LinkHold so
// the interface component and the link hold never disagree.
func (b *vppBackendImpl) DataplaneRestarted() bool {
	return dataplaneRestarted(b.linkHold())
}

// readNames seeds the name map with the interfaces VPP holds, until VPP has
// answered that read once. A read VPP leaves unanswered is an error, and the
// next call reads again. After any other failure Ze goes on without the names,
// and the warning names the read that failed.
func (b *vppBackendImpl) readNames() error {
	before := b.nameReads.Load()
	b.namesMu.Lock()
	defer b.namesMu.Unlock()
	// The read this call waited for got no answer. Another one would double the
	// wait on a silent VPP.
	if b.nameReads.Load() != before && b.namesErr != nil {
		return b.keep(b.namesErr)
	}
	b.populate.Do(func() {
		b.namesErr = b.populateNameMap()
		b.namesPopulated = true
		b.namesLastErr = b.namesErr
		b.nameReads.Add(1)
	})
	err := b.namesErr
	if err == nil {
		return nil
	}
	if unanswered(err) {
		b.populate = sync.Once{}
		return b.keep(err)
	}
	b.namesErr = nil
	logger().Warn("ifacevpp: populate name map", "err", err, "code", iface.CodeDoctorIfaceStateUnread)
	return nil
}

func (b *vppBackendImpl) nameMapDoctorState() (attempted bool, count int, lastErr error) {
	b.namesMu.Lock()
	attempted = b.namesPopulated
	lastErr = b.namesLastErr
	b.namesMu.Unlock()
	if b.names != nil {
		count = b.names.Len()
	}
	return attempted, count, lastErr
}

func (b *vppBackendImpl) monitorRunning() bool {
	b.monMu.Lock()
	running := b.mon != nil
	b.monMu.Unlock()
	return running
}

// errNotSupported returns a descriptive error for operations not available on VPP.
func errNotSupported(method string) error {
	return fmt.Errorf("ifacevpp: %s not supported on VPP backend", method)
}

// resolveVerified acquires opMu and verifies that name's cached sw_if_index
// still names the expected interface in VPP.
func (b *vppBackendImpl) resolveVerified(name string) (interface_types.InterfaceIndex, error) {
	b.opMu.Lock()
	defer b.opMu.Unlock()
	idx, _, err := b.resolveVerifiedLocked(name)
	return idx, err
}

// resolveVerifiedLocked looks up the VPP SwIfIndex for name and verifies its
// identity against a live SwInterfaceDump(idx) before returning. It also acts
// as the lazy-channel tripwire for every method that resolves a name before
// calling VPP.
//
// If VPP reports no interface at idx (missed external delete), the stale
// mapping is evicted and an error wrapping iface.ErrInterfaceNotFound is
// returned. If VPP reports a different occupant at idx (sw_if_index reuse),
// only the stale name mapping is evicted (preserving any live occupant at
// idx) and a structured *opererr.Error wrapping iface.ErrStaleInterfaceIndex
// is returned without sending any mutating RPC.
//
// The caller MUST hold opMu and MUST NOT hold inputMu, qosMu, or addressMu.
func (b *vppBackendImpl) resolveVerifiedLocked(name string) (interface_types.InterfaceIndex, *interfaces.SwInterfaceDetails, error) {
	if err := b.ensureChannel(); err != nil {
		return 0, nil, err
	}
	idxRaw, ok := b.names.lookupIndex(name)
	lookedUpByNative := false
	if !ok {
		idxRaw, ok = b.names.lookupNativeIndex(name)
		lookedUpByNative = ok
	}
	if !ok {
		return 0, nil, fmt.Errorf("ifacevpp: unknown interface %q: %w", name, iface.ErrInterfaceNotFound)
	}
	idx := interface_types.InterfaceIndex(idxRaw)
	expectedZeName := name
	if lookedUpByNative {
		if logical, known := b.names.lookupName(idxRaw); known {
			expectedZeName = logical
		}
	}
	details, present, err := b.dumpByIndexOptional(idx)
	if err != nil {
		return 0, nil, err
	}
	if !present {
		b.evictMissingLocked(expectedZeName, idx)
		return 0, nil, fmt.Errorf("ifacevpp: interface %q (sw_if_index %d) is no longer present in VPP: %w", name, idx, iface.ErrInterfaceNotFound)
	}
	if !b.matchesOccupant(expectedZeName, details) {
		b.evictStaleNameLocked(expectedZeName, idx)
		return 0, nil, staleIndexError(name, idx, details)
	}
	return idx, details, nil
}

// matchesOccupant reports whether details from SwInterfaceDump(idx) still
// identifies the interface Ze recorded under expectedZeName.
func (b *vppBackendImpl) matchesOccupant(expectedZeName string, details *interfaces.SwInterfaceDetails) bool {
	tagName, ours := madeName(details.Tag)
	if b.madeByZe(expectedZeName) {
		if !ours {
			return false
		}
		return tagName == expectedZeName
	}
	if ours {
		return false
	}
	return trimCString(details.InterfaceName) == expectedZeName
}

// evictMissingLocked drops all cached state for an interface whose sw_if_index
// is confirmed absent from VPP.
func (b *vppBackendImpl) evictMissingLocked(zeName string, idx interface_types.InterfaceIndex) {
	rawIdx := uint32(idx)
	b.names.evictNameOnly(zeName, rawIdx)
	b.delMu.Lock()
	delete(b.deleters, zeName)
	b.forgetMadeLocked(zeName)
	delete(b.denyACLTunnels, rawIdx)
	delete(b.vlanParents, rawIdx)
	b.delMu.Unlock()
	b.hostSides.forget(idx)
	b.dad.clearIndex(idx)
	b.forgetWaitedBeforeMonitor(rawIdx)
	b.noteMonitorIndexMutated(rawIdx)
	b.linkHold().OnDeleted(rawIdx)
}

// evictStaleNameLocked drops only the stale zeName mapping and its Ze-creation
// metadata after VPP reassigned idx to another interface, preserving any live
// occupant registered under toName[idx].
func (b *vppBackendImpl) evictStaleNameLocked(zeName string, idx interface_types.InterfaceIndex) {
	b.names.evictNameOnly(zeName, uint32(idx))
	b.delMu.Lock()
	delete(b.deleters, zeName)
	b.forgetMadeLocked(zeName)
	b.delMu.Unlock()
}

// evictStaleAtLiveIndex evicts any cached name pointing at idx whose identity
// does not match the live VPP interface details, without disturbing a matching
// live occupant. Safe to call from monitor.handleEvent without opMu.
func (b *vppBackendImpl) evictStaleAtLiveIndex(idx interface_types.InterfaceIndex, details *interfaces.SwInterfaceDetails) {
	for _, cached := range b.names.namesAtIndex(uint32(idx)) {
		if b.matchesOccupant(cached, details) {
			continue
		}
		b.evictStaleNameLocked(cached, idx)
	}
}

// describeOccupant formats the live VPP interface currently occupying a reused
// sw_if_index for operator error text.
func describeOccupant(details *interfaces.SwInterfaceDetails) string {
	vppName := trimCString(details.InterfaceName)
	tag := trimCString(details.Tag)
	var tb textbuf.Buffer
	if vppName == "" {
		tb.Str("unnamed interface")
	} else {
		tb.Quoted(vppName)
	}
	if tag != "" {
		tb.Str(" (tag ").Quoted(tag).Byte(')')
	}
	return tb.String()
}

// staleIndexError builds a structured operator error wrapping
// iface.ErrStaleInterfaceIndex when VPP reused idx for another interface.
func staleIndexError(name string, idx interface_types.InterfaceIndex, details *interfaces.SwInterfaceDetails) error {
	var problem textbuf.Buffer
	problem.Str("interface ").Quoted(name).Str(" cached at VPP sw_if_index ").Int(int64(idx)).
		Str(" now belongs to ").Str(describeOccupant(details))
	var why textbuf.Buffer
	why.Str("VPP reused sw_if_index ").Int(int64(idx)).
		Str(" after an out-of-band interface change, so operating on it would modify the wrong live interface")
	return opererr.Wrap(iface.ErrStaleInterfaceIndex, problem.String(), why.String(),
		"ze show interface; commit")
}

// --- Interface lifecycle ---

func defaultMachineID() string {
	return identity.Resolve(statestore.Store())
}

// resolveMachineIDLocked returns the host machine identity used to derive VPP
// loopback MAC addresses. It resolves lazily on first CreateDummy (never in
// init or newVPPBackend) and caches only the first non-empty result on
// backendState so every handle and commit view shares it. The caller MUST hold
// opMu.
func (b *vppBackendImpl) resolveMachineIDLocked() string {
	if b.machineID != "" {
		return b.machineID
	}
	fn := b.machineIDFn
	if fn == nil {
		fn = defaultMachineID
	}
	id := fn()
	if id != "" {
		b.machineID = id
	}
	return id
}

// deriveLoopbackMAC returns a deterministic, host-unique, locally-administered
// unicast MAC address for a VPP loopback derived from machineID and name. VPP
// v26.06 vnet_create_loopback_interface copies any non-zero mac_address
// verbatim without checking unicast or locally-administered bits, so the IEEE
// 802 bit mask is enforced here and guarantees the result is never all-zero.
func deriveLoopbackMAC(machineID, name string) ethernet_types.MacAddress {
	var tb textbuf.Buffer
	tb.Str(loopbackMACDomain).Byte(0).Str(machineID).Byte(0).Str(name)
	sum := sha256.Sum256(tb.Bytes())
	var mac ethernet_types.MacAddress
	copy(mac[:], sum[:6])
	// IEEE 802: bit 1 of the first octet marks a locally administered address
	// (guaranteeing a non-zero MAC), and bit 0 a multicast address.
	mac[0] = (mac[0] | 0x02) &^ 0x01
	return mac
}

func (b *vppBackendImpl) CreateDummy(name string) error {
	b.opMu.Lock()
	defer b.opMu.Unlock()
	if err := b.ensureChannel(); err != nil {
		return err
	}
	// create_loopback carries a MAC and nothing else: VPP allocates a fresh
	// interface and a fresh SwIfIndex for every call, whatever the name the
	// operator gave it. applyConfig calls this for each dummy entry on each
	// apply, so sending it again would leave the loopback the last apply made
	// in the dataplane, holding its addresses and its bridge port, with no ze
	// name pointing at it. Keep that interface and issue nothing.
	if _, exists := b.names.lookupIndex(name); exists {
		return fmt.Errorf("ifacevpp: loopback %q: %w", name, iface.ErrInterfaceExists)
	}
	mac := deriveLoopbackMAC(b.resolveMachineIDLocked(), name)
	req := &interfaces.CreateLoopback{MacAddress: mac}
	reply := &interfaces.CreateLoopbackReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: CreateLoopback: %w", err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("ifacevpp: CreateLoopback retval=%d", reply.Retval)
	}
	b.names.Add(name, uint32(reply.SwIfIndex), name)
	return b.finishCreateLocked(name, iface.TypeDummy, reply.SwIfIndex)
}

// CreateVeth lives in pipe.go (VPP pipe backend for cross-connects).

// CreateVeth lives in pipe.go (VPP pipe backend for cross-connects).
// CreateBridge lives in bridge.go (VPP bridge domain + BVI loopback).

// CreateMacvlanDevice is rejected on the VPP backend: plugin-owned macvlan
// devices are a kernel-backend mechanism, and VPP has its own dataplane model
// for owned devices that is not yet wired. Per ai/rules/protocol.md this
// fails closed with an actionable error rather than silently approximating the
// device on the kernel backend. (VPP-native support for this mechanism is tracked
// separately, out of this pass.)
func (b *vppBackendImpl) CreateMacvlanDevice(spec iface.MacvlanSpec) error {
	return fmt.Errorf("ifacevpp: CreateMacvlanDevice(%q) not supported on VPP backend (owned macvlan devices require the kernel backend; VPP-native support is tracked separately): %w", spec.Name, iface.ErrMacvlanUnsupported)
}

// CreateOwnedBridge is refused on the VPP backend: an owned bridge is a kernel
// bridge device carrying the owner's mark in its link alias, and a VPP bridge
// domain has neither the device nor the alias the orphan scan reads. Exact or
// refuse (ai/rules/protocol.md): no bridge domain stands in for it.
func (b *vppBackendImpl) CreateOwnedBridge(spec iface.OwnedBridgeSpec) error {
	return errOwnedDeviceRefused("bridge", spec.Name, "a VPP bridge domain carries no owner mark the interface component can read back")
}

// CreateOwnedLink is refused on the VPP backend: VPP has no veth pair and no
// network namespace to create a peer end in.
func (b *vppBackendImpl) CreateOwnedLink(spec iface.OwnedLinkSpec) error {
	return errOwnedDeviceRefused("link", spec.HostEnd, "VPP has no veth pair and cannot put a link's peer end in a network namespace")
}

// errOwnedDeviceRefused names the owned device the VPP backend cannot make,
// why, and the backend leaf that makes it possible.
func errOwnedDeviceRefused(kind, name, why string) error {
	return fmt.Errorf("ifacevpp: owned %s %q not supported on VPP backend: %s; set interface backend kernel to use owned %ss", kind, name, why, kind)
}

func (b *vppBackendImpl) CreateVLAN(spec iface.VLANSpec) error {
	if spec.VLANID < 1 {
		return fmt.Errorf("ifacevpp: VLAN ID %d out of range (1-4094)", spec.VLANID)
	}
	if spec.VLANID > 4094 {
		return fmt.Errorf("ifacevpp: VLAN ID %d out of range (1-4094)", spec.VLANID)
	}
	for pcp, prio := range spec.IngressQoSMap {
		if pcp != prio {
			return fmt.Errorf("ifacevpp: ingress qos map pcp %d -> priority %d: VPP only supports identity mapping", pcp, prio)
		}
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()
	parentIdx, _, err := b.resolveVerifiedLocked(spec.Parent)
	if err != nil {
		return err
	}
	if basePair, isPipe := b.basePipeByEnd(parentIdx); isPipe {
		return b.createXCVLANLocked(spec, parentIdx, basePair)
	}
	req := &interfaces.CreateVlanSubif{
		SwIfIndex: parentIdx,
		VlanID:    uint32(spec.VLANID),
	}
	var bSub textbuf.Buffer
	subName := bSub.Reset().Str(spec.Parent).Byte('.').Int(int64(spec.VLANID)).String()
	reply := &interfaces.CreateVlanSubifReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		var refused api.VPPApiError
		if errors.As(err, &refused) && refused == api.VLAN_ALREADY_EXISTS {
			if adoptErr := b.adoptVLANMTULocked(parentIdx, subName); adoptErr != nil {
				return errors.Join(fmt.Errorf("ifacevpp: CreateVlanSubif: %w", err), adoptErr)
			}
		}
		return fmt.Errorf("ifacevpp: CreateVlanSubif: %w", err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("ifacevpp: CreateVlanSubif retval=%d", reply.Retval)
	}
	subIdx := reply.SwIfIndex
	// Drop any filtered mark left on a reused sw_if_index, record identity,
	// stamp the "ze:" tag, and scrub any stale per-index input features BEFORE
	// MTU, QoS, SetAdminUp, or any error-path DeleteInterface so every
	// subsequent resolveVerifiedLocked check succeeds.
	b.linkHold().OnCreated(uint32(subIdx))
	b.noteMonitorIndexMutated(uint32(subIdx))
	b.recordVLANParent(uint32(subIdx), uint32(parentIdx))
	b.names.Add(subName, uint32(subIdx), subName)
	b.recordMade(subName)
	if err := b.tagCreatedLocked(subName, subIdx); err != nil {
		return errors.Join(fmt.Errorf("ifacevpp: record the name of %q in VPP: %w", subName, err), b.deleteUntaggedCreatedLocked(subName, subIdx))
	}
	if err := b.clearNewInputFeaturesLocked(subIdx); err != nil {
		return errors.Join(fmt.Errorf("%s input features: %w", subName, err), b.deleteInterfaceLocked(subName))
	}
	if err := b.inheritParentMTU(parentIdx, subIdx); err != nil {
		// The caller reads a failed create whose interface exists as one that
		// already existed, so a sub-interface left behind here would keep the
		// MTU VPP reads as 9000 with nothing recorded to remove it.
		return errors.Join(fmt.Errorf("%s mtu: %w", subName, err), b.deleteInterfaceLocked(subName))
	}

	if err := b.clearNewVLANQoS(subIdx); err != nil {
		return errors.Join(fmt.Errorf("ifacevpp: %s qos: %w", subName, err), b.deleteInterfaceLocked(subName))
	}
	if len(spec.IngressQoSMap) > 0 || len(spec.EgressQoSMap) > 0 {
		if err := b.installVLANQoS(subIdx, spec.IngressQoSMap, spec.EgressQoSMap); err != nil {
			// Deleted for the reason the MTU step above deletes it: left
			// behind, the existing interface would turn the failed create
			// into a green commit with the QoS maps not applied.
			return errors.Join(fmt.Errorf("ifacevpp: %s qos: %w", subName, err), b.deleteInterfaceLocked(subName))
		}
	}
	// VPP makes a sub-interface admin down, and drops what arrives for it. The caller has a VLAN
	// that is up, as from the Linux backend. It is up before it gets a Linux device, because VPP
	// gives that device the state of the interface when it makes it.
	if err := b.setAdminUpLocked(subName); err != nil {
		return errors.Join(fmt.Errorf("vlan %s: %w", subName, err), b.deleteInterfaceLocked(subName))
	}
	b.emitCreated(subName, "vlan", subIdx)
	return nil
}

func (b *vppBackendImpl) CreateXFRM(_ iface.XFRMSpec) error {
	return errNotSupported("CreateXFRM (XFRM interfaces are Linux kernel only)")
}

func (b *vppBackendImpl) GetXFRMInfo(_ string) (iface.XFRMInfo, error) {
	return iface.XFRMInfo{}, errNotSupported("GetXFRMInfo (XFRM interfaces are Linux kernel only)")
}

// CreateWireguardDevice, ConfigureWireguardDevice, and GetWireguardDevice are
// implemented in wireguard.go via the VPP wireguard plugin binary API.

// --- Address management ---

func (b *vppBackendImpl) AddAddress(ifaceName, cidr string) error {
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil {
		return fmt.Errorf("ifacevpp: invalid CIDR %q: %w", cidr, err)
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()
	idx, _, err := b.resolveVerifiedLocked(ifaceName)
	if err != nil {
		return err
	}
	b.addressMu.Lock()
	defer b.addressMu.Unlock()
	addr := prefix.Addr().Unmap()
	preMarked := false
	if b.dad.active() && shouldTrackDAD(addr) {
		b.dad.markTentative(idx, addr)
		preMarked = true
	}
	if err := b.sendAddress("AddAddress", idx, prefix, true); err != nil {
		if preMarked {
			b.dad.clearAddr(idx, addr)
		}
		return b.settleAfter(ifaceName, idx, err)
	}
	if err := b.settleWireguardRoutes(ifaceName, idx); err != nil {
		if preMarked {
			b.dad.clearAddr(idx, addr)
		}
		return b.undoAddress(ifaceName, idx, prefix, true, err)
	}
	b.emitAddress(ifaceevents.EventAddrAdded, ifaceName, idx, prefix)
	return nil
}

func (b *vppBackendImpl) RemoveAddress(ifaceName, cidr string) error {
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil {
		return fmt.Errorf("ifacevpp: invalid CIDR %q: %w", cidr, err)
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()
	idx, _, err := b.resolveVerifiedLocked(ifaceName)
	if err != nil {
		return err
	}
	b.addressMu.Lock()
	defer b.addressMu.Unlock()
	if err := b.withdrawAddressRoutes(ifaceName, idx, prefix); err != nil {
		return b.settleAfter(ifaceName, idx, err)
	}
	if err := b.sendAddress("RemoveAddress", idx, prefix, false); err != nil {
		if errors.Is(err, api.ADDRESS_NOT_FOUND_FOR_INTERFACE) {
			b.dad.clearAddr(idx, prefix.Addr())
			return b.settleAfter(ifaceName, idx, fmt.Errorf("%w: %w", err, os.ErrNotExist))
		}
		return b.settleAfter(ifaceName, idx, err)
	}
	b.dad.clearAddr(idx, prefix.Addr())
	if err := b.settleWireguardRoutes(ifaceName, idx); err != nil {
		return b.undoAddress(ifaceName, idx, prefix, false, err)
	}
	b.emitAddress(ifaceevents.EventAddrRemoved, ifaceName, idx, prefix)
	return nil
}

// sendAddress adds prefix to the interface at idx, or removes it. op names the
// backend method in the error.
func (b *vppBackendImpl) sendAddress(op string, idx interface_types.InterfaceIndex, prefix netip.Prefix, isAdd bool) error {
	req := &interfaces.SwInterfaceAddDelAddress{
		SwIfIndex: idx,
		IsAdd:     isAdd,
		Prefix:    toAddressWithPrefix(prefix),
	}
	reply := &interfaces.SwInterfaceAddDelAddressReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: %s: %w", op, err)
	}
	if vppErr := api.RetvalToVPPApiError(reply.Retval); vppErr != nil {
		return fmt.Errorf("ifacevpp: %s: %w", op, vppErr)
	}
	return nil
}

// ReplaceAddressWithLifetime installs cidr on ifaceName, treating an exact
// already-present prefix on the same interface (DUPLICATE_IF_ADDRESS) as an
// idempotent refresh without re-marking it tentative. VPP does not store
// address lifetimes.
func (b *vppBackendImpl) ReplaceAddressWithLifetime(ifaceName, cidr string, _, _ int) error {
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil {
		return fmt.Errorf("ifacevpp: invalid CIDR %q: %w", cidr, err)
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()
	idx, _, err := b.resolveVerifiedLocked(ifaceName)
	if err != nil {
		return err
	}
	b.addressMu.Lock()
	defer b.addressMu.Unlock()
	addr := prefix.Addr().Unmap()
	wasTracked := b.dad.state(idx, addr)
	preMarked := false
	if b.dad.active() && shouldTrackDAD(addr) && wasTracked == dadStateNone {
		b.dad.markTentative(idx, addr)
		preMarked = true
	}
	if err := b.sendAddress("ReplaceAddressWithLifetime", idx, prefix, true); err != nil {
		if errors.Is(err, api.DUPLICATE_IF_ADDRESS) {
			present, dumpErr := b.hasExactPrefixLocked(idx, prefix)
			if dumpErr == nil && present {
				if preMarked {
					b.dad.clearAddr(idx, addr)
				}
				return nil
			}
		}
		if preMarked {
			b.dad.clearAddr(idx, addr)
		}
		return b.settleAfter(ifaceName, idx, err)
	}
	if err := b.settleWireguardRoutes(ifaceName, idx); err != nil {
		if preMarked {
			b.dad.clearAddr(idx, addr)
		}
		return b.undoAddress(ifaceName, idx, prefix, true, err)
	}
	b.emitAddress(ifaceevents.EventAddrAdded, ifaceName, idx, prefix)
	return nil
}

// AddAddressP2P is not yet implemented on the VPP backend: PPP NCPs
// currently run only against the kernel backend. A real VPP implementation would
// need an ip_address_add with the peer field populated.
func (b *vppBackendImpl) AddAddressP2P(_, _, _ string) error {
	return errNotSupported("AddAddressP2P (PPP NCP not supported on VPP backend yet)")
}

// RemoveAddressP2P refuses the same unsupported PPP operation as AddAddressP2P.
func (b *vppBackendImpl) RemoveAddressP2P(_, _, _ string) error {
	return errNotSupported("RemoveAddressP2P (PPP NCP not supported on VPP backend yet)")
}

// --- Route management ---

func (b *vppBackendImpl) AddRoute(_, _, _ string, _ int, _ rtproto.Proto) error {
	return errNotSupported("AddRoute (use fib-vpp plugin for route programming)")
}

func (b *vppBackendImpl) RemoveRoute(_, _, _ string, _ int, _ rtproto.Proto) error {
	return errNotSupported("RemoveRoute (use fib-vpp plugin for route programming)")
}

func (b *vppBackendImpl) ListRoutes(_, _ string) ([]iface.RouteInfo, error) {
	return nil, errNotSupported("ListRoutes (use fib-vpp plugin for route queries)")
}

// --- Link state ---

func (b *vppBackendImpl) SetAdminUp(ifaceName string) error {
	b.opMu.Lock()
	defer b.opMu.Unlock()
	return b.setAdminUpLocked(ifaceName)
}

func (b *vppBackendImpl) setAdminUpLocked(ifaceName string) error {
	idx, details, err := b.resolveVerifiedLocked(ifaceName)
	if err != nil {
		return err
	}
	return b.requestAdminUpLocked(ifaceName, idx, details)
}

func (b *vppBackendImpl) SetAdminDown(ifaceName string) error {
	b.opMu.Lock()
	defer b.opMu.Unlock()
	return b.setAdminDownLocked(ifaceName)
}

func (b *vppBackendImpl) setAdminDownLocked(ifaceName string) error {
	idx, _, err := b.resolveVerifiedLocked(ifaceName)
	if err != nil {
		return err
	}
	b.linkHold().SetDown(uint32(idx))
	b.forgetWaitedBeforeMonitor(uint32(idx))
	return b.setAdminFlagsLocked("SetAdminDown", idx, 0)
}

// setAdminFlagsLocked sends SwInterfaceSetFlags for an already-verified idx.
// The caller MUST hold opMu.
func (b *vppBackendImpl) setAdminFlagsLocked(op string, idx interface_types.InterfaceIndex, flags interface_types.IfStatusFlags) error {
	req := &interfaces.SwInterfaceSetFlags{
		SwIfIndex: idx,
		Flags:     flags,
	}
	reply := &interfaces.SwInterfaceSetFlagsReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: %s: %w", op, err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("ifacevpp: %s retval=%d", op, reply.Retval)
	}
	return nil
}

// --- Interface properties ---

// SetMTU lives in mtu.go.

func (b *vppBackendImpl) GetStats(name string) (*iface.InterfaceStats, error) {
	statsMap, err := readVPPIfaceStats()
	if err != nil {
		return nil, err
	}
	if s, ok := statsMap[name]; ok {
		return s, nil
	}
	return nil, fmt.Errorf("ifacevpp: the stats segment holds no counters for interface %q", name)
}

// ResetCounters on VPP is wired to sw_interface_clear_stats. When name is
// empty every interface is cleared in one call (VPP semantics: sw_if_index
// == ~0 means "clear all"). When a name is supplied only that interface's
// counters are zeroed. Unlike the kernel backend (which returns
// iface.ErrCountersNotResettable and falls back to baseline-delta), VPP
// truly clears the counters, so we return nil on success and the dispatch
// layer skips the baseline path.
func (b *vppBackendImpl) ResetCounters(name string) error {
	b.opMu.Lock()
	defer b.opMu.Unlock()
	req := &interfaces.SwInterfaceClearStats{SwIfIndex: allSwIfIndex}
	if name == "" {
		if err := b.ensureChannel(); err != nil {
			return err
		}
	} else {
		idx, _, err := b.resolveVerifiedLocked(name)
		if err != nil {
			return err
		}
		req.SwIfIndex = idx
	}
	reply := &interfaces.SwInterfaceClearStatsReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: SwInterfaceClearStats: %w", err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("ifacevpp: SwInterfaceClearStats retval=%d", reply.Retval)
	}
	return nil
}

// --- Bridge operations (see bridge.go) ---

// --- Traffic mirroring (see mirror.go) ---

// --- Cleanup ---

// Close drains any active monitor and releases the GoVPP channel. Caller
// MUST call Close when the backend is retired; LoadBackend in iface/backend.go
// invokes it on re-configuration. A backend that never acquired a channel
// (no method call ever succeeded) is safe to close: there is nothing to
// release on the VPP side.
func (b *vppBackendImpl) Close() error {
	liveBackend.CompareAndSwap(b, nil)
	b.stopLatePortWorker()
	b.StopMonitor()
	b.dad.reset()
	b.opMu.Lock()
	b.chMu.Lock()
	ch := b.ch
	b.ch = nil
	b.chReady = false
	b.closed = true
	b.chMu.Unlock()
	b.opMu.Unlock()
	if ch != nil {
		ch.Close()
	}
	return nil
}

// latePortPollInterval bounds how frequently VPP is polled while configured
// physical Ethernet ports remain absent (D-12). Overridden only in unit tests.
var latePortPollInterval = time.Second

// portRecoveryTracker retains which configured Ethernet ports were bound in
// the running configuration across VPP backend reloads so recovery checks know
// whether a port absent after restart was present before the loss (D-4).
var portRecoveryTracker = struct {
	mu        sync.Mutex
	everBound map[string]bool
	absent    []iface.AbsentPortSpec
}{everBound: make(map[string]bool)}

// createdRecoveryTracker retains which interfaces Ze created across VPP
// backend reloads so checkVPPInterfacesPresent cannot declare recovery ready
// during the window after LoadBackend replaces liveBackend before
// applyOwedConfig recreates them.
var createdRecoveryTracker = struct {
	mu    sync.Mutex
	names map[string]struct{}
}{names: make(map[string]struct{})}

func createdRecoverySnapshot(b *vppBackendImpl) []string {
	var seen map[string]struct{}
	if b != nil {
		b.delMu.Lock()
		seen = make(map[string]struct{}, len(b.made))
		for name := range b.made {
			seen[name] = struct{}{}
		}
		b.delMu.Unlock()
	} else {
		seen = make(map[string]struct{})
	}
	createdRecoveryTracker.mu.Lock()
	for name := range createdRecoveryTracker.names {
		seen[name] = struct{}{}
	}
	createdRecoveryTracker.mu.Unlock()
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

func checkVPPInterfacesPresent(ctx context.Context, conn *vppcomp.Connector) error {
	b := liveBackend.Load()
	expected := createdRecoverySnapshot(b)
	if len(expected) == 0 {
		return nil
	}
	if b == nil {
		return errors.New("iface-vpp: live backend unavailable during created-interface presence check")
	}
	b.monMu.Lock()
	hasMon := b.mon != nil
	b.monMu.Unlock()
	if !hasMon {
		return errors.New("iface-vpp: interface monitor not yet started")
	}
	if conn == nil {
		return errors.New("iface-vpp: VPP connector unavailable during presence check")
	}
	ch, err := conn.NewChannel()
	if err != nil {
		return fmt.Errorf("iface-vpp: open presence channel: %w", err)
	}
	defer ch.Close()
	if limit := vppcomp.ReplyTimeout(); limit > 0 {
		ch.SetReplyTimeout(limit)
	}
	stream := ch.SendMultiRequest(&interfaces.SwInterfaceDump{SwIfIndex: allSwIfIndex})
	presentIdx := make(map[uint32]bool)
	presentName := make(map[string]bool)
	for {
		details := &interfaces.SwInterfaceDetails{}
		last, err := stream.ReceiveReply(details)
		if err != nil {
			return fmt.Errorf("iface-vpp: SwInterfaceDump: %w", err)
		}
		if last {
			break
		}
		presentIdx[uint32(details.SwIfIndex)] = true
		presentName[trimCString(details.InterfaceName)] = true
	}
	for _, name := range expected {
		if idx, ok := b.names.lookupIndex(name); ok {
			if presentIdx[idx] {
				continue
			}
			return fmt.Errorf("iface-vpp: created interface %q (sw_if_index %d) is absent in VPP", name, idx)
		}
		if presentName[name] {
			continue
		}
		return fmt.Errorf("iface-vpp: created interface %q is absent in VPP", name)
	}
	return nil
}

func checkVPPRecoveryPorts(_ context.Context) (bool, string) {
	if liveBackend.Load() == nil {
		return false, ""
	}
	portRecoveryTracker.mu.Lock()
	defer portRecoveryTracker.mu.Unlock()
	for _, spec := range portRecoveryTracker.absent {
		if !portRecoveryTracker.everBound[spec.Name] {
			continue
		}
		var tb textbuf.Buffer
		tb.Str("port ").Str(spec.Name).Str(" absent in VPP")
		return true, tb.String()
	}
	return false, ""
}

// SetPortBindingState records which configured Ethernet ports are bound and
// which remain absent, starting or waking the bounded late-port look when at
// least one port is absent (D-12).
func (b *vppBackendImpl) SetPortBindingState(bound []string, absent []iface.AbsentPortSpec) {
	configured := make(map[string]bool, len(bound)+len(absent))
	for _, name := range bound {
		configured[name] = true
	}
	for _, spec := range absent {
		configured[spec.Name] = true
	}

	portRecoveryTracker.mu.Lock()
	for name := range portRecoveryTracker.everBound {
		if !configured[name] {
			delete(portRecoveryTracker.everBound, name)
		}
	}
	for _, name := range bound {
		portRecoveryTracker.everBound[name] = true
	}
	portRecoveryTracker.absent = slices.Clone(absent)
	portRecoveryTracker.mu.Unlock()

	absentStatuses := make([]vppcomp.AbsentPortStatus, 0, len(absent))
	for i := range absent {
		spec := absent[i]
		var sel textbuf.Buffer
		if spec.OSName != "" {
			sel.Str("os-name ").Str(spec.OSName)
		}
		if spec.MatchMAC != "" {
			if sel.Len() > 0 {
				sel.Str(", ")
			}
			sel.Str("match mac ").Str(spec.MatchMAC)
		}
		absentStatuses = append(absentStatuses, vppcomp.AbsentPortStatus{
			Name:     spec.Name,
			Selector: sel.String(),
		})
	}
	vppcomp.SetAbsentPorts(absentStatuses)

	b.lateMu.Lock()
	b.absentPorts = slices.Clone(absent)
	if len(absent) > 0 {
		b.startLatePortWorkerLocked()
		select {
		case b.lateWake <- struct{}{}:
		default:
		}
	} else {
		select {
		case b.lateWake <- struct{}{}:
		default:
		}
	}
	b.lateMu.Unlock()
}

// TakeAppearedPort consumes a pending late-port appearance marker for name.
func (b *vppBackendImpl) TakeAppearedPort(name string) bool {
	b.lateMu.Lock()
	defer b.lateMu.Unlock()
	if !b.appearedPorts[name] {
		return false
	}
	delete(b.appearedPorts, name)
	return true
}

func (b *vppBackendImpl) startLatePortWorkerLocked() {
	if b.lateStarted {
		return
	}
	b.lateWake = make(chan struct{}, 1)
	b.lateStop = make(chan struct{})
	b.lateDone = make(chan struct{})
	b.lateStarted = true
	go b.runLatePortWorker()
}

func (b *vppBackendImpl) stopLatePortWorker() {
	b.lateMu.Lock()
	if !b.lateStarted {
		b.lateMu.Unlock()
		return
	}
	stop := b.lateStop
	done := b.lateDone
	b.lateStarted = false
	b.lateMu.Unlock()
	close(stop)
	<-done
}

func (b *vppBackendImpl) runLatePortWorker() {
	defer close(b.lateDone)
	var timer *time.Timer
	stopTimer := func() {
		if timer != nil {
			timer.Stop()
			timer = nil
		}
	}
	defer stopTimer()

	for {
		b.lateMu.Lock()
		pending := len(b.absentPorts) > 0
		b.lateMu.Unlock()

		if !pending {
			stopTimer()
			select {
			case <-b.lateStop:
				return
			case <-b.lateWake:
				continue
			}
		}

		if timer == nil {
			timer = time.NewTimer(latePortPollInterval)
		}
		select {
		case <-b.lateStop:
			return
		case <-b.lateWake:
			stopTimer()
			continue
		case <-timer.C:
			timer = nil
			b.pollAbsentPorts()
		}
	}
}

func (b *vppBackendImpl) pollAbsentPorts() {
	b.lateMu.Lock()
	absent := slices.Clone(b.absentPorts)
	b.lateMu.Unlock()
	if len(absent) == 0 {
		return
	}
	details, err := b.dumpAllInterfaces()
	if err != nil {
		return
	}
	var matched []namedIndex
	var remaining []iface.AbsentPortSpec
	for _, spec := range absent {
		d, found := matchAbsentPortDetail(spec, details)
		if !found {
			remaining = append(remaining, spec)
			continue
		}
		native := trimCString(d.InterfaceName)
		b.names.learnNativeName(uint32(d.SwIfIndex), native)
		matched = append(matched, namedIndex{index: uint32(d.SwIfIndex), name: spec.Name})
	}
	if len(matched) == 0 {
		return
	}
	slices.SortFunc(matched, func(a, c namedIndex) int {
		return cmp.Compare(a.index, c.index)
	})
	b.lateMu.Lock()
	if b.appearedPorts == nil {
		b.appearedPorts = make(map[string]bool)
	}
	for _, m := range matched {
		b.appearedPorts[m.name] = true
	}
	b.absentPorts = remaining
	b.lateMu.Unlock()

	for _, m := range matched {
		b.emitLatePortCreated(m.name, m.index)
	}
}

func (b *vppBackendImpl) emitLatePortCreated(name string, idx uint32) {
	b.monMu.Lock()
	m := b.mon
	b.monMu.Unlock()
	if m != nil {
		m.emit(ifaceevents.EventCreated, linkEventPayload{
			Name:  name,
			Type:  "ethernet",
			Index: int(idx),
		})
		return
	}
	if eb := iface.GetEventBus(); eb != nil {
		data, err := json.Marshal(linkEventPayload{
			Name:  name,
			Type:  "ethernet",
			Index: int(idx),
		})
		if err == nil {
			_, _ = eb.Emit(ifaceevents.Namespace, ifaceevents.EventCreated, string(data))
		}
	}
}

func matchAbsentPortDetail(spec iface.AbsentPortSpec, details []interfaces.SwInterfaceDetails) (interfaces.SwInterfaceDetails, bool) {
	targetMAC := strings.TrimSpace(spec.MatchMAC)
	targetOS := spec.OSName
	if targetOS == "" {
		targetOS = spec.Name
	}
	for i := range details {
		d := &details[i]
		if isDormantXCPeerTag(d.Tag) {
			continue
		}
		if targetMAC != "" {
			info := detailsToInfo(d)
			if strings.EqualFold(info.PermanentMAC, targetMAC) {
				return *d, true
			}
			continue
		}
		if trimCString(d.InterfaceName) == targetOS {
			return *d, true
		}
	}
	return interfaces.SwInterfaceDetails{}, false
}

// --- Helpers ---

// toAddressWithPrefix converts a Go netip.Prefix to VPP ip_types.AddressWithPrefix.
func toAddressWithPrefix(p netip.Prefix) ip_types.AddressWithPrefix {
	addr := p.Addr()
	if addr.Is4() {
		a4 := addr.As4()
		var ip4 ip_types.IP4Address
		copy(ip4[:], a4[:])
		return ip_types.AddressWithPrefix{
			Address: ip_types.Address{
				Af: ip_types.ADDRESS_IP4,
				Un: ip_types.AddressUnionIP4(ip4),
			},
			Len: uint8(p.Bits()),
		}
	}
	a16 := addr.As16()
	var ip6 ip_types.IP6Address
	copy(ip6[:], a16[:])
	return ip_types.AddressWithPrefix{
		Address: ip_types.Address{
			Af: ip_types.ADDRESS_IP6,
			Un: ip_types.AddressUnionIP6(ip6),
		},
		Len: uint8(p.Bits()),
	}
}
