// Design: docs/research/vpp-deployment-reference.md -- VPP interface backend link-hold integration
// Overview: ifacevpp.go -- vppBackendImpl and shared backendState
// Related: monitor.go -- monitor silence while waiting and terminal-down publication
// Related: kept.go -- create/delete index invalidation and tunnel deny-ACL binding

package ifacevpp

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sync"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

// ifaceLinkOwnerName identifies the VPP interface backend in vpp.LinkHold.
const ifaceLinkOwnerName = "iface-vpp"

// ifaceLinkOwner holds the LinkOwner ID assigned during init().
var ifaceLinkOwner vppcomp.LinkOwner

// activeVPPConnector returns the process-wide VPP connector used for deny-ACL
// binding and link release. Unit tests override this seam.
var activeVPPConnector = vppcomp.GetActiveConnector

// resolveRaiseConnector adapts a *vppcomp.Connector to vppConnector for
// raiseInterfaceLink. Unit tests override this seam to route distinct
// *vppcomp.Connector instances to fake connectors without a live VPP socket.
var resolveRaiseConnector = func(conn *vppcomp.Connector) vppConnector {
	if conn == nil {
		return nil
	}
	return conn
}

// dataplaneRestarted queries hold for the same-process verdict of the latest
// VPP connection. Unit tests override this seam when no live ProcessLease peer
// exists.
var dataplaneRestarted = func(hold *vppcomp.LinkHold) bool {
	return hold.LastConnectRestarted()
}

// waitedGlobalMu guards activeWaitedWithoutMonitor, which carries waiting
// links across a backend or manager replacement while no interface monitor is
// listening so the next StartMonitor emits interface/up for any link that went
// up in between.
var (
	waitedGlobalMu             sync.Mutex
	activeWaitedWithoutMonitor = make(map[uint32]string)
)

// linkHold returns the LinkHold governing this backend, defaulting to the
// process-wide ActiveLinkHold so zero-initialized test backends work without
// extra setup.
func (b *vppBackendImpl) linkHold() *vppcomp.LinkHold {
	if b.hold != nil {
		return b.hold
	}
	return vppcomp.ActiveLinkHold()
}

// linkOwnerID returns the LinkOwner ID recorded in WaitingLink entries created
// by this backend.
func (b *vppBackendImpl) linkOwnerID() vppcomp.LinkOwner {
	if b.linkOwner != vppcomp.LinkOwnerUnspecified {
		return b.linkOwner
	}
	return ifaceLinkOwner
}

// isTunnelNeedsDenyACL reports whether kind is a tunnel encapsulation whose
// VPP data path passes packets while the interface is admin down (IPIP, GRE,
// GRETAP, WireGuard).
func isTunnelNeedsDenyACL(kind string) bool {
	switch kind {
	case vppDevTypeGRE, "gretap", vppDevTypeIPIP, vppDevTypeWireguard:
		return true
	default:
		return false
	}
}

// recordDenyACLTunnel marks idx as a tunnel interface that needs a deny ACL
// while waiting in LinkHold.
func (b *vppBackendImpl) recordDenyACLTunnel(idx uint32) {
	b.delMu.Lock()
	if b.denyACLTunnels == nil {
		b.denyACLTunnels = make(map[uint32]bool)
	}
	b.denyACLTunnels[idx] = true
	b.delMu.Unlock()
}

// isDenyACLTunnel reports whether idx was recorded as a tunnel requiring a
// deny ACL while waiting.
func (b *vppBackendImpl) isDenyACLTunnel(idx uint32) bool {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	return b.denyACLTunnels[idx]
}

// recordVLANParent remembers parentIdx for a VLAN sub-interface at subIdx.
func (b *vppBackendImpl) recordVLANParent(subIdx, parentIdx uint32) {
	b.delMu.Lock()
	if b.vlanParents == nil {
		b.vlanParents = make(map[uint32]uint32)
	}
	b.vlanParents[subIdx] = parentIdx
	b.delMu.Unlock()
}

// vlanParent returns the recorded parent sw_if_index for subIdx, if any.
func (b *vppBackendImpl) vlanParent(subIdx uint32) (uint32, bool) {
	b.delMu.Lock()
	defer b.delMu.Unlock()
	parent, ok := b.vlanParents[subIdx]
	return parent, ok
}

// waitingLinkFor builds the LinkHold WaitingLink descriptor for ifaceName at
// idx using live VPP details and locally tracked tunnel/VLAN metadata.
func (b *vppBackendImpl) waitingLinkFor(ifaceName string, idx interface_types.InterfaceIndex, details *interfaces.SwInterfaceDetails) vppcomp.WaitingLink {
	rawIdx := uint32(idx)
	link := vppcomp.WaitingLink{
		SwIfIndex: rawIdx,
		Name:      ifaceName,
		Owner:     b.linkOwnerID(),
	}
	if details != nil && details.Type == interface_types.IF_API_TYPE_SUB && details.SupSwIfIndex != rawIdx {
		link.HasParent = true
		link.ParentSwIfIndex = details.SupSwIfIndex
	} else if parentIdx, ok := b.vlanParent(rawIdx); ok && parentIdx != rawIdx {
		link.HasParent = true
		link.ParentSwIfIndex = parentIdx
	}
	if b.isDenyACLTunnel(rawIdx) {
		link.NeedsDenyACL = true
	} else if details != nil && tunnelDetailsNeedsDenyACL(details) {
		link.NeedsDenyACL = true
	}
	return link
}

func tunnelDetailsNeedsDenyACL(details *interfaces.SwInterfaceDetails) bool {
	if isTunnelNeedsDenyACL(vppInterfaceType(details)) {
		return true
	}
	return isTunnelNeedsDenyACL(trimCString(details.InterfaceDevType))
}

// requestAdminUpLocked asks LinkHold whether ifaceName at idx may go admin up
// now. When the hold keeps the link down, it records the link for monitor
// catch-up (if no monitor is listening) and returns nil without sending
// SwInterfaceSetFlags. The caller MUST hold opMu.
func (b *vppBackendImpl) requestAdminUpLocked(ifaceName string, idx interface_types.InterfaceIndex, details *interfaces.SwInterfaceDetails) error {
	waiting := b.waitingLinkFor(ifaceName, idx, details)
	if b.linkHold().RequestUp(waiting) {
		b.recordWaitedIfMonitorStopped(waiting.SwIfIndex, waiting.Name)
		return nil
	}
	return b.setAdminFlagsLocked("SetAdminUp", idx, interface_types.IF_STATUS_API_FLAG_ADMIN_UP)
}

// bindTunnelDenyACLLocked binds the waiting-tunnel deny ACL on idx before the
// tunnel creation returns (and therefore before any address is installed on
// it). When the hold is off it is a no-op. The caller MUST hold opMu.
func (b *vppBackendImpl) bindTunnelDenyACLLocked(name string, idx interface_types.InterfaceIndex) error {
	hold := b.linkHold()
	if !hold.DesiredHold() {
		return nil
	}
	if b.bindDenyACLFn != nil {
		return b.bindDenyACLFn(uint32(idx))
	}
	conn := activeVPPConnector()
	if conn == nil {
		return fmt.Errorf("ifacevpp: tunnel %q cannot bind deny ACL: %w", name, iface.ErrBackendNotConnected)
	}
	return hold.BindDenyACL(conn, uint32(idx))
}

// BeginOpenCommit notifies LinkHold that an interface configuration commit has
// opened so newly created or raised links wait for that commit's firewall
// apply or commit end.
func (b *vppBackendImpl) BeginOpenCommit() {
	b.linkHold().BeginOpenCommit()
}

// EndOpenCommit notifies LinkHold that an open interface configuration commit
// has ended (accepted or undone).
func (b *vppBackendImpl) EndOpenCommit() {
	b.linkHold().EndOpenCommit()
}

// HasWaitingLinks reports whether any link outside an open commit is waiting
// in LinkHold.
func (b *vppBackendImpl) HasWaitingLinks() bool {
	return b.linkHold().HasWaitingLinks(true)
}

// ReleaseWaitingLinksWhenHoldOff sweeps leftover deny ACLs and raises any
// waiting links once the link hold is off. When the hold is still on it does
// nothing and returns nil. A missing answer from VPP wraps
// iface.ErrBackendTimeout so the caller can retry on its timer.
func (b *vppBackendImpl) ReleaseWaitingLinksWhenHoldOff() error {
	hold := b.linkHold()
	if hold.DesiredHold() {
		return nil
	}
	conn := b.releaseConnector()
	if conn == nil {
		if !hold.HasWaitingLinks(true) {
			return nil
		}
		return fmt.Errorf("ifacevpp: release waiting links: %w", iface.ErrBackendNotConnected)
	}
	var errs []error
	if err := hold.SweepDenyACLs(conn, nil); err != nil {
		errs = append(errs, classifyReleaseSweepError(err))
	}
	report := hold.ReleaseWaiting(conn, false)
	for i := range report.Failures {
		errs = append(errs, releaseFailureError(report.Failures[i]))
	}
	return errors.Join(errs...)
}

func (b *vppBackendImpl) releaseConnector() *vppcomp.Connector {
	if b.releaseConnFn != nil {
		return b.releaseConnFn()
	}
	return activeVPPConnector()
}

// raiseInterfaceLink is the vpp.RaiseFunc registered for iface-vpp. It opens a
// fresh GoVPP channel on conn (the connection of the moment, never the
// creation connection), sends SwInterfaceSetFlags(ADMIN_UP), and translates
// any failure through channelSet.explain into vpp.RaiseResult.
func raiseInterfaceLink(conn *vppcomp.Connector, link vppcomp.WaitingLink) vppcomp.RaiseResult {
	connector := resolveRaiseConnector(conn)
	if connector == nil {
		return vppcomp.RaiseResult{
			Outcome: vppcomp.RaiseNotConnected,
			Err:     iface.ErrBackendNotConnected,
		}
	}
	return raiseLinkOnConnector(connector, link)
}

type generationSource interface {
	ConnectionGeneration() (uint64, error)
}

func raiseLinkOnConnector(connector vppConnector, link vppcomp.WaitingLink) vppcomp.RaiseResult {
	if !connector.IsConnected() {
		return vppcomp.RaiseResult{
			Outcome: vppcomp.RaiseNotConnected,
			Err:     iface.ErrBackendNotConnected,
		}
	}
	var genFn func() (uint64, error)
	if gc, ok := connector.(generationSource); ok {
		genFn = gc.ConnectionGeneration
	}
	set := &channelSet{generation: genFn}
	gen, err := set.connection()
	if err != nil {
		return classifyRaiseError(err)
	}
	ch, err := connector.NewChannel()
	if err != nil {
		if gone := set.lost(gen); gone != nil {
			return vppcomp.RaiseResult{
				Outcome: vppcomp.RaiseNotConnected,
				Err:     fmt.Errorf("%w: %w", gone, err),
			}
		}
		if !connector.IsConnected() {
			return vppcomp.RaiseResult{
				Outcome: vppcomp.RaiseNotConnected,
				Err:     fmt.Errorf("%w: %w", iface.ErrBackendNotConnected, err),
			}
		}
		return classifyRaiseError(set.explain(gen, err))
	}
	defer ch.Close()
	if gone := set.lost(gen); gone != nil {
		return vppcomp.RaiseResult{
			Outcome: vppcomp.RaiseNotConnected,
			Err:     gone,
		}
	}
	req := &interfaces.SwInterfaceSetFlags{
		SwIfIndex: interface_types.InterfaceIndex(link.SwIfIndex),
		Flags:     interface_types.IF_STATUS_API_FLAG_ADMIN_UP,
	}
	reply := &interfaces.SwInterfaceSetFlagsReply{}
	err = ch.SendRequest(req).ReceiveReply(reply)
	if err != nil {
		return classifyRaiseError(set.explain(gen, err))
	}
	if reply.Retval != 0 {
		vppErr := api.RetvalToVPPApiError(reply.Retval)
		return vppcomp.RaiseResult{
			Outcome: vppcomp.RaiseRefused,
			Err:     fmt.Errorf("ifacevpp: SetAdminUp(%s, sw_if_index %d): %w", link.Name, link.SwIfIndex, vppErr),
		}
	}
	return vppcomp.RaiseResult{Outcome: vppcomp.RaiseUp}
}

func classifyRaiseError(err error) vppcomp.RaiseResult {
	if err == nil {
		return vppcomp.RaiseResult{Outcome: vppcomp.RaiseUp}
	}
	if errors.Is(err, iface.ErrBackendTimeout) {
		return vppcomp.RaiseResult{Outcome: vppcomp.RaiseNoAnswer, Err: err}
	}
	if errors.Is(err, core.ErrReplyTimeout) {
		return vppcomp.RaiseResult{Outcome: vppcomp.RaiseNoAnswer, Err: err}
	}
	if errors.Is(err, iface.ErrBackendNotConnected) {
		return vppcomp.RaiseResult{Outcome: vppcomp.RaiseNotConnected, Err: err}
	}
	if errors.Is(err, core.ErrNotConnected) {
		return vppcomp.RaiseResult{Outcome: vppcomp.RaiseNotConnected, Err: err}
	}
	return vppcomp.RaiseResult{Outcome: vppcomp.RaiseRefused, Err: err}
}

func classifyReleaseSweepError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, iface.ErrBackendTimeout) {
		return fmt.Errorf("ifacevpp: sweep deny ACLs: %w", err)
	}
	if errors.Is(err, core.ErrReplyTimeout) {
		return fmt.Errorf("ifacevpp: sweep deny ACLs: %w: %w", iface.ErrBackendTimeout, err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("ifacevpp: sweep deny ACLs: %w: %w", iface.ErrBackendTimeout, err)
	}
	if errors.Is(err, iface.ErrBackendNotConnected) {
		return fmt.Errorf("ifacevpp: sweep deny ACLs: %w", err)
	}
	if errors.Is(err, core.ErrNotConnected) {
		return fmt.Errorf("ifacevpp: sweep deny ACLs: %w: %w", iface.ErrBackendNotConnected, err)
	}
	return fmt.Errorf("ifacevpp: sweep deny ACLs: %w", err)
}

func releaseFailureError(f vppcomp.LinkReleaseFailure) error {
	err := f.Result.Err
	switch f.Result.Outcome {
	case vppcomp.RaiseUp:
		return nil
	case vppcomp.RaiseNoAnswer:
		if err == nil {
			return fmt.Errorf("ifacevpp: raise %s (sw_if_index %d): %w", f.Link.Name, f.Link.SwIfIndex, iface.ErrBackendTimeout)
		}
		if errors.Is(err, iface.ErrBackendTimeout) {
			return fmt.Errorf("ifacevpp: raise %s (sw_if_index %d): %w", f.Link.Name, f.Link.SwIfIndex, err)
		}
		return fmt.Errorf("ifacevpp: raise %s (sw_if_index %d): %w: %w", f.Link.Name, f.Link.SwIfIndex, iface.ErrBackendTimeout, err)
	case vppcomp.RaiseNotConnected:
		if err == nil {
			return fmt.Errorf("ifacevpp: raise %s (sw_if_index %d): %w", f.Link.Name, f.Link.SwIfIndex, iface.ErrBackendNotConnected)
		}
		if errors.Is(err, iface.ErrBackendNotConnected) {
			return fmt.Errorf("ifacevpp: raise %s (sw_if_index %d): %w", f.Link.Name, f.Link.SwIfIndex, err)
		}
		return fmt.Errorf("ifacevpp: raise %s (sw_if_index %d): %w: %w", f.Link.Name, f.Link.SwIfIndex, iface.ErrBackendNotConnected, err)
	case vppcomp.RaiseUnspecified, vppcomp.RaiseRefused:
		if err == nil {
			return fmt.Errorf("ifacevpp: raise %s (sw_if_index %d) refused", f.Link.Name, f.Link.SwIfIndex)
		}
		return fmt.Errorf("ifacevpp: raise %s (sw_if_index %d): %w", f.Link.Name, f.Link.SwIfIndex, err)
	default:
		// Open fallback for external RaiseOutcome values.
		if err == nil {
			return fmt.Errorf("ifacevpp: raise %s (sw_if_index %d) failed (%s)", f.Link.Name, f.Link.SwIfIndex, f.Result.Outcome)
		}
		return fmt.Errorf("ifacevpp: raise %s (sw_if_index %d): %w", f.Link.Name, f.Link.SwIfIndex, err)
	}
}

func (b *vppBackendImpl) recordWaitedIfMonitorStopped(idx uint32, name string) {
	b.monMu.Lock()
	running := b.mon != nil
	if !running {
		if b.waitedBeforeMonitor == nil {
			b.waitedBeforeMonitor = make(map[uint32]string)
		}
		b.waitedBeforeMonitor[idx] = name
	}
	b.monMu.Unlock()
	if !running && b.hold == nil {
		waitedGlobalMu.Lock()
		activeWaitedWithoutMonitor[idx] = name
		waitedGlobalMu.Unlock()
	}
}

func (b *vppBackendImpl) forgetWaitedBeforeMonitor(idx uint32) {
	b.monMu.Lock()
	delete(b.waitedBeforeMonitor, idx)
	b.monMu.Unlock()
	if b.hold == nil {
		waitedGlobalMu.Lock()
		delete(activeWaitedWithoutMonitor, idx)
		waitedGlobalMu.Unlock()
	}
}

// snapshotWaitingOnMonitorStopLocked records every interface link still
// waiting in LinkHold when the monitor stops, so the next monitor that starts
// checks whether any of them went admin up while no monitor was listening.
// The caller MUST hold monMu.
func (b *vppBackendImpl) snapshotWaitingOnMonitorStopLocked() {
	owner := b.linkOwnerID()
	waiting := b.linkHold().WaitingLinks(false)
	if len(waiting) == 0 {
		return
	}
	if b.waitedBeforeMonitor == nil {
		b.waitedBeforeMonitor = make(map[uint32]string, len(waiting))
	}
	for _, link := range waiting {
		if link.Owner != owner {
			continue
		}
		b.waitedBeforeMonitor[link.SwIfIndex] = link.Name
	}
	if b.hold == nil {
		waitedGlobalMu.Lock()
		for _, link := range waiting {
			if link.Owner != owner {
				continue
			}
			activeWaitedWithoutMonitor[link.SwIfIndex] = link.Name
		}
		waitedGlobalMu.Unlock()
	}
}

// drainWaitedBeforeMonitorLocked returns and clears all links recorded while
// no monitor was listening, merged with links currently waiting in LinkHold
// for this owner. The caller MUST hold monMu.
func (b *vppBackendImpl) drainWaitedBeforeMonitorLocked() map[uint32]string {
	out := make(map[uint32]string)
	if len(b.waitedBeforeMonitor) > 0 {
		maps.Copy(out, b.waitedBeforeMonitor)
		clear(b.waitedBeforeMonitor)
	}
	if b.hold == nil {
		waitedGlobalMu.Lock()
		if len(activeWaitedWithoutMonitor) > 0 {
			maps.Copy(out, activeWaitedWithoutMonitor)
			clear(activeWaitedWithoutMonitor)
		}
		waitedGlobalMu.Unlock()
	}
	owner := b.linkOwnerID()
	for _, link := range b.linkHold().WaitingLinks(false) {
		if link.Owner != owner {
			continue
		}
		out[link.SwIfIndex] = link.Name
	}
	return out
}
