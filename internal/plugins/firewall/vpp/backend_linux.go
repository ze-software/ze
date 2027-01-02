// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- VPP firewall backend
// Related: timeout_linux.go -- the reply deadline and the typed timeout error
// Related: restored_linux.go -- the firewall after a VPP restart
// Related: link_hold_linux.go -- LinkHoldBackend marking, release, and refusal callbacks
// Related: deny_acl_linux.go -- waiting-tunnel deny ACL and shared aclMu lock

//go:build linux

package firewallvpp

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/bits"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"go.fd.io/govpp/adapter"
	"go.fd.io/govpp/api"
	govppacl "go.fd.io/govpp/binapi/acl"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/nat44_ed"
	"go.fd.io/govpp/binapi/nat_types"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/firewall"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/component/vpp/incarnation"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

type backend struct {
	mu              sync.Mutex
	connector       func() *vppcomp.Connector
	connectedFn     func() bool
	hold            *vppcomp.LinkHold
	unansweredApply atomic.Bool

	// aclIndexes maps desired "ze/<table>/<chain>" tags to discovered or
	// successfully created VPP indexes, including after a partial failure.
	aclIndexes map[string]uint32

	// lastApplied holds the tables from the most recent successful Apply
	// so ListTables can return them without querying VPP.
	lastApplied []firewall.Table

	// lastBoundIndexes holds the sorted VPP interface indexes that the most
	// recent successful reconcileWithOps bound ACLs to. Cleared at the start
	// of every pass so a failed pass marks nothing.
	lastBoundIndexes []uint32

	// refusedRaiseMu guards refusedRaiseFailures. It is a leaf lock never held
	// across VPP I/O or LinkHold calls.
	refusedRaiseMu sync.Mutex

	// refusedRaiseFailures records waiting links VPP refused to raise on the
	// most recent marking pass, cleared on the next clean release.
	refusedRaiseFailures []vppcomp.LinkReleaseFailure

	// limits is what VPP holds for the limit-rate terms. Nil when that is not
	// known, so the next apply looks for it in VPP first (classify_linux.go).
	limits *limitState

	// process is the VPP process limits describes (forgetRestartedProcess).
	process incarnation.Tracker

	// restored applies the firewall again after a VPP restart, on a LinkHold
	// wake (PPPoE session waiting), or every 30s after an unanswered pass or
	// link raise while links wait. Nil when the process has no EventBus, as in
	// a unit test.
	restored *restoredFollower

	// natEvents watches interface/created and interface/up for the outside NAT
	// interface and stale outside records, retrying failed reapplies every 30s.
	// Nil when the process has no EventBus, as in a unit test.
	natEvents *natEventFollower

	// natStateMu guards the four NAT event-tracking fields below. It is a leaf
	// lock never held across VPP I/O or firewall.ReapplyBackendWithCause.
	natStateMu sync.Mutex

	// outsideIfaceNames holds all configured NAT outside interface names from the
	// most recent successful apply, or empty when no NAT chain is active.
	outsideIfaceNames []string

	// outsideDevices answers the configured name of each outside interface by its VPP name,
	// where the two differ. An interface event has the VPP name.
	outsideDevices map[string]string

	// pendingOutsideIfaces lists configured NAT outside interfaces that did not
	// exist in VPP during the most recent apply.
	pendingOutsideIfaces []string

	// hasStaleInterfaceRecord is true when a ze-nat/outside record and its
	// interface-bound pool entry had to remain in VPP because the interface was
	// deleted before the entry could be removed.
	hasStaleInterfaceRecord bool

	// orphanNATMappings holds sorted surviving Ze-tagged NAT44 static mapping
	// tags when removeReplaced fails to delete departed Ze objects.
	orphanNATMappings []string
}

func (b *backend) setOrphanNATMappings(tags []string) {
	if b == nil {
		return
	}
	b.natStateMu.Lock()
	b.orphanNATMappings = slices.Clone(tags)
	b.natStateMu.Unlock()
}

func (b *backend) orphanNATMappingsSnapshot() []string {
	// refuse-by-default: guards checkFirewallVPPOrphanNAT -- nil backend holds no orphan NAT state
	if b == nil {
		return nil
	}
	b.natStateMu.Lock()
	out := slices.Clone(b.orphanNATMappings)
	b.natStateMu.Unlock()
	return out
}

func newBackend() (firewall.Backend, error) {
	b := &backend{
		connector:  vppcomp.GetActiveConnector,
		hold:       vppcomp.ActiveLinkHold(),
		aclIndexes: make(map[string]uint32),
	}
	b.restored = followRestoredInterfaces(b.hold, b.isConnected, b.connectionGeneration)
	b.natEvents = followNATInterfaceEvents(b.natEventState, b.configuredOutside)
	activeFirewallVPP.Store(b)
	return b, nil
}

// isConnected reports whether VPP currently has an active API connection.
// connector and connectedFn are set at construction and never mutated
// concurrently, so this reads them without b.mu to avoid blocking behind a
// slow Apply call.
func (b *backend) isConnected() bool {
	if b.connectedFn != nil {
		return b.connectedFn()
	}
	if b.connector == nil {
		return false
	}
	conn := b.connector()
	if conn == nil {
		return false
	}
	return conn.IsConnected()
}

// connectionGeneration answers which connection to VPP is active, and noConnection when none
// is. It reads connector as isConnected does.
func (b *backend) connectionGeneration() uint64 {
	if b.connector == nil {
		return noConnection
	}
	conn := b.connector()
	if conn == nil {
		return noConnection
	}
	generation, err := conn.ConnectionGeneration()
	// refuse-by-default: guards restoredFollower.settled -- the one error says that VPP is not connected
	if err != nil {
		return noConnection
	}
	return generation
}

var _ firewall.SettlingBackend = (*backend)(nil)

// InterfacesSettled reports whether the interfaces of VPP are those of its configuration. A
// VPP that restarted has none until the interface component made them again, and the
// restoredFollower applies the firewall then.
func (b *backend) InterfacesSettled() bool {
	if b.restored == nil {
		return b.isConnected() // No event bus, so nobody can say more.
	}
	return b.restored.settled()
}

func (b *backend) Apply(desired []firewall.Table) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.connector == nil {
		return fmt.Errorf("firewall-vpp: %w", firewall.ErrBackendNotReady)
	}
	conn := b.connector()
	if conn == nil {
		return fmt.Errorf("firewall-vpp: %w", firewall.ErrBackendNotReady)
	}
	if !conn.IsConnected() {
		return fmt.Errorf("firewall-vpp: %w", firewall.ErrBackendNotReady)
	}

	startGen, genErr := conn.ConnectionGeneration()
	ch, err := conn.NewChannel()
	if err != nil {
		if !conn.IsConnected() {
			return fmt.Errorf("firewall-vpp: %w: %w", firewall.ErrBackendNotReady, err)
		}
		return fmt.Errorf("firewall-vpp: new channel: %w", err)
	}
	defer ch.Close()

	b.forgetRestartedProcess(conn)

	// newGovppOps binds the reply deadline to the channel before the first
	// request goes out. govpp leaves a new channel on core.DefaultReplyTimeout,
	// which is 0 and means "wait forever" (timeout_linux.go).
	ops := newGovppOps(ch)
	ops.openStream = conn.NewStream
	applyErr := b.applyWithOps(ops, desired)
	if applyErr != nil {
		if genErr == nil {
			curGen, curErr := conn.ConnectionGeneration()
			if curErr != nil {
				return fmt.Errorf("%w: %w", errVPPConnectionLost, applyErr)
			}
			if curGen != startGen {
				return fmt.Errorf("%w: %w", errVPPConnectionLost, applyErr)
			}
		}
	}
	return applyErr
}

// applyWithOps reconciles and classifies the outcome. Every ops error reaches
// the caller through here, so this is the single place that can tell a wedged
// dataplane from a rejected ruleset (timeout_linux.go).
func (b *backend) applyWithOps(ops vppOps, desired []firewall.Table) error {
	return asDataplaneTimeout(b.reconcileWithOps(ops, desired))
}

// reconcileWithOps makes VPP hold desired and no other table of Ze's.
//
// An ACL that accepts the packets of a limited term is never live without a
// limit on them. So all that can be asked before a write is asked first, the new
// limits go in before the ACLs change, and the previous limits come out after. A
// failure before the removal is taken back in the opposite order (undoApply).
func (b *backend) reconcileWithOps(ops vppOps, desired []firewall.Table) error {
	b.lastBoundIndexes = nil

	limits, err := planLimits(desired)
	if err != nil {
		return fmt.Errorf("firewall-vpp: %w", err)
	}
	acls, err := planACLs(desired)
	if err != nil {
		return fmt.Errorf("firewall-vpp: %w", err)
	}
	nat, err := planNAT(desired)
	if err != nil {
		return fmt.Errorf("firewall-vpp: %w", err)
	}

	ifaces, err := ops.dumpInterfaces()
	if err != nil {
		return fmt.Errorf("firewall-vpp: %w", err)
	}
	nameIndex := interfaceNameIndex(ifaces)
	ifaceInsts := interfaceInstanceMap(ifaces, desired)

	heldACLs, err := b.discoverACLs(ops, desired)
	if err != nil {
		if flushesAbsentACLPlugin(err, desired) {
			b.aclIndexes = make(map[string]uint32)
			b.lastApplied = nil
			b.lastBoundIndexes = nil
			b.setNATState(nil, nil, false)
			b.setOrphanNATMappings(nil)
			b.natEvents.notifyApplied()
			return nil
		}
		return fmt.Errorf("firewall-vpp: %w", err)
	}
	bindings, err := readACLBindings(ops, nameIndex, ifaceInsts, heldACLs, acls)
	if err != nil {
		return fmt.Errorf("firewall-vpp: %w", err)
	}

	previous := b.limits
	if previous == nil {
		if previous, err = adoptLimits(ops); err != nil {
			return fmt.Errorf("firewall-vpp: read the limits that VPP holds: %w", err)
		}
	}
	previous.filtered = make(map[interface_types.InterfaceIndex]bool, len(bindings))
	for i := range bindings {
		previous.filtered[bindings[i].swIfIndex] = bindings[i].filtered
	}

	natState, err := readNATState(ops, nat, ifaces)
	if err != nil {
		return fmt.Errorf("firewall-vpp: %w", err)
	}

	next := newLimitState()
	newACLIndexes := make(map[string]uint32, len(acls))
	var undo []func() error
	if err := addLimits(ops, nameIndex, limits, previous, next, &undo); err != nil {
		return b.undoApply(err, undo)
	}
	if err := b.programACLs(ops, acls, heldACLs, newACLIndexes, &undo); err != nil {
		return b.undoApply(err, undo)
	}
	boundIndexes, err := bindACLs(ops, nameIndex, ifaceInsts, heldACLs, acls, newACLIndexes, &undo)
	if err != nil {
		return b.undoApply(err, undo)
	}
	if err := writeNAT(ops, natState, &undo); err != nil {
		return b.undoApply(err, undo)
	}

	if err := removeReplaced(ops, nameIndex, heldACLs, newACLIndexes, previous, next, natState); err != nil {
		b.setOrphanNATMappings(natState.remainingOrphanTags())
		b.limits = nil
		return sdk.RunningConfigLost(fmt.Errorf("firewall-vpp: %w", err),
			"backend vpp applied the new firewall rules, and could not remove the previous ones from VPP",
			"correct what the error above names")
	}
	b.aclIndexes = newACLIndexes
	b.limits = next
	b.lastBoundIndexes = boundIndexes
	b.setNATState(nat.OutsideInterfaces(), natState.pendingOutsideIfaces, natState.hasStaleInterfaceRecord)
	b.setOutsideDevices(nat)
	b.setOrphanNATMappings(nil)
	b.natEvents.notifyApplied()

	cp := make([]firewall.Table, len(desired))
	copy(cp, desired)
	b.lastApplied = cp
	return nil
}

// aclBinding is the ACL list of one interface before an apply.
type aclBinding struct {
	name      string
	swIfIndex interface_types.InterfaceIndex
	list      ifaceACLList

	// foreignInput and foreignOutput are the ACLs of other programs in list.
	foreignInput, foreignOutput []uint32

	// filtered says that list holds an ACL of Ze.
	filtered bool
}

// readACLBindings reads the ACL list of every interface, in the order of their
// names. It refuses an interface that has no room for the planned ACLs.
//
// An empty plan still needs every list, to detach the ACLs an earlier Ze left:
// process-local binding history cannot supply this.
func readACLBindings(
	ops vppOps,
	nameIndex map[string]interface_types.InterfaceIndex,
	ifaceInsts map[interface_types.InterfaceIndex]string,
	held map[uint32]aclDumpEntry,
	acls []plannedACL,
) ([]aclBinding, error) {
	owned := make(map[uint32]bool, len(held))
	for index := range held {
		owned[index] = true
	}
	bindings := make([]aclBinding, 0, len(nameIndex))
	for _, name := range slices.Sorted(maps.Keys(nameIndex)) {
		binding := aclBinding{name: name, swIfIndex: nameIndex[name]}
		ifaceInst := ifaceInsts[binding.swIfIndex]
		inputs, outputs := 0, 0
		for i := range acls {
			if !aclAppliesToInstance(acls[i].instance, ifaceInst) {
				continue
			}
			if acls[i].input {
				inputs++
			} else {
				outputs++
			}
		}
		var err error
		binding.list, err = ops.aclInterfaceListDump(binding.swIfIndex)
		if err != nil {
			return nil, fmt.Errorf("dump ACL list for interface %q: %w", name, err)
		}
		binding.foreignInput, binding.foreignOutput = splitForeign(binding.list, owned)
		binding.filtered = slices.ContainsFunc(binding.list.acls, func(index uint32) bool { return owned[index] })
		if err := refuseTooManyACLs(name, len(binding.foreignInput)+inputs, len(binding.foreignOutput)+outputs); err != nil {
			return nil, err
		}
		bindings = append(bindings, binding)
	}
	return bindings, nil
}

// refuseTooManyACLs refuses a list that VPP cannot count. It counts the list, and
// the input part of it, in one octet each: longer ones would wrap, and VPP would
// bind a few of the ACLs and report success.
func refuseTooManyACLs(name string, input, output int) error {
	if input+output <= math.MaxUint8 {
		return nil
	}
	var tb textbuf.Buffer
	return opererr.New(
		tb.Str("interface ").Quoted(name).Str(" needs ").Int(int64(input)).Str(" input and ").
			Int(int64(output)).Str(" output ACLs, and VPP holds at most ").Int(math.MaxUint8).
			Str(" on one interface").String(),
		"Ze keeps the ACLs that another program bound to the interface, and VPP counts all of them together",
		"remove the ACLs that another program bound to this interface, which vppctl show acl-plugin interface lists, or "+kernelFix)
}

// flushesAbsentACLPlugin answers whether an apply of no tables failed only
// because VPP holds no ACL messages. A configuration that drops the firewall
// restarts a VPP that Ze starts without acl_plugin.so, and that VPP holds no
// ACL to remove, so the flush has nothing left to do. With a table to program
// the same answer is a missing plugin, and the apply MUST fail.
func flushesAbsentACLPlugin(err error, desired []firewall.Table) bool {
	if len(desired) != 0 {
		return false
	}
	_, unknown := errors.AsType[*adapter.UnknownMsgError](err)
	return unknown
}

// discoverACLs refreshes ownership from VPP on every apply. Cached indexes can
// have been reused by a foreign controller after a VPP restart. MUST discover
// before updating or detaching; the answer includes legacy duplicates. It holds
// the rules of each ACL, which an undo writes back.
func (b *backend) discoverACLs(ops vppOps, desired []firewall.Table) (map[uint32]aclDumpEntry, error) {
	existing, err := ops.aclDump()
	if err != nil {
		return nil, fmt.Errorf("dump ACLs: %w", err)
	}
	desiredTags := desiredACLTags(desired)
	indexes := make(map[string]uint32, len(desiredTags))
	owned := make(map[uint32]aclDumpEntry)
	for _, entry := range existing {
		if !strings.HasPrefix(entry.Tag, aclTagPrefix) {
			continue
		}
		owned[entry.Index] = entry
		if !desiredTags[entry.Tag] {
			continue
		}
		if index, found := indexes[entry.Tag]; !found || entry.Index < index {
			indexes[entry.Tag] = entry.Index
		}
	}
	b.aclIndexes = indexes
	return owned, nil
}

func desiredACLTags(desired []firewall.Table) map[string]bool {
	tags := make(map[string]bool)
	for i := range desired {
		tbl := &desired[i]
		for j := range tbl.Chains {
			targets, err := expandChainACLTargets(tbl, &tbl.Chains[j])
			if err != nil {
				continue
			}
			for k := range targets {
				tags[targets[k].tag] = true
			}
		}
	}
	return tags
}

func interfaceInstanceMap(ifaces []vppInterface, desired []firewall.Table) map[interface_types.InterfaceIndex]string {
	out := make(map[interface_types.InterfaceIndex]string, len(ifaces))
	for _, iface := range ifaces {
		out[iface.Index] = instanceDefaultName
	}
	for i := range desired {
		topo := desired[i].Topology
		if topo == nil {
			continue
		}
		for j := range topo.Instances {
			inst := &topo.Instances[j]
			for _, member := range inst.Members {
				device, present := desired[i].InterfaceDevice(member)
				if !present {
					continue
				}
				if iface, ok := findVPPInterface(ifaces, device); ok {
					out[iface.Index] = inst.Name
				}
			}
		}
	}
	return out
}

// findVPPInterface finds the interface of a bound device, and nothing for "", the device of an
// interface that VPP does not have. A bound device is the name that VPP gives a port, so that
// name is compared first: an operator can name another interface as VPP names this port. The
// tag with the name that Ze gave comes second. It finds the interface when the device is still
// the configured name, because the interfaces that Ze manages are not those of VPP.
func findVPPInterface(ifaces []vppInterface, device string) (vppInterface, bool) {
	if device == "" {
		return vppInterface{}, false
	}
	for _, iface := range ifaces {
		if iface.Name == device {
			return iface, true
		}
	}
	for _, iface := range ifaces {
		if zeName, ok := vppcomp.InterfaceTagName(iface.Tag); ok && zeName == device {
			return iface, true
		}
	}
	return vppInterface{}, false
}

// splitForeign separates an interface's existing ACL list into
// foreign (non-ze) input and output slices, preserving order.
func splitForeign(existing ifaceACLList, zeACLs map[uint32]bool) (foreignInput, foreignOutput []uint32) {
	nInput := int(existing.nInput)
	for i, idx := range existing.acls {
		if zeACLs[idx] {
			continue
		}
		if i < nInput {
			foreignInput = append(foreignInput, idx)
		} else {
			foreignOutput = append(foreignOutput, idx)
		}
	}
	return foreignInput, foreignOutput
}

var _ firewall.RecordOnlyBackend = (*backend)(nil)

// readbackUnavailable is what an operator reads in show system drift. No single
// vppctl command lists both the ACLs and the NAT of VPP.
const readbackUnavailable = "Ze does not read the firewall back from VPP, " +
	"so it cannot tell whether VPP lost or changed a rule; " +
	"to see the rules VPP holds, run vppctl -s " + vppcomp.DefaultCLISocket + " show acl-plugin acl, " +
	"and for NAT run vppctl -s " + vppcomp.DefaultCLISocket + " show nat44 static mappings " +
	"and vppctl -s " + vppcomp.DefaultCLISocket + " show nat44 addresses"

// ReadbackUnavailable implements firewall.RecordOnlyBackend.
func (b *backend) ReadbackUnavailable() string { return readbackUnavailable }

// ListTables returns the tables of the last successful Apply. It does not ask
// VPP, which is why the backend is a firewall.RecordOnlyBackend.
func (b *backend) ListTables() ([]firewall.Table, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lastApplied == nil {
		return nil, nil
	}
	return b.lastApplied, nil
}

func (b *backend) GetCounters(tableName string) ([]firewall.ChainCounters, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	// VPP ACL has per-ACL counters but they require ACLStatsIntfCountersEnable
	// and a stats segment connection. Return empty for now; operators use
	// `vppctl show acl-plugin acl` for VPP-native counter inspection.
	return nil, nil
}

// Close ends the reapply after a VPP restart, stops the NAT interface-event
// follower and its retry timer, clears any pending NAT finding, and releases
// the lease on the VPP process. The VPP connection is owned by the vpp
// component. It does not wait for a reapply in progress, because the firewall
// engine calls it under a lock that reapply takes.
func (b *backend) Close() error {
	activeFirewallVPP.CompareAndSwap(b, nil)
	b.natEvents.Stop()
	b.setOrphanNATMappings(nil)
	b.clearPendingNATFinding()
	b.restored.Stop()
	return b.process.Close()
}

// govppOps is the production adapter implementing vppOps on top of a
// live GoVPP api.Channel.
type govppOps struct {
	ch api.Channel

	// openStream serves the call that VPP ends with a reply of its own, which a
	// channel cannot read (natOutputInterfaces).
	openStream func(context.Context, ...api.StreamOption) (api.Stream, error)
}

func (g *govppOps) dumpInterfaces() ([]vppInterface, error) {
	req := &interfaces.SwInterfaceDump{SwIfIndex: ^interface_types.InterfaceIndex(0)}
	rctx := g.ch.SendMultiRequest(req)
	var out []vppInterface
	for {
		d := &interfaces.SwInterfaceDetails{}
		last, err := rctx.ReceiveReply(d)
		if err != nil {
			return nil, fmt.Errorf("SwInterfaceDump: %w", err)
		}
		if last {
			break
		}
		out = append(out, vppInterface{
			Index: d.SwIfIndex,
			Name:  trimCString(d.InterfaceName),
			Tag:   trimCString(d.Tag),
		})
	}
	return out, nil
}

func (g *govppOps) interfaceIPv4Addrs(swIfIndex interface_types.InterfaceIndex) ([]netip.Addr, error) {
	rctx := g.ch.SendMultiRequest(&ip.IPAddressDump{
		SwIfIndex: swIfIndex,
		IsIPv6:    false,
	})
	var addrs []netip.Addr
	for {
		d := &ip.IPAddressDetails{}
		last, err := rctx.ReceiveReply(d)
		if err != nil {
			return nil, fmt.Errorf("IPAddressDump: %w", err)
		}
		if last {
			return addrs, nil
		}
		if d.Prefix.Address.Af != ip_types.ADDRESS_IP4 {
			continue
		}
		addrs = append(addrs, netip.AddrFrom4(d.Prefix.Address.Un.GetIP4()))
	}
}

func (g *govppOps) aclAddReplace(req *govppacl.ACLAddReplace) (uint32, error) {
	reply := &govppacl.ACLAddReplaceReply{}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return 0, fmt.Errorf("ACLAddReplace: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return 0, fmt.Errorf("ACLAddReplace: %w", apiErr)
	}
	return reply.ACLIndex, nil
}

func (g *govppOps) aclDel(aclIndex uint32) error {
	req := &govppacl.ACLDel{ACLIndex: aclIndex}
	reply := &govppacl.ACLDelReply{}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ACLDel: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("ACLDel: %w", apiErr)
	}
	return nil
}

func (g *govppOps) aclDump() ([]aclDumpEntry, error) {
	req := &govppacl.ACLDump{ACLIndex: ^uint32(0)}
	rctx := g.ch.SendMultiRequest(req)
	var entries []aclDumpEntry
	for {
		d := &govppacl.ACLDetails{}
		last, err := rctx.ReceiveReply(d)
		if err != nil {
			return nil, fmt.Errorf("ACLDump: %w", err)
		}
		if last {
			break
		}
		entries = append(entries, aclDumpEntry{
			Index: d.ACLIndex,
			Tag:   trimCString(d.Tag),
			Rules: d.R,
		})
	}
	return entries, nil
}

func (g *govppOps) aclInterfaceListDump(swIfIndex interface_types.InterfaceIndex) (ifaceACLList, error) {
	req := &govppacl.ACLInterfaceListDump{SwIfIndex: swIfIndex}
	rctx := g.ch.SendMultiRequest(req)
	var result ifaceACLList
	for {
		d := &govppacl.ACLInterfaceListDetails{}
		last, err := rctx.ReceiveReply(d)
		if err != nil {
			return ifaceACLList{}, fmt.Errorf("ACLInterfaceListDump: %w", err)
		}
		if last {
			break
		}
		if d.SwIfIndex == swIfIndex {
			result.nInput = d.NInput
			result.acls = d.Acls
		}
	}
	return result, nil
}

func (g *govppOps) aclInterfaceListDumpAll() (map[interface_types.InterfaceIndex]ifaceACLList, error) {
	req := &govppacl.ACLInterfaceListDump{SwIfIndex: ^interface_types.InterfaceIndex(0)}
	rctx := g.ch.SendMultiRequest(req)
	out := make(map[interface_types.InterfaceIndex]ifaceACLList)
	for {
		d := &govppacl.ACLInterfaceListDetails{}
		last, err := rctx.ReceiveReply(d)
		if err != nil {
			return nil, fmt.Errorf("ACLInterfaceListDump: %w", err)
		}
		if last {
			break
		}
		out[d.SwIfIndex] = ifaceACLList{
			nInput: d.NInput,
			acls:   slices.Clone(d.Acls),
		}
	}
	return out, nil
}

func (g *govppOps) aclInterfaceSetACLList(swIfIndex interface_types.InterfaceIndex, nInput uint8, acls []uint32) error {
	// refuseTooManyACLs refuses such a list with the interface named.
	if len(acls) > math.MaxUint8 {
		return fmt.Errorf("ACLInterfaceSetACLList: %d ACLs for one interface, and the message counts at most %d", len(acls), math.MaxUint8)
	}
	req := &govppacl.ACLInterfaceSetACLList{
		SwIfIndex: swIfIndex,
		Count:     uint8(len(acls)),
		NInput:    nInput,
		Acls:      acls,
	}
	reply := &govppacl.ACLInterfaceSetACLListReply{}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ACLInterfaceSetACLList: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("ACLInterfaceSetACLList: %w", apiErr)
	}
	return nil
}

func (g *govppOps) nat44RunningConfig() (nat44Config, error) {
	reply := &nat44_ed.Nat44ShowRunningConfigReply{}
	if err := g.ch.SendRequest(&nat44_ed.Nat44ShowRunningConfig{}).ReceiveReply(reply); err != nil {
		if _, absent := errors.AsType[*adapter.UnknownMsgError](err); absent {
			return nat44Config{pluginAbsent: true}, nil
		}
		return nat44Config{}, fmt.Errorf("Nat44ShowRunningConfig: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return nat44Config{}, fmt.Errorf("Nat44ShowRunningConfig: %w", apiErr)
	}
	return nat44ConfigFromReply(reply), nil
}

// nat44ConfigFromReply converts a VPP Nat44ShowRunningConfigReply into Ze's
// nat44Config. VPP v26.06 unconditionally sets NAT44_IS_ENDPOINT_DEPENDENT in
// reply.Flags even when NAT44-ED is disabled and leaves translation_buckets
// non-zero after disable, while nat44_plugin_enable always sets sessions > 0
// and nat44_plugin_disable zeroes sessions.
func nat44ConfigFromReply(reply *nat44_ed.Nat44ShowRunningConfigReply) nat44Config {
	return nat44Config{
		enabled:    reply.Sessions > 0,
		forwarding: reply.ForwardingEnabled,
		flags:      reply.Flags,
		insideVrf:  reply.InsideVrf,
		outsideVrf: reply.OutsideVrf,
	}
}

func (g *govppOps) nat44Enable() error {
	req := &nat44_ed.Nat44EdPluginEnableDisable{
		Enable: true,
		Flags:  nat44_ed.NAT44_IS_ENDPOINT_DEPENDENT,
	}
	reply := &nat44_ed.Nat44EdPluginEnableDisableReply{}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("Nat44EdPluginEnableDisable: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("Nat44EdPluginEnableDisable: %w", apiErr)
	}
	return nil
}

func (g *govppOps) nat44Disable() error {
	req := &nat44_ed.Nat44EdPluginEnableDisable{
		Enable: false,
	}
	reply := &nat44_ed.Nat44EdPluginEnableDisableReply{}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("Nat44EdPluginEnableDisable(disable): %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("Nat44EdPluginEnableDisable(disable): %w", apiErr)
	}
	return nil
}

func (g *govppOps) nat44SetForwarding(enable bool) error {
	req := &nat44_ed.Nat44ForwardingEnableDisable{Enable: enable}
	reply := &nat44_ed.Nat44ForwardingEnableDisableReply{}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("Nat44ForwardingEnableDisable: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("Nat44ForwardingEnableDisable: %w", apiErr)
	}
	return nil
}

func (g *govppOps) nat44AddressDump() ([]natPoolAddr, error) {
	rctx := g.ch.SendMultiRequest(&nat44_ed.Nat44AddressDump{})
	var addrs []natPoolAddr
	for {
		d := &nat44_ed.Nat44AddressDetails{}
		last, err := rctx.ReceiveReply(d)
		if err != nil {
			return nil, fmt.Errorf("Nat44AddressDump: %w", err)
		}
		if last {
			return addrs, nil
		}
		addrs = append(addrs, natPoolAddr{
			Addr:  netip.AddrFrom4(d.IPAddress),
			VrfID: d.VrfID,
		})
	}
}

func (g *govppOps) nat44AddDelAddressRange(first, last ip_types.IP4Address, vrfID uint32, isAdd bool) error {
	req := &nat44_ed.Nat44AddDelAddressRange{
		FirstIPAddress: first,
		LastIPAddress:  last,
		VrfID:          vrfID,
		IsAdd:          isAdd,
	}
	reply := &nat44_ed.Nat44AddDelAddressRangeReply{}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("Nat44AddDelAddressRange: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("Nat44AddDelAddressRange: %w", apiErr)
	}
	return nil
}

func (g *govppOps) nat44EdAddDelVrfTable(tableVrfID uint32, isAdd bool) error {
	req := &nat44_ed.Nat44EdAddDelVrfTable{
		TableVrfID: tableVrfID,
		IsAdd:      isAdd,
	}
	reply := &nat44_ed.Nat44EdAddDelVrfTableReply{}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("Nat44EdAddDelVrfTable: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("Nat44EdAddDelVrfTable: %w", apiErr)
	}
	return nil
}

func (g *govppOps) nat44EdAddDelVrfRoute(tableVrfID, vrfID uint32, isAdd bool) error {
	req := &nat44_ed.Nat44EdAddDelVrfRoute{
		TableVrfID: tableVrfID,
		VrfID:      vrfID,
		IsAdd:      isAdd,
	}
	reply := &nat44_ed.Nat44EdAddDelVrfRouteReply{}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("Nat44EdAddDelVrfRoute: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("Nat44EdAddDelVrfRoute: %w", apiErr)
	}
	return nil
}

// nat44EdVrfTablesDump queries VPP's NAT44-ED VRF routing table. VPP v26.06
// sends nat44_ed_vrf_tables_details even in response to nat44_ed_vrf_tables_v2_dump
// (mismatched reply message ID in GoVPP), so Ze calls nat44_ed_vrf_tables_dump directly.
func (g *govppOps) nat44EdVrfTablesDump() ([]natVRFTableEntry, error) {
	return g.dumpNATVRFTablesV1()
}

func (g *govppOps) dumpNATVRFTablesV1() ([]natVRFTableEntry, error) {
	rctx := g.ch.SendMultiRequest(&nat44_ed.Nat44EdVrfTablesDump{})
	var out []natVRFTableEntry
	for {
		d := &nat44_ed.Nat44EdVrfTablesDetails{}
		last, err := rctx.ReceiveReply(d)
		if err != nil {
			return nil, fmt.Errorf("Nat44EdVrfTablesDump: %w", err)
		}
		if last {
			return out, nil
		}
		out = append(out, normalizeNATVRFTableDetails(d.TableVrfID, d.VrfIds))
	}
}

func normalizeNATVRFTableDetails(tableVrfID uint32, rawIDs []uint32) natVRFTableEntry {
	tableID := normalizeVPPNATVRFID(tableVrfID)
	ids := make([]uint32, len(rawIDs))
	for i, raw := range rawIDs {
		ids[i] = normalizeVPPNATVRFID(raw)
	}
	return natVRFTableEntry{
		TableVrfID: tableID,
		VrfIDs:     ids,
	}
}

// normalizeVPPNATVRFID repairs VPP v26.06's byte-swapped VRF ID encoding in
// nat44_ed_vrf_tables_dump (vrf_ids encoded in host order while binapi decodes
// big-endian, e.g. 1001 -> 0xe9030000).
func normalizeVPPNATVRFID(raw uint32) uint32 {
	if swapped := bits.ReverseBytes32(raw); raw >= 0x01000000 && swapped < 0x00100000 {
		return swapped
	}
	return raw
}

func (g *govppOps) nat44InterfaceAddrDump() ([]interface_types.InterfaceIndex, error) {
	rctx := g.ch.SendMultiRequest(&nat44_ed.Nat44InterfaceAddrDump{})
	var out []interface_types.InterfaceIndex
	for {
		d := &nat44_ed.Nat44InterfaceAddrDetails{}
		last, err := rctx.ReceiveReply(d)
		if err != nil {
			return nil, fmt.Errorf("Nat44InterfaceAddrDump: %w", err)
		}
		if last {
			return out, nil
		}
		out = append(out, d.SwIfIndex)
	}
}

func (g *govppOps) nat44AddDelInterfaceAddr(swIfIndex interface_types.InterfaceIndex, isAdd bool) error {
	req := &nat44_ed.Nat44AddDelInterfaceAddr{
		IsAdd:     isAdd,
		SwIfIndex: swIfIndex,
	}
	reply := &nat44_ed.Nat44AddDelInterfaceAddrReply{}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("Nat44AddDelInterfaceAddr: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("Nat44AddDelInterfaceAddr: %w", apiErr)
	}
	return nil
}

func (g *govppOps) nat44AddDelStaticMapping(m natStaticMapping) error {
	req := &nat44_ed.Nat44AddDelStaticMappingV2{
		IsAdd:             m.IsAdd,
		Flags:             m.Flags,
		LocalIPAddress:    m.LocalAddr,
		ExternalIPAddress: m.ExternalAddr,
		Protocol:          m.Protocol,
		LocalPort:         m.LocalPort,
		ExternalPort:      m.ExternalPort,
		ExternalSwIfIndex: m.ExternalSwIfIndex,
		VrfID:             m.VrfID,
		Tag:               m.Tag,
	}
	reply := &nat44_ed.Nat44AddDelStaticMappingV2Reply{}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("Nat44AddDelStaticMappingV2: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("Nat44AddDelStaticMappingV2: %w", apiErr)
	}
	return nil
}

func (g *govppOps) nat44AddDelOutputInterface(swIfIndex interface_types.InterfaceIndex, isAdd bool) error {
	req := &nat44_ed.Nat44EdAddDelOutputInterface{
		IsAdd:     isAdd,
		SwIfIndex: swIfIndex,
	}
	reply := &nat44_ed.Nat44EdAddDelOutputInterfaceReply{}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("Nat44EdAddDelOutputInterface: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("Nat44EdAddDelOutputInterface: %w", apiErr)
	}
	return nil
}

func (g *govppOps) nat44AddDelInterfaceFeature(swIfIndex interface_types.InterfaceIndex, isInside, isAdd bool) error {
	flags := nat_types.NAT_IS_OUTSIDE
	if isInside {
		flags = nat_types.NAT_IS_INSIDE
	}
	req := &nat44_ed.Nat44InterfaceAddDelFeature{
		IsAdd:     isAdd,
		Flags:     flags,
		SwIfIndex: swIfIndex,
	}
	reply := &nat44_ed.Nat44InterfaceAddDelFeatureReply{}
	if err := g.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("Nat44InterfaceAddDelFeature: %w", err)
	}
	if apiErr := api.RetvalToVPPApiError(reply.Retval); apiErr != nil {
		return fmt.Errorf("Nat44InterfaceAddDelFeature: %w", apiErr)
	}
	return nil
}

func (g *govppOps) nat44StaticMappingDump() ([]natStaticMapping, error) {
	req := &nat44_ed.Nat44StaticMappingDump{}
	rctx := g.ch.SendMultiRequest(req)
	var entries []natStaticMapping
	for {
		d := &nat44_ed.Nat44StaticMappingDetails{}
		last, err := rctx.ReceiveReply(d)
		if err != nil {
			return nil, fmt.Errorf("Nat44StaticMappingDump: %w", err)
		}
		if last {
			break
		}
		entries = append(entries, natStaticMapping{
			Flags:             d.Flags,
			Tag:               trimCString(d.Tag),
			Protocol:          d.Protocol,
			LocalAddr:         d.LocalIPAddress,
			LocalPort:         d.LocalPort,
			ExternalAddr:      d.ExternalIPAddress,
			ExternalPort:      d.ExternalPort,
			ExternalSwIfIndex: d.ExternalSwIfIndex,
			VrfID:             d.VrfID,
		})
	}
	return entries, nil
}

func (g *govppOps) nat44InterfaceFeatureDump() ([]natIfaceFeature, error) {
	rctx := g.ch.SendMultiRequest(&nat44_ed.Nat44InterfaceDump{})
	var out []natIfaceFeature
	for {
		d := &nat44_ed.Nat44InterfaceDetails{}
		last, err := rctx.ReceiveReply(d)
		if err != nil {
			return nil, fmt.Errorf("Nat44InterfaceDump: %w", err)
		}
		if last {
			return out, nil
		}
		out = append(out, natIfaceFeature{
			SwIfIndex: d.SwIfIndex,
			Flags:     d.Flags,
		})
	}
}

func (g *govppOps) nat44OutputInterfaceDump() (out []interface_types.InterfaceIndex, err error) {
	if g.openStream == nil {
		return nil, fmt.Errorf("Nat44EdOutputInterfaceGet: stream opener not configured")
	}
	stream, err := g.openStream(context.Background(), core.WithReplyTimeout(vppReplyTimeout()))
	if err != nil {
		return nil, fmt.Errorf("Nat44EdOutputInterfaceGet: %w", err)
	}
	defer func() { err = errors.Join(err, stream.Close()) }()

	request := &nat44_ed.Nat44EdOutputInterfaceGet{}
	if err := stream.SendMsg(request); err != nil {
		return nil, fmt.Errorf("Nat44EdOutputInterfaceGet: %w", err)
	}
	for {
		message, err := stream.RecvMsg()
		if err != nil {
			return nil, fmt.Errorf("Nat44EdOutputInterfaceGet: %w", err)
		}
		switch reply := message.(type) {
		case *nat44_ed.Nat44EdOutputInterfaceDetails:
			out = append(out, reply.SwIfIndex)
		case *nat44_ed.Nat44EdOutputInterfaceGetReply:
			apiErr := api.RetvalToVPPApiError(reply.Retval)
			if apiErr == nil {
				return out, nil
			}
			if !errors.Is(apiErr, api.EAGAIN) {
				return nil, fmt.Errorf("Nat44EdOutputInterfaceGet: %w", apiErr)
			}
			request.Cursor = reply.Cursor
			if err := stream.SendMsg(request); err != nil {
				return nil, fmt.Errorf("Nat44EdOutputInterfaceGet: %w", err)
			}
		default: // The messages of VPP are an open set, and no other one answers this.
			return nil, fmt.Errorf("Nat44EdOutputInterfaceGet: unexpected reply %T", message)
		}
	}
}

func interfaceNameIndex(ifaces []vppInterface) map[string]interface_types.InterfaceIndex {
	out := make(map[string]interface_types.InterfaceIndex, len(ifaces))
	for _, iface := range ifaces {
		out[iface.Name] = iface.Index
	}
	return out
}

func trimCString(s string) string {
	before, _, _ := strings.Cut(s, "\x00")
	return before
}
