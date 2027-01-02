// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- VPP dataplane backend
// Overview: vpp.go -- the SA half of the same backend
// Related: vpp_readback.go -- SAD and SPD readback (ListSAs, ListPolicies)
// Related: vpp_numbers.go -- the number of Ze's SPD
// Related: vpp_takeover.go -- the SPD that an earlier ze left, which the bind takes over
// Related: vpp_binding.go -- the question whether VPP judges the packets of an interface

//go:build ze_vpp

package dataplane

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"net"
	"net/netip"
	"slices"
	"strconv"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipsec"
	"go.fd.io/govpp/binapi/ipsec_types"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The SECURITY POLICY half of the VPP IPsec backend: the SPD this backend creates,
// the interface it binds it to, and the entries it puts in it. vpp.go holds the
// SECURITY ASSOCIATION half, and the two meet at spdEntry, where a PROTECT policy
// resolves the SAD id InstallSA allocated for the SA it names.

// vppProtectMode refuses a PROTECT policy this backend would install WRONGLY.
//
// ipsec_spd_entry_v2 carries no mode at all. In the VPP model the mode lives on the
// SAD entry, as IPSEC_API_SAD_FLAG_IS_TUNNEL. A transport-mode policy and a
// tunnel-mode policy would therefore reach VPP as the same request. That is the
// silent-wrong-mode failure the netlink library guard was written to stop (kernelXFRMMode,
// dataplane.go). Reading p.Mode here is what keeps the two apart.
//
// It is reachable independently of IKE. internal/plugins/ospf/ipsec_install.go asks
// for ModeTransport today.
//
// A BYPASS policy carries no template, so it needs no mode at all (SPActionBypass,
// dataplane.go) and never reaches this check.
//
// Refusing is the minimum ai/rules/protocol.md allows. Implementing transport mode
// here means the GoVPP SAD tunnel flag plus the matching SPD entry, and it is the better
// answer whenever someone can test it against a real VPP.
func vppProtectMode(mode uint8) error {
	if mode != ModeTunnel {
		return fmt.Errorf(
			"%w: vpp: policy mode %d is not implemented by this backend, which builds tunnel-mode SPD entries only; installing it would program tunnel mode and report success",
			ErrNotSupported, mode)
	}
	return nil
}

// vppPortRange converts a port selector to the inclusive range an SPD entry takes.
//
// PortMatch is either every port or exactly one (AnyPortMatch and ExactPortMatch,
// dataplane.go), and both are ranges. A partial mask is neither, so it is refused
// rather than widened.
func vppPortRange(m PortMatch) (start, stop uint16, err error) {
	switch m.Mask {
	case 0:
		return 0, math.MaxUint16, nil
	case math.MaxUint16:
		return m.Port, m.Port, nil
	}
	return 0, 0, fmt.Errorf(
		"%w: vpp: port mask %#04x names no contiguous port range, and an SPD entry carries a range",
		ErrNotSupported, m.Mask)
}

// vppICMPSelectorError refuses an ICMP type/code or any other selector that
// VPP's matcher would ignore. TCP, UDP and SCTP are its port-aware protocols.
//
// RFC 4301 Section 4.4.1.1: "If the Next Layer Protocol value is ICMP, then there is a
// 16-bit selector for the ICMP message type and code."
//
// VPP's SPD has no such selector. Its policy match reads the port ranges only for TCP,
// UDP and SCTP and returns the policy before comparing them for every other protocol
// (src/vnet/ipsec/ipsec_output.h, ipsec_output_policy_match and
// ipsec6_output_policy_match: "if (PREDICT_FALSE ((pr != IP_PROTOCOL_TCP) && (pr !=
// IP_PROTOCOL_UDP) && (pr != IP_PROTOCOL_SCTP))) return p;"). An entry for one ICMP type would therefore
// match EVERY ICMP message: a discard written for redirects would drop echo too, and a
// bypass written for echo would pass every ICMP message in the clear. It is refused
// rather than installed wider than written, with ErrSAOptionRefused: a working backend
// refusing what the entry asks for, never ErrNotSupported, which the engine reads as a
// platform without IPsec and keeps the Child SA degraded (isXFRMUnsupported).
func vppICMPSelectorError(p SPParams) error {
	if p.SrcPort.IsAny() && p.DstPort.IsAny() {
		return nil
	}
	// The same matcher limitation applies to every non-TCP/UDP/SCTP selector,
	// including UDP-Lite ports and MH Type. Refuse before emitting a widened SPD.
	switch p.UpperProto {
	case 6, 17, 132:
		return nil
	}
	if !IsICMPProto(p.UpperProto) {
		// The entry carries its role and, for a Child SA, its peer, but not the policy
		// name or the traffic-selector number, so those stay placeholders. Setting a
		// side that is already any to any changes nothing, so both sides are named.
		peer := "<peer>"
		if p.Owner != "" {
			peer = p.Owner
		}
		var fix textbuf.Buffer
		// Only the two roles an operator writes ports for name their own command; any
		// other role names both, since the entry does not say which config holds it.
		//exhaustive:ignore
		switch p.Role {
		case PolicyRoleOperator:
			fix.Str("set vpn ipsec policy <name> local port any; set vpn ipsec policy <name> remote port any")
		case PolicyRoleChildSA:
			fix.Str("set vpn ipsec site-to-site peer ").Str(peer).Str(" traffic-selector <n> local port any; ").
				Str("set vpn ipsec site-to-site peer ").Str(peer).Str(" traffic-selector <n> remote port any")
		default:
			fix.Str("set vpn ipsec policy <name> local port any; set vpn ipsec policy <name> remote port any, or ").
				Str("set vpn ipsec site-to-site peer ").Str(peer).Str(" traffic-selector <n> local port any; ").
				Str("set vpn ipsec site-to-site peer ").Str(peer).Str(" traffic-selector <n> remote port any")
		}
		var problem textbuf.Buffer
		problem.Str("vpp: protocol ").Uint8(p.UpperProto).Str(" has a constrained selector that this backend cannot match")
		return opererr.Wrap(ErrSAOptionRefused, problem.String(),
			"VPP's SPD compares ports only for TCP, UDP and SCTP, so installing this selector would match every packet of that protocol; set both ports of the entry to any",
			fix.String())
	}
	peer := "<peer>"
	if p.Owner != "" {
		peer = p.Owner
	}
	var fix textbuf.Buffer
	// Only the two roles an operator writes ICMP selectors for name their own
	// command; any other role names both, since the entry does not say which
	// config holds it.
	//exhaustive:ignore
	switch p.Role {
	case PolicyRoleOperator:
		fix.Str("set vpn ipsec policy <name> icmp-type any; delete vpn ipsec policy <name> icmp-code")
	case PolicyRoleChildSA:
		fix.Str("set vpn ipsec site-to-site peer ").Str(peer).Str(" traffic-selector <n> local port any; ").
			Str("set vpn ipsec site-to-site peer ").Str(peer).Str(" traffic-selector <n> remote port any")
	default:
		fix.Str("set vpn ipsec policy <name> icmp-type any; delete vpn ipsec policy <name> icmp-code, or ").
			Str("set vpn ipsec site-to-site peer ").Str(peer).Str(" traffic-selector <n> local port any; ").
			Str("set vpn ipsec site-to-site peer ").Str(peer).Str(" traffic-selector <n> remote port any")
	}
	var problem textbuf.Buffer
	problem.Str("vpp: protocol ").Uint8(p.UpperProto).
		Str(" has an ICMP type ").Uint16(p.SrcPort.Port).
		Str(" / code ").Uint16(p.DstPort.Port).
		Str(" selector that this backend cannot match")
	return opererr.Wrap(ErrSAOptionRefused, problem.String(),
		"VPP's SPD compares ports only for TCP, UDP and SCTP, so installing an ICMP type or code selector would match every ICMP message; remove icmp-type and icmp-code from the entry, or program it on the Linux XFRM dataplane",
		fix.String())
}

// vppICMPErrorReturnError refuses a policy that asks for the RFC 4301 Section 6.2
// return-SA mapping of an outbound ICMP error.
//
// RFC 4301 Section 6.2: "The implementation extracts the header for the packet that
// triggered the error (from the ICMP message payload), reverses the source and
// destination IP address fields, extracts the protocol field, and reverses the port
// fields (if accessible)." VPP's outbound SPD lookup classifies a packet on its own
// header alone (ipsec_output_policy_match, src/vnet/ipsec/ipsec_output.h), and no node
// under src/vnet/ipsec reads the header an ICMP error embeds, so an error that matches
// no entry is never mapped to the SA of the traffic it reports.
func vppICMPErrorReturnError(p SPParams) error {
	if err := vppICMPErrorCheckError(p.ICMPErrorReturn); err != nil {
		return fmt.Errorf("vpp: policy: %w", err)
	}
	return nil
}

// vppResolveInterfaceAddrs reads the logical interface's IP addresses from the
// iface resolver and returns the deduplicated, sorted non-unspecified,
// non-loopback, non-link-local addresses suitable for WAN IKE UDP 500/4500 bypass.
func vppResolveInterfaceAddrs(name string) ([]netip.Addr, error) {
	infos, err := iface.Addresses(name)
	if err != nil {
		return nil, err
	}
	return vppNormalizeWANIKEAddrs(infos), nil
}

func vppNormalizeWANIKEAddrs(infos []iface.AddrInfo) []netip.Addr {
	out := make([]netip.Addr, 0, len(infos))
	for i := range infos {
		if infos[i].LinkLocal {
			continue
		}
		addr, err := netip.ParseAddr(infos[i].Address)
		if err != nil {
			continue
		}
		addr = addr.Unmap()
		if addr.IsUnspecified() {
			continue
		}
		if addr.IsLoopback() {
			continue
		}
		if addr.IsLinkLocalUnicast() {
			continue
		}
		if addr.IsMulticast() {
			continue
		}
		out = append(out, addr)
	}
	slices.SortFunc(out, netip.Addr.Compare)
	return slices.Compact(out)
}

func (b *vppBackend) resolveIndex(name string) (uint32, error) {
	if b.resolveVPPIndex != nil {
		return b.resolveVPPIndex(name)
	}
	return iface.ResolveVPPIndex(name)
}

func (b *vppBackend) resolveAddrs(name string) ([]netip.Addr, error) {
	if b.resolveInterfaceAddrs != nil {
		return b.resolveInterfaceAddrs(name)
	}
	return vppResolveInterfaceAddrs(name)
}

func vppPolicyInterfaceUnsetError() error {
	return opererr.Wrap(
		ErrPolicyInterfaceUnresolvable,
		"vpp: IPsec WAN policy interface is not configured (vpn ipsec interface is unset)",
		"VPP has no node-wide SPD; a policy applies only to the interface Ze's SPD is bound to, so Ze cannot install Child SA or operator SPD entries until vpn ipsec interface is set",
		"set vpn ipsec interface <name>",
	)
}

func vppPolicyInterfaceResolveError(name string, err error) error {
	return opererr.Wrap(
		fmt.Errorf("%w: %w", ErrPolicyInterfaceUnresolvable, err),
		"vpp: cannot resolve IPsec WAN interface "+strconv.Quote(name)+" to a VPP interface",
		"without a resolved VPP sw_if_index Ze cannot bind its VPP SPD or program its Child SA and operator SPD entries; use show interface to find a VPP interface name",
		"show interface",
	)
}

func vppPolicyInterfaceAddrError(name string, err error) error {
	return opererr.Wrap(
		fmt.Errorf("%w: %w", ErrPolicyInterfaceUnresolvable, err),
		"vpp: cannot read local addresses of IPsec WAN interface "+strconv.Quote(name),
		"Ze needs the WAN interface's local addresses to install explicit IKE UDP 500/4500 bypass entries before binding its VPP SPD (RFC 4301 Section 5.2)",
		"show interface",
	)
}

// vppAnswered says that VPP answered want. On a live channel GoVPP makes an error of the
// retval, so a refusal arrives in err. A reply that was read without it holds the retval.
func vppAnswered(err error, retval int32, want api.VPPApiError) bool {
	if errors.Is(err, want) {
		return true
	}
	return retval == int32(want)
}

func vppSPDBindError(name string, swIfIndex, spdID uint32, retval int32, err error) error {
	if vppAnswered(err, retval, api.SYSCALL_ERROR_2) {
		cause := fmt.Errorf("%w: vpp ipsec_interface_add_del_spd sw_if_index=%d spd=%d: retval %d (VNET_API_ERROR_SYSCALL_ERROR_2)",
			ErrPolicyInterfaceSPDConflict, swIfIndex, spdID, int32(api.SYSCALL_ERROR_2))
		return opererr.Wrap(
			cause,
			"vpp: cannot bind IPsec SPD to interface "+strconv.Quote(name)+": the interface already holds another VPP SPD",
			"VPP allows at most one SPD per interface, so Ze cannot bind its SPD or enforce its Child SA and operator SPD entries on "+strconv.Quote(name)+". Find the number of the other SPD, and remove it with `vppctl ipsec spd del` and that number: Ze then goes on by itself within 10 seconds. Or pick another WAN interface with `set vpn ipsec interface`",
			"vppctl show ipsec spd bindings",
		)
	}
	if err == nil {
		err = fmt.Errorf("retval %d", retval)
	}
	cause := fmt.Errorf("vpp: ipsec spd %d bind to interface %q (sw_if_index %d): %w", spdID, name, swIfIndex, err)
	return opererr.Wrap(
		cause,
		"vpp: cannot bind IPsec SPD to interface "+strconv.Quote(name),
		"VPP refused ipsec_interface_add_del_spd, so Ze cannot enforce its Child SA and operator SPD entries on "+strconv.Quote(name),
		"vppctl show ipsec spd",
	)
}

// BindPolicyInterface resolves name to its VPP sw_if_index, creates Ze's SPD or takes
// over the one that an earlier ze left,
// installs WAN IKE UDP 500/4500 BYPASS entries, installs finals
// (PolicyRoleCatchAll) BEFORE binding the SPD to the interface. An interface that
// was bound before stays bound until ReleaseOldInterfaces.
//
// When bestEffort is false (reload), any final-entry refusal rolls back newly
// added finals, bypasses, and SPD before IpsecInterfaceAddDelSpd is sent. When
// bestEffort is true (start or retry), accepted finals stay, the interface still
// binds so tunnels recover (owner ruling 5c / C-1 Option A), and finalsErr returns
// the joined final-entry errors while bindErr stays nil.
func (b *vppBackend) BindPolicyInterface(name string, finals []SPParams, bestEffort bool) (bindErr, finalsErr error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	bindErr, finalsErr = b.bindPolicyInterfaceLocked(name, finals, bestEffort)
	if bindErr == nil && (bestEffort || finalsErr == nil) {
		b.desiredPolicyIface = name
	}
	return bindErr, finalsErr
}

// PolicyInterfaceBound says whether VPP judges the packets of the interface that name is now
// by Ze's SPD. An interface that came back counts as not bound, under another index and
// under the same one, where VPP still lists the binding (bindingLocked).
func (b *vppBackend) PolicyInterfaceBound(name string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	swIfIndex, err := b.resolveIndex(name)
	// refuse-by-default: guards PreBindPolicyInterfaceSetter -- an interface nobody can name is not bound, so the caller takes the path that binds and records the refusal
	if err != nil {
		return false
	}
	if b.spdID == 0 {
		return false
	}
	binding, err := b.bindingLocked(swIfIndex)
	// refuse-by-default: guards PreBindPolicyInterfaceSetter -- without an answer the interface is not bound, so the caller takes the path that asks again and records the refusal
	if err != nil {
		return false
	}
	return binding == vppBindingJudging
}

// SetPolicyInterface resolves the logical WAN interface name from `vpn ipsec
// interface` to its VPP sw_if_index (never parsing the name as an integer),
// ensures Ze's one SPD exists with IKE UDP 500/4500 BYPASS entries for the WAN
// interface's local addresses (RFC 4301 Section 5.2), binds the SPD to that
// interface, and unbinds any previously bound WAN interface in the same call.
//
// An empty name clears the configured WAN binding and releases any WAN-only IKE
// bypass entries that no live PROTECT entry references.
//
// On rebind from <a> to <b>, <b> is bound BEFORE <a> is unbound (VPP allows one
// SPD to bind multiple interfaces simultaneously), so a failure on <b> (such as
// <b> already holding a foreign SPD) leaves <a> bound and untouched.
//
// A call that names the interface that is bound already only follows its addresses. It
// releases no other one, because a commit that BindPolicyInterface served can still be
// refused (ReleaseOldInterfaces).
func (b *vppBackend) SetPolicyInterface(name string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	before := b.policySwIfIndex
	bindErr, finalsErr := b.bindPolicyInterfaceLocked(name, nil, false)
	if err := errors.Join(bindErr, finalsErr); err != nil {
		return err
	}
	b.desiredPolicyIface = name
	if b.policySwIfIndex == before {
		return nil
	}
	return b.releaseOldInterfacesLocked()
}

// ReleaseOldInterfaces implements PreBindPolicyInterfaceSetter.
func (b *vppBackend) ReleaseOldInterfaces() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.releaseOldInterfacesLocked()
}

func (b *vppBackend) emptySPDToDeleteLocked() bool {
	if b.policyIface != "" {
		return false
	}
	if b.desiredPolicyIface != "" {
		return false
	}
	if b.spdID == 0 {
		return false
	}
	if b.old != nil {
		return false
	}
	if len(b.spdBound) > 0 {
		return false
	}
	if len(b.spdEntries) > 0 {
		return false
	}
	if len(b.ikeBypass) > 0 {
		return false
	}
	return len(b.encapBypass) == 0
}

func (b *vppBackend) releaseOldInterfacesLocked() error {
	// 0 says that no bind named an interface, so nothing tells which one to keep.
	if b.policySwIfIndex == 0 {
		if b.emptySPDToDeleteLocked() {
			if err := b.deleteSPD(); err != nil {
				return vppReleaseError(err)
			}
		}
		return nil
	}
	if err := b.releaseOtherBindingsLocked(b.policySwIfIndex); err != nil {
		return vppReleaseError(err)
	}
	before := maps.Clone(b.wanIKEAddrs)
	err := b.syncWANIKEBypass(b.policyAddrs)
	if err == nil {
		return nil
	}
	// An address whose entries VPP kept stays recorded, and the next call tries it again.
	for local := range before {
		if len(b.ikeBypass[local]) > 0 {
			b.markWANIKEAddrsLocked([]netip.Addr{local})
		}
	}
	return vppReleaseError(err)
}

// vppReleaseError says that VPP keeps the rules of Ze on an interface that Ze leaves.
func vppReleaseError(err error) error {
	return opererr.Wrap(err,
		"vpp: VPP did not take the IPsec rules of Ze off an interface that the configuration does not name any more",
		"packets on that interface still meet these rules, and `unmatched discard` drops most of them. Ze tries again every 10 seconds. Restart VPP only when this stays: it ends all traffic until VPP is back, and packets can pass in the clear for a moment before Ze has its rules in again",
		vppcomp.RestartCommand())
}

// followWANAddrsLocked makes the IKE entries follow wantAddrs, the addresses of the interface
// that is bound now. While another one is bound too, its entries stay for it until
// ReleaseOldInterfaces. b.mu is held.
func (b *vppBackend) followWANAddrsLocked(wantAddrs []netip.Addr) error {
	b.policyAddrs = wantAddrs
	alone := true
	for swIfIndex := range b.spdBound {
		if swIfIndex != b.policySwIfIndex {
			alone = false
		}
	}
	if alone {
		return b.syncWANIKEBypass(wantAddrs)
	}
	if _, err := b.addWANIKEBypass(wantAddrs); err != nil {
		return err
	}
	b.markWANIKEAddrsLocked(wantAddrs)
	return nil
}

// markWANIKEAddrsLocked records addrs as those of a WAN interface. b.mu is held.
func (b *vppBackend) markWANIKEAddrsLocked(addrs []netip.Addr) {
	for _, local := range addrs {
		if b.wanIKEAddrs == nil {
			b.wanIKEAddrs = make(map[netip.Addr]bool)
		}
		b.wanIKEAddrs[local] = true
	}
}

// bindPolicyInterfaceLocked binds as BindPolicyInterface says, and remembers whether it did
// for a takeover that is not done yet (HoldTunnels). b.mu is held.
func (b *vppBackend) bindPolicyInterfaceLocked(name string, finals []SPParams, bestEffort bool) (bindErr, finalsErr error) {
	if name == "" {
		b.desiredFinals = nil
		return b.clearPolicyInterfaceLocked(), nil
	}
	bindErr, finalsErr = b.bindWANLocked(name, finals, bestEffort)
	if b.old != nil {
		b.old.bound = bindErr == nil && (bestEffort || finalsErr == nil)
	}
	return bindErr, finalsErr
}

func (b *vppBackend) bindWANLocked(name string, finals []SPParams, bestEffort bool) (bindErr, finalsErr error) {
	prevFinals := cloneSPParamsSlice(b.desiredFinals)
	prevIface := b.policyIface
	prevSwIfIndex := b.policySwIfIndex
	if len(finals) > 0 && bestEffort {
		b.desiredFinals = cloneSPParamsSlice(finals)
	}
	// Remember the configured WAN interface name when nothing is bound yet so a
	// late interface that appears before the next apply can bind lazily on the
	// next InstallPolicy. When an earlier interface is already bound (rebind
	// from <a> to <b>), keep <a> until <b> succeeds. On !bestEffort error, the
	// deferred cleanup restores both desiredFinals and policyIface.
	if b.policySwIfIndex == 0 {
		b.policyIface = name
	}
	defer func() {
		if bindErr == nil && finalsErr == nil {
			if len(finals) > 0 {
				b.desiredFinals = cloneSPParamsSlice(finals)
			}
			return
		}
		if !bestEffort {
			b.desiredFinals = prevFinals
			b.policyIface = prevIface
			b.policySwIfIndex = prevSwIfIndex
		}
	}()

	// Before the interface is looked for, so that the rules of an earlier ze are known, and
	// go with this one, even when the interface never comes.
	others, err := b.findOldRulesLocked()
	if err != nil {
		return err, nil
	}

	swIfIndex, wantAddrs, err := b.resolveWANBind(name)
	if err != nil {
		return err, nil
	}
	if b.spdID == 0 && len(others) > 0 {
		if err := b.refuseForeignSPDLocked(name, swIfIndex, others); err != nil {
			return err, nil
		}
	}

	binding := vppBindingNone
	if b.spdID != 0 {
		binding, err = b.bindingLocked(swIfIndex)
		if err != nil {
			return vppBindingUnknownError(name, err), nil
		}
	}

	// VPP judges the packets of this exact interface by Ze's SPD already: refresh the WAN
	// IKE bypass entries for any address change without re-binding. On best-effort retries,
	// and in a takeover, ensure that missing final entries go in cleanly.
	if binding == vppBindingJudging {
		b.policyIface = name
		b.policySwIfIndex = swIfIndex
		syncErr := b.followWANAddrsLocked(wantAddrs)
		var fErr error
		if len(finals) > 0 && (bestEffort || b.old != nil) {
			var added []ipsec_types.IpsecSpdEntryV2
			added, fErr = b.installPreBindFinalsLocked(finals, bestEffort)
			if fErr != nil && !bestEffort {
				fErr = errors.Join(fErr, b.rollbackPreBindFinalsLocked(added))
			}
		}
		return syncErr, fErr
	}
	if binding == vppBindingNone {
		delete(b.spdBound, swIfIndex)
	}

	madeSPD, err := b.ensureSPDCreated()
	if err != nil {
		return err, nil
	}

	// RFC 4301 Section 5.2: install explicit IKE UDP 500/4500 BYPASS entries
	// before binding the SPD so peer IKE crosses the WAN interface even before
	// any PROTECT entry exists.
	addedBypass, err := b.addWANIKEBypass(wantAddrs)
	if err != nil {
		rollbackErr := b.rollbackWANIKEBypass(addedBypass)
		if madeSPD {
			if len(b.spdBound) == 0 {
				rollbackErr = errors.Join(rollbackErr, b.deleteSPD())
			}
		}
		if rollbackErr != nil {
			return errors.Join(err, rollbackErr), nil
		}
		return err, nil
	}

	// Populate PolicyRoleCatchAll final entries into the SPD BEFORE binding the
	// interface so no inbound cleartext window exists once IpsecInterfaceAddDelSpd
	// activates IPsec features on the interface.
	toInstall := finals
	if len(toInstall) == 0 {
		toInstall = b.desiredFinals
	}
	var addedFinals []ipsec_types.IpsecSpdEntryV2
	var fErr error
	if len(toInstall) > 0 {
		addedFinals, fErr = b.installPreBindFinalsLocked(toInstall, bestEffort)
		if fErr != nil && !bestEffort {
			rollbackErr := errors.Join(
				b.rollbackPreBindFinalsLocked(addedFinals),
				b.rollbackWANIKEBypass(addedBypass),
			)
			if madeSPD {
				if len(b.spdBound) == 0 {
					rollbackErr = errors.Join(rollbackErr, b.deleteSPD())
				}
			}
			if rollbackErr != nil {
				return nil, errors.Join(fErr, rollbackErr)
			}
			return nil, fErr
		}
	}

	if err := b.attachSPDLocked(name, swIfIndex, binding); err != nil {
		rollbackErr := errors.Join(
			b.rollbackPreBindFinalsLocked(addedFinals),
			b.rollbackWANIKEBypass(addedBypass),
		)
		if madeSPD {
			if len(b.spdBound) == 0 {
				rollbackErr = errors.Join(rollbackErr, b.deleteSPD())
			}
		}
		if rollbackErr != nil {
			return errors.Join(err, rollbackErr), nil
		}
		return err, nil
	}

	b.policyIface = name
	b.policySwIfIndex = swIfIndex

	return b.followWANAddrsLocked(wantAddrs), fErr
}

// attachSPDLocked binds Ze's SPD to swIfIndex, where binding is what VPP answered last. A dead
// binding is taken away first, because VPP refuses to bind over it. That opens nothing: VPP
// judged no packet there. The SPD keeps all its entries. b.mu is held.
func (b *vppBackend) attachSPDLocked(name string, swIfIndex uint32, binding vppBinding) error {
	if binding == vppBindingDead {
		if err := b.unbindSPD(swIfIndex); err != nil {
			return err
		}
	}
	if err := b.bindSPDToInterface(name, swIfIndex); err != nil {
		return err
	}
	if binding == vppBindingDead {
		b.logger().Info("vpp: the IPsec WAN interface was made again with the same number, and the IPsec rules are in force on it again",
			"interface", name, "sw-if-index", swIfIndex)
	}
	return nil
}

// refuseForeignSPDLocked refuses an interface that holds one of others, the SPDs that Ze did
// not make, before anything is sent. Ze has no SPD then. b.mu is held.
func (b *vppBackend) refuseForeignSPDLocked(name string, swIfIndex uint32, others []uint32) error {
	bound, err := b.boundInterfacesLocked()
	if err != nil {
		return vppBindingUnknownError(name, err)
	}
	if !slices.Contains(bound, swIfIndex) {
		return nil
	}
	b.oldErr = vppOtherSPDError(name, others)
	return b.oldErr
}

func (b *vppBackend) resolveWANBind(name string) (uint32, []netip.Addr, error) {
	swIfIndex, err := b.resolveIndex(name)
	if err != nil {
		return 0, nil, vppPolicyInterfaceResolveError(name, err)
	}
	if swIfIndex == 0 {
		return 0, nil, vppPolicyInterfaceResolveError(name, errors.New("resolved VPP sw_if_index 0 is local0 and cannot hold an IPsec SPD"))
	}
	rawAddrs, err := b.resolveAddrs(name)
	if err != nil {
		return 0, nil, vppPolicyInterfaceAddrError(name, err)
	}
	return swIfIndex, canonicalWANIKEAddrs(rawAddrs), nil
}

func (b *vppBackend) installPreBindFinalsLocked(finals []SPParams, bestEffort bool) ([]ipsec_types.IpsecSpdEntryV2, error) {
	added := make([]ipsec_types.IpsecSpdEntryV2, 0, len(finals))
	var errs []error
	for i := range finals {
		p := finals[i]
		entry, addedEntry, installed, err := b.installSPDEntryIntoSPDLocked(&p)
		if addedEntry {
			added = append(added, entry)
		}
		if installed {
			b.recordDesiredPolicyLocked(entry, &p)
			b.recordDesiredFinalLocked(p)
		}
		if err != nil {
			if !bestEffort {
				return added, err
			}
			errs = append(errs, err)
		}
	}
	return added, errors.Join(errs...)
}

func (b *vppBackend) rollbackPreBindFinalsLocked(entries []ipsec_types.IpsecSpdEntryV2) error {
	var errs []error
	for _, entry := range slices.Backward(entries) {
		if _, err := b.removeRecordedSPDEntry(entry); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (b *vppBackend) clearPolicyInterfaceLocked() error {
	b.policyIface = ""
	if err := b.findOldAtCloseLocked(); err != nil {
		return vppReleaseError(err)
	}
	b.oldErr = nil
	// 0 is local0, which holds no SPD, so none is kept.
	if err := b.releaseOtherBindingsLocked(0); err != nil {
		return vppReleaseError(err)
	}
	b.policySwIfIndex = 0
	return b.syncWANIKEBypass(nil)
}

func canonicalWANIKEAddrs(addrs []netip.Addr) []netip.Addr {
	out := make([]netip.Addr, 0, len(addrs))
	for _, a := range addrs {
		if !a.IsValid() {
			continue
		}
		a = a.Unmap()
		if a.IsUnspecified() {
			continue
		}
		if a.IsLoopback() {
			continue
		}
		if a.IsLinkLocalUnicast() {
			continue
		}
		if a.IsMulticast() {
			continue
		}
		out = append(out, a)
	}
	slices.SortFunc(out, netip.Addr.Compare)
	return slices.Compact(out)
}

// addWANIKEBypass installs IKE UDP 500/4500 bypass entries for each address in
// wantAddrs that is not already in b.ikeBypass, returning what THIS call added
// so a failed bind can roll back only those entries. b.mu is held.
func (b *vppBackend) addWANIKEBypass(wantAddrs []netip.Addr) (map[netip.Addr][]ipsec_types.IpsecSpdEntryV2, error) {
	added := make(map[netip.Addr][]ipsec_types.IpsecSpdEntryV2, len(wantAddrs))
	for _, local := range wantAddrs {
		entries, err := b.ensureIKEBypass(local)
		if len(entries) > 0 {
			added[local] = entries
		}
		if err != nil {
			return added, err
		}
	}
	return added, nil
}

// rollbackWANIKEBypass removes entries that addWANIKEBypass just installed.
// b.mu is held.
func (b *vppBackend) rollbackWANIKEBypass(added map[netip.Addr][]ipsec_types.IpsecSpdEntryV2) error {
	var errs []error
	for local, entries := range added {
		if err := b.releaseIKEBypass(local, entries); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// syncWANIKEBypass updates b.wanIKEAddrs to match wantAddrs: ensures IKE bypass
// entries exist for every address in wantAddrs, and releases any formerly
// WAN-held address that is neither in wantAddrs nor referenced by a live
// PROTECT entry in b.protectLocal. b.mu is held.
func (b *vppBackend) syncWANIKEBypass(wantAddrs []netip.Addr) error {
	want := make(map[netip.Addr]bool, len(wantAddrs))
	var errs []error
	for _, local := range wantAddrs {
		want[local] = true
		if b.spdID == 0 {
			continue
		}
		if _, err := b.ensureIKEBypass(local); err != nil {
			errs = append(errs, err)
			continue
		}
		if b.wanIKEAddrs == nil {
			b.wanIKEAddrs = make(map[netip.Addr]bool)
		}
		b.wanIKEAddrs[local] = true
	}
	for old := range b.wanIKEAddrs {
		if want[old] {
			continue
		}
		delete(b.wanIKEAddrs, old)
		if b.protectUsesLocal(old) {
			continue
		}
		if err := b.releaseIKEBypass(old, slices.Clone(b.ikeBypass[old])); err != nil {
			errs = append(errs, err)
		}
	}
	if len(b.wanIKEAddrs) == 0 {
		b.wanIKEAddrs = nil
	}
	return errors.Join(errs...)
}

func (b *vppBackend) protectUsesLocal(local netip.Addr) bool {
	for _, other := range b.protectLocal {
		if other == local {
			return true
		}
	}
	return false
}

// bindSPDToInterface binds b.spdID to swIfIndex and records the binding in
// b.spdBound. b.mu is held and b.spdID != 0.
func (b *vppBackend) bindSPDToInterface(name string, swIfIndex uint32) error {
	if b.ch == nil {
		return vppSPDBindError(name, swIfIndex, b.spdID, 0, fmt.Errorf("%w: %s", ErrVPPRead, vppChannelClosedMsg))
	}
	reply := &ipsec.IpsecInterfaceAddDelSpdReply{}
	req := &ipsec.IpsecInterfaceAddDelSpd{
		IsAdd:     true,
		SwIfIndex: interface_types.InterfaceIndex(swIfIndex),
		SpdID:     b.spdID,
	}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return vppSPDBindError(name, swIfIndex, b.spdID, 0, err)
	}
	if reply.Retval != 0 {
		return vppSPDBindError(name, swIfIndex, b.spdID, reply.Retval, nil)
	}
	if b.spdBound == nil {
		b.spdBound = make(map[uint32]bool)
	}
	b.spdBound[swIfIndex] = true
	return nil
}

// RFC 4301 Section 4.4.1: "Every SPD SHOULD have a nominal, final entry that matches
// anything that is otherwise unmatched, and discards it."
//
// CatchAllSupported returns nil: VPP binds its single SPD to the configured WAN
// interface (`vpn ipsec interface`) and enforces IN and OUT final entries (`DISCARD`
// or `BYPASS`) on that bound SPD at math.MinInt32 (vppPriority).
func (b *vppBackend) CatchAllSupported() error {
	return nil
}

// AttachOverrideGuard declares there is nothing to guard: VPP's SPD lives in VPP, and
// a per-socket policy reaches only the kernel's XFRM, so no application can override
// VPP's SPD by setsockopt. Writing VPP's SPD needs its binary API socket.
func (b *vppBackend) AttachOverrideGuard() error {
	return fmt.Errorf("vpp: %w", ErrNoSocketPolicySPD)
}

// DetachOverrideGuard has nothing to remove.
func (b *vppBackend) DetachOverrideGuard() error { return nil }

// OverrideGuardState answers not applicable, for the reason AttachOverrideGuard gives.
func (b *vppBackend) OverrideGuardState() (OverrideGuardState, error) {
	return OverrideGuardState{Status: OverrideGuardNotApplicable}, nil
}

func (b *vppBackend) InstallPolicy(p SPParams) error {
	if err := vppRefuseKernelIfIndex(p); err != nil {
		return err
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	entry, installed, err := b.installPolicyLocked(&p)
	if installed {
		b.recordDesiredPolicyLocked(entry, &p)
		if p.Role == PolicyRoleCatchAll {
			b.recordDesiredFinalLocked(p)
		}
	}
	return err
}

func (b *vppBackend) installPolicyLocked(p *SPParams) (ipsec_types.IpsecSpdEntryV2, bool, error) {
	// The entry is built BEFORE resolving or creating the SPD, so a policy this
	// backend refuses (bad direction, transport mode, missing SA, constrained
	// non-TCP/UDP/SCTP selector, icmp-error-check) leaves no empty SPD bound to
	// an interface behind it. The add itself failing is the remaining path, and
	// undoSPD below closes it.
	entry, identity, err := b.spdEntry(*p)
	if err != nil {
		return entry, false, err
	}
	if err := b.installWaitsLocked(p.Role); err != nil {
		return entry, false, err
	}
	var local netip.Addr
	var encapKey vppTunnelEncapKey
	var hasEncap bool
	if entry.Policy == ipsec_types.IPSEC_API_SPD_ACTION_PROTECT {
		// RFC 4301 Section 5.2
		local, err = vppIKEEndpoint(*p)
		if err != nil {
			return entry, false, err
		}
		if entry.IsOutbound {
			encapKey, err = vppTunnelEncapBypassKey(*p, local)
			if err != nil {
				return entry, false, err
			}
			hasEncap = true
		}
	}

	swIfIndex, wantAddrs, err := b.vppPolicyInterface(*p)
	if err != nil {
		return entry, false, err
	}

	meta := vppSPDEntryMetaFor(*p)
	if entry.Policy != ipsec_types.IPSEC_API_SPD_ACTION_PROTECT {
		return b.installSPDEntry(swIfIndex, wantAddrs, entry, meta)
	}
	return b.installProtectEntry(swIfIndex, wantAddrs, entry, local, encapKey, hasEncap, identity, meta)
}

// installSPDEntryIntoSPDLocked sends one non-PROTECT policy directly into an
// existing b.spdID without calling ensureSPD or binding an unbound interface.
// Used by installPreBindFinalsLocked and VPP recovery replay so final entries
// populate unbound b.spdID ahead of bindSPDToInterface. b.mu is held.
func (b *vppBackend) installSPDEntryIntoSPDLocked(p *SPParams) (entry ipsec_types.IpsecSpdEntryV2, addedEntry, installed bool, err error) {
	entry, _, err = b.spdEntry(*p)
	if err != nil {
		return entry, false, false, err
	}
	entry.SpdID = b.spdID
	meta := vppSPDEntryMetaFor(*p)
	addedEntry, installed, err = b.sendAndRecordTemplateFreeLocked(entry, meta)
	return entry, addedEntry, installed, err
}

func (b *vppBackend) sendAndRecordTemplateFreeLocked(entry ipsec_types.IpsecSpdEntryV2, meta vppSPDEntryMeta) (addedEntry, installed bool, err error) {
	needAdd := true
	alreadyHeld := slices.Contains(b.spdEntries, entry)
	if alreadyHeld {
		present, dumpErr := b.spdEntryPresent(entry)
		if dumpErr != nil {
			return false, false, dumpErr
		}
		needAdd = !present
	} else if b.keepOldEntryLocked(entry) {
		needAdd = false
	}
	if needAdd {
		if err := b.sendSPDEntry(true, entry); err != nil {
			return false, false, err
		}
		addedEntry = true
	}
	if !alreadyHeld {
		b.spdEntries = append(b.spdEntries, entry)
	}
	if b.spdMeta == nil {
		b.spdMeta = make(map[ipsec_types.IpsecSpdEntryV2]vppSPDEntryMeta)
	}
	b.spdMeta[entry] = meta
	return addedEntry, true, b.deleteSupersededSPDEntries(entry, meta)
}

// installPolicyIntoUnboundSPDLocked replays a policy directly into an unbound
// b.spdID (after b.ensureSPDCreated and WAN IKE bypasses, before
// bindSPDToInterface). b.mu is held.
func (b *vppBackend) installPolicyIntoUnboundSPDLocked(p *SPParams) (ipsec_types.IpsecSpdEntryV2, bool, error) {
	entry, identity, err := b.spdEntry(*p)
	if err != nil {
		return entry, false, err
	}
	entry.SpdID = b.spdID
	meta := vppSPDEntryMetaFor(*p)
	if entry.Policy != ipsec_types.IPSEC_API_SPD_ACTION_PROTECT {
		_, installed, err := b.sendAndRecordTemplateFreeLocked(entry, meta)
		return entry, installed, err
	}

	local, err := vppIKEEndpoint(*p)
	if err != nil {
		return entry, false, err
	}
	var encapKey vppTunnelEncapKey
	var hasEncap bool
	if entry.IsOutbound {
		encapKey, err = vppTunnelEncapBypassKey(*p, local)
		if err != nil {
			return entry, false, err
		}
		hasEncap = true
	}
	bypassed, err := b.ensureIKEBypass(local)
	if err != nil {
		if rbErr := b.releaseIKEBypass(local, bypassed); rbErr != nil {
			return entry, false, errors.Join(err, rbErr)
		}
		return entry, false, err
	}
	addedEncap := false
	if hasEncap {
		addedEncap, err = b.ensureTunnelEncapBypass(encapKey)
		if err != nil {
			rbErr := b.releaseIKEBypass(local, bypassed)
			return entry, false, errors.Join(err, rbErr)
		}
	}
	rollbackEncap := func() error {
		if !addedEncap {
			return nil
		}
		return b.releaseTunnelEncapBypass(encapKey)
	}
	needAdd := true
	alreadyHeld := slices.Contains(b.spdEntries, entry)
	if alreadyHeld {
		present, dumpErr := b.spdEntryPresent(entry)
		if dumpErr != nil {
			rbErr := errors.Join(rollbackEncap(), b.releaseIKEBypass(local, bypassed))
			return entry, false, errors.Join(dumpErr, rbErr)
		}
		needAdd = !present
	}
	if needAdd {
		if err := b.sendSPDEntry(true, entry); err != nil {
			rbErr := errors.Join(rollbackEncap(), b.releaseIKEBypass(local, bypassed))
			return entry, false, errors.Join(err, rbErr)
		}
	}
	if !alreadyHeld {
		b.spdEntries = append(b.spdEntries, entry)
	}
	if b.protectLocal == nil {
		b.protectLocal = make(map[ipsec_types.IpsecSpdEntryV2]netip.Addr)
	}
	b.protectLocal[entry] = local
	if hasEncap {
		if b.protectEncap == nil {
			b.protectEncap = make(map[ipsec_types.IpsecSpdEntryV2]vppTunnelEncapKey)
		}
		b.protectEncap[entry] = encapKey
	}
	if b.spdOrigin == nil {
		b.spdOrigin = make(map[ipsec_types.IpsecSpdEntryV2]saIdentity)
	}
	b.spdOrigin[entry] = identity
	if b.spdMeta == nil {
		b.spdMeta = make(map[ipsec_types.IpsecSpdEntryV2]vppSPDEntryMeta)
	}
	b.spdMeta[entry] = meta
	return entry, true, b.deleteSupersededSPDEntries(entry, meta)
}

// vppSPDEntryMetaFor captures Ze's installation metadata for one SPD entry
// using the same ownedEntry ownership rule as XFRM's policyOwners ledger. A hold waits for one
// peer and names it too.
func vppSPDEntryMetaFor(p SPParams) vppSPDEntryMeta {
	meta := vppSPDEntryMeta{
		role:  p.Role,
		reqID: p.ReqID,
	}
	if ownedEntry(p) {
		meta.owner = p.Owner
		meta.ownerKnown = true
	}
	return meta
}

// installSPDEntry creates and ensures the SPD holds final entries before
// binding when needed, installs one template-free (BYPASS or DISCARD) entry
// using add-before-delete upsert within its role scope, and binds if the
// incoming PolicyRoleCatchAll entry triggered an initial lazy bind. b.mu is held.
func (b *vppBackend) installSPDEntry(swIfIndex uint32, wantAddrs []netip.Addr, entry ipsec_types.IpsecSpdEntryV2, meta vppSPDEntryMeta) (ipsec_types.IpsecSpdEntryV2, bool, error) {
	isCatchAll := meta.role == PolicyRoleCatchAll
	spdID, made, addedWANBypass, addedFinals, err := b.ensureSPD(swIfIndex, wantAddrs, isCatchAll)
	if err != nil {
		return entry, false, err
	}
	entry.SpdID = spdID

	addedEntry, installed, err := b.sendAndRecordTemplateFreeLocked(entry, meta)
	if !installed {
		rollbackErr := b.undoSPDInstall(swIfIndex, made, netip.Addr{}, nil, addedFinals, addedWANBypass)
		if rollbackErr != nil {
			return entry, false, errors.Join(err, rollbackErr)
		}
		return entry, false, err
	}

	// When a PolicyRoleCatchAll triggered unbound lazy SPD creation with no full
	// pre-bind final set, keep b.spdID unbound until all 4 catch-all entries
	// (IN/OUT x IPv4/IPv6) are installed.
	if !b.spdBound[swIfIndex] {
		if !b.hasAllFourFinalsInSPDLocked() {
			return entry, true, err
		}
		if err := b.bindSPDToInterface(b.policyIface, swIfIndex); err != nil {
			var rollbackAdded error
			if addedEntry {
				_, rollbackAdded = b.removeRecordedSPDEntry(entry)
			}
			rollbackErr := errors.Join(
				rollbackAdded,
				b.rollbackPreBindFinalsLocked(addedFinals),
				b.rollbackWANIKEBypass(addedWANBypass),
				b.undoSPD(swIfIndex, made),
			)
			if rollbackErr != nil {
				return entry, false, errors.Join(err, rollbackErr)
			}
			return entry, false, err
		}
	}

	b.commitBoundWANSPD(swIfIndex, wantAddrs)
	return entry, true, err
}

// installProtectEntry is installSPDEntry for a PROTECT entry: the IKE BYPASS
// entries of its local endpoint are in VPP BEFORE the entry is sent
// (ensureIKEBypass), so no PROTECT entry is ever in force without them, and a
// failure takes back the ones this call added before it undoes the SPD.
//
// Outbound PROTECT entries upsert by selector (add-before-delete so forwarding
// never drops during make-before-break rekey, rollbackChildPolicies, or
// adoptStrandedLocked). Inbound PROTECT entries coexist per (selector, SaID)
// while the older SA stays live (RFC 7296 Section 2.8.1), while cleaning up any
// superseded duplicate or dead-SA orphan on the same selector. b.mu is held.
func (b *vppBackend) installProtectEntry(
	swIfIndex uint32,
	wantAddrs []netip.Addr,
	entry ipsec_types.IpsecSpdEntryV2,
	local netip.Addr,
	encapKey vppTunnelEncapKey,
	hasEncap bool,
	identity saIdentity,
	meta vppSPDEntryMeta,
) (ipsec_types.IpsecSpdEntryV2, bool, error) {
	spdID, made, addedWANBypass, addedFinals, err := b.ensureSPD(swIfIndex, wantAddrs, false)
	if err != nil {
		return entry, false, err
	}
	entry.SpdID = spdID

	// RFC 4301 Section 5.2
	bypassed, err := b.ensureIKEBypass(local)
	if err != nil {
		rollbackErr := b.undoSPDInstall(swIfIndex, made, local, bypassed, addedFinals, addedWANBypass)
		if rollbackErr != nil {
			return entry, false, errors.Join(err, rollbackErr)
		}
		return entry, false, err
	}
	addedEncap := false
	if hasEncap {
		addedEncap, err = b.ensureTunnelEncapBypass(encapKey)
		if err != nil {
			rollbackErr := b.undoSPDInstall(swIfIndex, made, local, bypassed, addedFinals, addedWANBypass)
			if rollbackErr != nil {
				return entry, false, errors.Join(err, rollbackErr)
			}
			return entry, false, err
		}
	}
	rollbackEncap := func() error {
		if !addedEncap {
			return nil
		}
		return b.releaseTunnelEncapBypass(encapKey)
	}
	needAdd := true
	alreadyHeld := slices.Contains(b.spdEntries, entry)
	if alreadyHeld {
		present, dumpErr := b.spdEntryPresent(entry)
		if dumpErr != nil {
			rollbackErr := errors.Join(rollbackEncap(), b.undoSPDInstall(swIfIndex, made, local, bypassed, addedFinals, addedWANBypass))
			if rollbackErr != nil {
				return entry, false, errors.Join(dumpErr, rollbackErr)
			}
			return entry, false, dumpErr
		}
		needAdd = !present
	}
	if needAdd {
		if err := b.sendSPDEntry(true, entry); err != nil {
			rollbackErr := errors.Join(rollbackEncap(), b.undoSPDInstall(swIfIndex, made, local, bypassed, addedFinals, addedWANBypass))
			if rollbackErr != nil {
				return entry, false, errors.Join(err, rollbackErr)
			}
			return entry, false, err
		}
	}
	b.commitBoundWANSPD(swIfIndex, wantAddrs)
	if !alreadyHeld {
		b.spdEntries = append(b.spdEntries, entry)
	}
	if b.protectLocal == nil {
		b.protectLocal = make(map[ipsec_types.IpsecSpdEntryV2]netip.Addr)
	}
	b.protectLocal[entry] = local
	if hasEncap {
		if b.protectEncap == nil {
			b.protectEncap = make(map[ipsec_types.IpsecSpdEntryV2]vppTunnelEncapKey)
		}
		b.protectEncap[entry] = encapKey
	}
	if b.spdOrigin == nil {
		b.spdOrigin = make(map[ipsec_types.IpsecSpdEntryV2]saIdentity)
	}
	b.spdOrigin[entry] = identity
	if b.spdMeta == nil {
		b.spdMeta = make(map[ipsec_types.IpsecSpdEntryV2]vppSPDEntryMeta)
	}
	b.spdMeta[entry] = meta
	return entry, true, b.deleteSupersededSPDEntries(entry, meta)
}

// undoSPDInstall takes back what one failed install created: the binding first, then the
// entries, then the SPD. The final entries MUST stay while the interface is bound, because
// an SPD without them passes inbound packets that match nothing. So a refused unbind keeps
// them, and keeps the SPD. b.mu is held.
func (b *vppBackend) undoSPDInstall(
	swIfIndex uint32,
	made spdCreated,
	local netip.Addr,
	bypassed []ipsec_types.IpsecSpdEntryV2,
	addedFinals []ipsec_types.IpsecSpdEntryV2,
	addedWANBypass map[netip.Addr][]ipsec_types.IpsecSpdEntryV2,
) error {
	if made.bind {
		if err := b.unbindSPD(swIfIndex); err != nil {
			return errors.Join(err, b.releaseIKEBypass(local, bypassed))
		}
		made.bind = false
	}
	return errors.Join(
		b.releaseIKEBypass(local, bypassed),
		b.rollbackPreBindFinalsLocked(addedFinals),
		b.rollbackWANIKEBypass(addedWANBypass),
		b.undoSPD(swIfIndex, made),
	)
}

// vppSameSPDScope reports whether held and a candidate/probe entry belong to
// the same replacement/fallback scope on VPP (Option 1C). PolicyRoleCatchAll
// (-2147483648) is kept disjoint from operator and Child SA rules sharing a
// wildcard selector so VPP v26.06 (with patch 0109) evaluates both layers by
// descending priority without mutual deletion. Named distinct roles
// (PolicyRoleOperator vs PolicyRoleChildSA) also stay separate so overlapping
// rules and tunnels coexist by priority, while same-role edits and unattributed
// calls continue upserting within their own scope.
func vppSameSPDScope(held ipsec_types.IpsecSpdEntryV2, heldRole, targetRole PolicyRole, targetIsCatchAll bool) bool {
	heldIsCatchAll := heldRole == PolicyRoleCatchAll || held.Priority == math.MinInt32
	if heldIsCatchAll != targetIsCatchAll {
		return false
	}
	if targetIsCatchAll {
		return true
	}
	if heldRole != PolicyRoleUnspecified && targetRole != PolicyRoleUnspecified {
		return heldRole == targetRole
	}
	return true
}

// supersededSPDEntries returns the recorded entries in b.spdEntries that
// installing next with metadata nextMeta supersedes.
//
//   - Outbound entries (any action) and template-free entries (BYPASS/DISCARD,
//     inbound or outbound) upsert within the same role scope
//     (vppSameSPDScope): PolicyRoleCatchAll never supersedes or is superseded
//     by PolicyRoleOperator or PolicyRoleChildSA.
//   - Inbound PROTECT entries coexist per (selector, SaID) while the older SA
//     is still live (RFC 7296 Section 2.8.1: "When there are two SAs eligible
//     to receive packets, a node MUST accept incoming packets through either
//     SA"). An entry in the same role scope whose SaID equals next.SaID (e.g.
//     priority edit), whose SA is already gone (stranded orphan), or that is
//     template-free is superseded.
//   - A hold supersedes nothing and is superseded by nothing. The holds of two peers can have
//     one selector and two ranks, and each waits for its own peer (removeUnwantedHoldsLocked).
//
// b.mu is held.
func (b *vppBackend) supersededSPDEntries(next ipsec_types.IpsecSpdEntryV2, nextMeta vppSPDEntryMeta) []ipsec_types.IpsecSpdEntryV2 {
	inboundProtect := !next.IsOutbound && next.Policy == ipsec_types.IPSEC_API_SPD_ACTION_PROTECT
	nextCatchAll := nextMeta.role == PolicyRoleCatchAll || next.Priority == math.MinInt32
	var superseded []ipsec_types.IpsecSpdEntryV2
	if nextMeta.role == PolicyRoleTunnelHold {
		return nil
	}
	for _, held := range b.spdEntries {
		if held == next {
			continue
		}
		if b.spdMeta[held].role == PolicyRoleTunnelHold {
			continue
		}
		if !vppSameSPDSelector(held, next) {
			continue
		}
		if !vppSameSPDScope(held, b.spdMeta[held].role, nextMeta.role, nextCatchAll) {
			continue
		}
		if inboundProtect {
			if held.Policy == ipsec_types.IPSEC_API_SPD_ACTION_PROTECT {
				if held.SaID != next.SaID {
					if b.isLiveSADID(held.SaID) {
						continue
					}
				}
			}
		}
		superseded = append(superseded, held)
	}
	return superseded
}

// deleteSupersededSPDEntries removes every entry superseded by next after next
// has already been added and recorded (add-before-delete). b.mu is held.
func (b *vppBackend) deleteSupersededSPDEntries(next ipsec_types.IpsecSpdEntryV2, nextMeta vppSPDEntryMeta) error {
	superseded := b.supersededSPDEntries(next, nextMeta)
	var errs []error
	for _, old := range superseded {
		if _, err := b.removeRecordedSPDEntry(old); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (b *vppBackend) commitBoundWANSPD(swIfIndex uint32, wantAddrs []netip.Addr) {
	b.policySwIfIndex = swIfIndex
	if b.policyIface != "" {
		b.desiredPolicyIface = b.policyIface
	}
	if len(wantAddrs) > 0 {
		b.policyAddrs = wantAddrs
	}
	b.markWANIKEAddrsLocked(wantAddrs)
}

// The UDP ports of the IKE exchange, the ports an IKE BYPASS entry names on its local
// side.
//
// RFC 7296 Section 2: "IKE normally listens and sends on UDP port 500, though IKE messages
// may also be received on UDP port 4500 with a slightly different format (see Section 2.23)."
//
// They are also the two ports VPP's own input node reads as IKE: ipsec4_input_node and
// ipsec6_input_node hand a UDP datagram to the SPD lookup only when its destination port
// is 500 or 4500 (src/vnet/ipsec/ipsec_input.c). transport.IKEPort and transport.NATTPort
// hold the same numbers, and that package imports this one, so they are restated here.
var vppIKEPorts = [...]uint16{500, 4500}

// vppIKEBypassPriority ranks an IKE BYPASS entry ahead of every entry a caller can ask
// for. VPP keeps a chain sorted by priority DESCENDING (vppPriority), this is the largest
// value its i32 priority holds, and vppSPDSelector refuses a policy whose rank would
// reach it, so no PROTECT, DISCARD or BYPASS entry of a caller ties with it or beats it.
const vppIKEBypassPriority int32 = math.MaxInt32

// vppIKEEndpoint returns this node's end of the tunnel a PROTECT policy protects, which
// is the address Ze's IKE exchange for that tunnel runs on: an outbound policy's tunnel
// source and an inbound policy's tunnel destination (childPolicies reverses the pair
// with the direction, ike/engine/child.go).
//
// An absent endpoint is refused before anything is sent. With no address to exempt, the
// PROTECT entry would be in force with no IKE BYPASS beside it.
func vppIKEEndpoint(p SPParams) (netip.Addr, error) {
	endpoint := p.TunnelSrc
	if p.Dir == SADirIn {
		endpoint = p.TunnelDst
	}
	if !validTunnelEndpoint(endpoint) {
		return netip.Addr{}, fmt.Errorf(
			"vpp: a protect policy needs its local tunnel endpoint, the address the IKE bypass entries exempt, and it is %v (tunnel src=%v dst=%v, direction %d)",
			endpoint, p.TunnelSrc, p.TunnelDst, p.Dir)
	}
	local, ok := netip.AddrFromSlice(endpoint)
	if !ok {
		return netip.Addr{}, fmt.Errorf("vpp: the local tunnel endpoint %v of a protect policy is not an IP address", endpoint)
	}
	return local.Unmap(), nil
}

// vppIKEBypassEntries builds the four IKE BYPASS entries of one local IKE endpoint in
// SPD spdID: outbound and inbound, for each port of vppIKEPorts.
//
// RFC 4301 Section 5.2: "(This implies that IKE traffic MUST have an explicit BYPASS entry in
// the SPD.)"
//
// THE LOCAL SIDE is one address and one port, Ze's own. THE REMOTE SIDE is every address
// and every port of the same family: a peer behind a NAT presents a rewritten source
// port, a MOBIKE move changes its address, and a peer with no Child SA yet has to reach
// the listener for its first exchange.
//
// THE LOCAL ADDRESS is what keeps this from being the node-wide entry removed in
// e700fb7392. That entry named the port alone, so it also matched a protected host's
// forwarded datagram from source port 500 or 4500 and let it out in clear. A forwarded
// datagram carries the host's address, never Ze's tunnel endpoint.
//
// WHAT VPP MATCHES (v26.06, src/vnet/ipsec). Outbound, ipsec_output_policy_match
// (ipsec_output.h) walks one chain in priority order and compares addresses, protocol
// and, for UDP, both port ranges, so the outbound entries match Ze's IKE datagrams and
// nothing else. Inbound, a datagram to UDP port 500 or 4500 goes to
// ipsec_esp_packet_process (ipsec_input.c), which tries the PROTECT entries by SPI, then
// the BYPASS entries, then the DISCARD entries, and DROPS what none matches ("Drop by
// default if no match on PROTECT, BYPASS or DISCARD"). So once an SPD is bound to an
// interface, the peer's IKE reaches Ze only through an inbound BYPASS entry.
//
// WHAT ZE'S VPP PATCH 0109 ENFORCES INBOUND. Upstream VPP v26.06
// ipsec_input_policy_match and ipsec6_input_policy_match (ipsec_input.c) ignored
// protocol and ports on inbound BYPASS and DISCARD entries, which let SA-less
// ESP and AH addressed to the local endpoint match these UDP 500/4500 IKE bypass
// entries. Ze's VPP patch
// third_party/vpp-patches-v26.06/0109-ipsec-inbound-bypass-discard-l4-match.patch
// enforces L4 protocol and port matching on inbound BYPASS/DISCARD in priority
// order, classifies RFC 3948 UDP 4500 IKE/keepalives separately from ESP-in-UDP,
// and excludes BYPASS/DISCARD from ipsec4_in_spd_hash_tbl, so SA-less ESP and AH
// cannot match these UDP 500/4500 IKE bypass entries and are discarded inside
// ipsec4/6-input-feature (RFC 4301 Section 5.2).
func vppIKEBypassEntries(spdID uint32, local netip.Addr) []ipsec_types.IpsecSpdEntryV2 {
	host := ip_types.NewAddress(local.AsSlice())
	first := make(net.IP, local.BitLen()/8)
	last := make(net.IP, len(first))
	for i := range last {
		last[i] = math.MaxUint8
	}
	entries := make([]ipsec_types.IpsecSpdEntryV2, 0, 2*len(vppIKEPorts))
	for _, port := range vppIKEPorts {
		for _, outbound := range [...]bool{true, false} {
			entries = append(entries, ipsec_types.IpsecSpdEntryV2{
				SpdID:              spdID,
				Priority:           vppIKEBypassPriority,
				IsOutbound:         outbound,
				Policy:             ipsec_types.IPSEC_API_SPD_ACTION_BYPASS,
				Protocol:           uint8(ip_types.IP_API_PROTO_UDP),
				LocalAddressStart:  host,
				LocalAddressStop:   host,
				RemoteAddressStart: ip_types.NewAddress(first),
				RemoteAddressStop:  ip_types.NewAddress(last),
				LocalPortStart:     port,
				LocalPortStop:      port,
				RemotePortStart:    0,
				RemotePortStop:     math.MaxUint16,
			})
		}
	}
	return entries
}

// ensureIKEBypass puts the IKE BYPASS entries of one local IKE endpoint in this
// backend's SPD, and returns the ones THIS call added, so a caller whose own request
// then fails takes back exactly those (releaseIKEBypass). b.mu is held, and the SPD
// exists (ensureSPD).
//
// WHY THIS BACKEND OWNS THEM. On Linux Ze's IKE is exempt on its own sockets
// (BypassIKESocket), and a socket policy reaches the kernel's XFRM alone:
// VPP's SPD lives in VPP and never reads it (AttachOverrideGuard). On VPP the exemption
// can only be an SPD entry, and an SPD entry applies to the interfaces its SPD is bound
// to, which only this backend knows. So the engine asks for nothing and names no
// backend: every PROTECT entry this backend installs brings the entries of its own
// local endpoint with it.
//
// WHY PER PROTECT ENTRY. A PROTECT entry is what can capture the exchange: the ordinary
// site-to-site selector 0.0.0.0/0 covers the two addresses IKE itself runs between, and
// then the outbound entry hands Ze's own IKE to ESP, so the tunnel can be neither
// rekeyed nor deleted. It is also the one request that tells this backend which address
// Ze's IKE runs on (vppIKEEndpoint).
//
// WAN SPD BIND. When SetPolicyInterface binds Ze's SPD to the configured WAN
// interface (`vpn ipsec interface`), it calls ensureIKEBypass for the WAN
// interface's local addresses and records them in b.wanIKEAddrs before binding
// the interface, so peer IKE crosses the bound WAN interface even when only
// operator BYPASS or DISCARD entries exist and no PROTECT entry is installed yet
// (RFC 4301 Section 5.2).
func (b *vppBackend) ensureIKEBypass(local netip.Addr) ([]ipsec_types.IpsecSpdEntryV2, error) {
	var added []ipsec_types.IpsecSpdEntryV2
	for _, entry := range vppIKEBypassEntries(b.spdID, local) {
		if slices.Contains(b.ikeBypass[local], entry) {
			continue
		}
		kept := b.keepOldEntryLocked(entry)
		if !kept {
			if err := b.sendSPDEntry(true, entry); err != nil {
				return added, fmt.Errorf("IKE bypass of %s, without which the protect policy is not installed: %w", local, err)
			}
		}
		if b.ikeBypass == nil {
			b.ikeBypass = make(map[netip.Addr][]ipsec_types.IpsecSpdEntryV2)
		}
		b.ikeBypass[local] = append(b.ikeBypass[local], entry)
		// An entry of an earlier ze is not this call's to take back.
		if !kept {
			added = append(added, entry)
		}
	}
	return added, nil
}

// releaseIKEBypass sends back the given IKE BYPASS entries of one local endpoint and
// forgets each one VPP removed. An entry whose delete VPP refuses stays recorded, so
// Close sends it again (removeInstalled, vpp.go) and a later PROTECT entry for the same
// endpoint does not add a second copy. entries MUST NOT alias b.ikeBypass[local], which
// this function edits. b.mu is held.
func (b *vppBackend) releaseIKEBypass(local netip.Addr, entries []ipsec_types.IpsecSpdEntryV2) error {
	var errs []error
	for _, entry := range entries {
		if err := b.sendSPDEntry(false, entry); err != nil {
			errs = append(errs, fmt.Errorf("vpp: IKE bypass of %s: %w", local, err))
			continue
		}
		held := b.ikeBypass[local]
		if i := slices.Index(held, entry); i >= 0 {
			b.ikeBypass[local] = slices.Delete(held, i, i+1)
		}
	}
	if len(b.ikeBypass[local]) == 0 {
		delete(b.ikeBypass, local)
	}
	return errors.Join(errs...)
}

// releaseProtectIKEBypass runs after a recorded entry was deleted from VPP and from
// b.spdEntries: when it was the last PROTECT entry naming its local IKE endpoint, the
// IKE BYPASS entries of that endpoint go with it. b.mu is held.
func (b *vppBackend) releaseProtectIKEBypass(removed ipsec_types.IpsecSpdEntryV2) error {
	local, protect := b.protectLocal[removed]
	// refuse-by-default: guards RemovePolicyParams -- only a PROTECT entry is recorded with a local endpoint, so removing a bypass or discard entry releases no IKE bypass
	if !protect {
		return nil
	}
	// An idempotent re-install records the same entry twice, and VPP still holds the
	// other copy.
	if slices.Contains(b.spdEntries, removed) {
		return nil
	}
	delete(b.protectLocal, removed)
	if b.wanIKEAddrs[local] {
		return nil
	}
	if b.protectUsesLocal(local) {
		return nil
	}
	if err := b.releaseIKEBypass(local, slices.Clone(b.ikeBypass[local])); err != nil {
		return fmt.Errorf("vpp: the policy is removed, and an IKE bypass entry it needed is not; Close sends it again: %w", err)
	}
	return nil
}

// vppTunnelEncapKey identifies the outer encapsulated IPsec flow (local ->
// remote, ESP or AH) emitted by VPP's esp4-encrypt/esp6-encrypt for an
// outbound tunnel-mode PROTECT policy.
type vppTunnelEncapKey struct {
	local  netip.Addr
	remote netip.Addr
	proto  uint8
}

// vppTunnelEncapBypassKey builds the outer-flow bypass key for an outbound
// tunnel PROTECT policy from its already-validated local endpoint, tunnel
// destination, and IPsec protocol (ESP 50 or AH 51).
func vppTunnelEncapBypassKey(p SPParams, local netip.Addr) (vppTunnelEncapKey, error) {
	if !validTunnelEndpoint(p.TunnelDst) {
		return vppTunnelEncapKey{}, fmt.Errorf(
			"vpp: an outbound protect policy needs its remote tunnel endpoint for outbound ESP/AH bypass, got %v",
			p.TunnelDst)
	}
	remote, ok := netip.AddrFromSlice(p.TunnelDst)
	if !ok {
		return vppTunnelEncapKey{}, fmt.Errorf("vpp: the remote tunnel endpoint %v of an outbound protect policy is not an IP address", p.TunnelDst)
	}
	remote = remote.Unmap()
	if local.Is4() != remote.Is4() {
		return vppTunnelEncapKey{}, fmt.Errorf("vpp: tunnel endpoints %s and %s do not share an address family", local, remote)
	}
	if _, err := vppProto(p.Proto); err != nil {
		return vppTunnelEncapKey{}, err
	}
	return vppTunnelEncapKey{local: local, remote: remote, proto: p.Proto}, nil
}

// vppTunnelEncapBypassEntry builds the single outbound-only BYPASS entry for
// outer encapsulated ESP/AH packets emitted by VPP esp4-encrypt/esp6-encrypt.
//
// MEASURED on VPP v26.06 (src/vnet/ipsec/ipsec_output.c, ipsec_output_inline):
// after esp4-encrypt encapsulates an outbound tunnel packet and forwards it to
// ip4-lookup, the outer ESP packet re-enters ipsec4-output-feature on the bound
// WAN interface. VPP has no "already-encrypted" skip flag in ipsec_output_inline,
// so without an outbound BYPASS matching (local/32 -> remote/32, proto=ESP/AH)
// VPP drops every encrypted tunnel packet with "IPSec policy (no match)".
//
// Outbound ONLY (`IsOutbound: true`): inbound ESP/AH must NEVER be bypassed and
// continues to match inbound PROTECT by (spi, da, sa) or drop (RFC 4301 §5.2).
func vppTunnelEncapBypassEntry(spdID uint32, key vppTunnelEncapKey) ipsec_types.IpsecSpdEntryV2 {
	localAddr := ip_types.NewAddress(key.local.AsSlice())
	remoteAddr := ip_types.NewAddress(key.remote.AsSlice())
	return ipsec_types.IpsecSpdEntryV2{
		SpdID:              spdID,
		Priority:           vppIKEBypassPriority,
		IsOutbound:         true,
		Policy:             ipsec_types.IPSEC_API_SPD_ACTION_BYPASS,
		Protocol:           key.proto,
		LocalAddressStart:  localAddr,
		LocalAddressStop:   localAddr,
		RemoteAddressStart: remoteAddr,
		RemoteAddressStop:  remoteAddr,
		LocalPortStart:     0,
		LocalPortStop:      math.MaxUint16,
		RemotePortStart:    0,
		RemotePortStop:     math.MaxUint16,
	}
}

// ensureTunnelEncapBypass installs the outbound-only endpoint-pinned ESP/AH
// bypass entry for key when not already held, returning true when this call
// added it so a failed PROTECT add can roll it back. b.mu is held.
func (b *vppBackend) ensureTunnelEncapBypass(key vppTunnelEncapKey) (bool, error) {
	if _, held := b.encapBypass[key]; held {
		return false, nil
	}
	entry := vppTunnelEncapBypassEntry(b.spdID, key)
	kept := b.keepOldEntryLocked(entry)
	if !kept {
		if err := b.sendSPDEntry(true, entry); err != nil {
			return false, fmt.Errorf("outbound tunnel encap bypass %s -> %s proto %d: %w", key.local, key.remote, key.proto, err)
		}
	}
	if b.encapBypass == nil {
		b.encapBypass = make(map[vppTunnelEncapKey]ipsec_types.IpsecSpdEntryV2)
	}
	b.encapBypass[key] = entry
	return !kept, nil
}

// releaseTunnelEncapBypass deletes one outbound tunnel encap bypass entry from
// VPP and forgets it on success. A refused delete stays recorded for Close.
// b.mu is held.
func (b *vppBackend) releaseTunnelEncapBypass(key vppTunnelEncapKey) error {
	entry, ok := b.encapBypass[key]
	// refuse-by-default: guards releaseProtectEncapBypass -- an already-released encap bypass entry needs no second delete
	if !ok {
		return nil
	}
	if err := b.sendSPDEntry(false, entry); err != nil {
		return fmt.Errorf("outbound tunnel encap bypass %s -> %s proto %d: %w", key.local, key.remote, key.proto, err)
	}
	delete(b.encapBypass, key)
	return nil
}

func (b *vppBackend) protectUsesEncap(key vppTunnelEncapKey) bool {
	for _, k := range b.protectEncap {
		if k == key {
			return true
		}
	}
	return false
}

// releaseProtectEncapBypass removes the outbound tunnel encap bypass entry when
// removed was the last outbound PROTECT entry referencing its tunnel key.
// b.mu is held.
func (b *vppBackend) releaseProtectEncapBypass(removed ipsec_types.IpsecSpdEntryV2) error {
	key, tracked := b.protectEncap[removed]
	// refuse-by-default: guards RemovePolicyParams -- only outbound PROTECT entries hold a tunnel encap bypass ref
	if !tracked {
		return nil
	}
	if slices.Contains(b.spdEntries, removed) {
		return nil
	}
	delete(b.protectEncap, removed)
	if b.protectUsesEncap(key) {
		return nil
	}
	if err := b.releaseTunnelEncapBypass(key); err != nil {
		return fmt.Errorf("the policy is removed, and the outbound tunnel encap bypass it needed is not; Close sends it again: %w", err)
	}
	return nil
}

// sendSPDEntry adds or deletes one SPD entry. The add and the delete are one function
// because VPP matches an entry by its whole content: a delete that rebuilt any field
// differently would miss, or remove a different policy. b.mu is held.
func (b *vppBackend) sendSPDEntry(add bool, entry ipsec_types.IpsecSpdEntryV2) error {
	verb := "del"
	if add {
		verb = "add"
	}
	if b.ch == nil {
		return fmt.Errorf("vpp: ipsec spd entry %s: %w: %s", verb, ErrVPPRead, vppChannelClosedMsg)
	}
	reply := &ipsec.IpsecSpdEntryAddDelV2Reply{}
	err := b.ch.SendRequest(&ipsec.IpsecSpdEntryAddDelV2{IsAdd: add, Entry: entry}).ReceiveReply(reply)
	if err == nil && reply.Retval != 0 {
		err = fmt.Errorf("retval %d", reply.Retval)
	}
	if err != nil {
		return fmt.Errorf("vpp: ipsec spd entry %s: %w", verb, err)
	}
	return nil
}

// forgetSPDEntry drops one entry from the record of what this backend installed, so
// Close does not send back a delete VPP has already performed. IpsecSpdEntryV2 is
// comparable and VPP matches on the whole of it, so equality is the same test VPP
// applies. b.mu is held.
func (b *vppBackend) forgetSPDEntry(entry ipsec_types.IpsecSpdEntryV2) {
	for i, held := range b.spdEntries {
		if held == entry {
			b.spdEntries = append(b.spdEntries[:i], b.spdEntries[i+1:]...)
			break
		}
	}
	if !slices.Contains(b.spdEntries, entry) {
		delete(b.spdOrigin, entry)
		delete(b.spdMeta, entry)
		b.forgetDesiredPolicyLocked(entry)
	}
}

// vppSameAddress compares two VPP ip_types.Address values by their active
// address-family bytes so unused union padding on IPv4 never causes a mismatch.
func vppSameAddress(a, b ip_types.Address) bool {
	if a.Af != b.Af {
		return false
	}
	if a.Af == ip_types.ADDRESS_IP4 {
		return a.Un.GetIP4() == b.Un.GetIP4()
	}
	return a.Un.GetIP6() == b.Un.GetIP6()
}

// vppSameSPDSelector reports whether a and b select the same flow in the same
// SPD and direction (ignoring priority, action, and SaID).
func vppSameSPDSelector(a, b ipsec_types.IpsecSpdEntryV2) bool {
	if a.SpdID != b.SpdID {
		return false
	}
	if a.IsOutbound != b.IsOutbound {
		return false
	}
	if a.Protocol != b.Protocol {
		return false
	}
	if a.LocalPortStart != b.LocalPortStart {
		return false
	}
	if a.LocalPortStop != b.LocalPortStop {
		return false
	}
	if a.RemotePortStart != b.RemotePortStart {
		return false
	}
	if a.RemotePortStop != b.RemotePortStop {
		return false
	}
	if !vppSameAddress(a.LocalAddressStart, b.LocalAddressStart) {
		return false
	}
	if !vppSameAddress(a.LocalAddressStop, b.LocalAddressStop) {
		return false
	}
	if !vppSameAddress(a.RemoteAddressStart, b.RemoteAddressStart) {
		return false
	}
	return vppSameAddress(a.RemoteAddressStop, b.RemoteAddressStop)
}

// vppSPDEntryMatchesDump reports whether a VPP ipsec_spd_details entry matches
// a recorded IpsecSpdEntryV2 on every field VPP compares for deletion. VPP guesses the
// family of a dumped address from its bytes, so both are compared in the dumped form:
// otherwise the ::/0 entry of Ze looks absent, and each apply adds it once more.
func vppSPDEntryMatchesDump(want ipsec_types.IpsecSpdEntryV2, got ipsec_types.IpsecSpdEntry) bool {
	if want.Priority != got.Priority {
		return false
	}
	if want.Policy != got.Policy {
		return false
	}
	if want.Policy == ipsec_types.IPSEC_API_SPD_ACTION_PROTECT {
		if want.SaID != got.SaID {
			return false
		}
	}
	return vppSameSPDSelector(vppSPDEntryAsDumped(want), vppSPDEntryAsDumped(ipsec_types.IpsecSpdEntryV2(got)))
}

// spdEntryPresent reports whether VPP's SPD still holds entry, read back via
// ipsec_spd_dump. Every reply in the stream is drained before returning so the
// GoVPP channel stays synchronized. b.mu is held.
func (b *vppBackend) spdEntryPresent(entry ipsec_types.IpsecSpdEntryV2) (bool, error) {
	if b.ch == nil {
		return false, fmt.Errorf("vpp: ipsec spd %d dump: %w: %s", entry.SpdID, ErrVPPRead, vppChannelClosedMsg)
	}
	present := false
	req := b.ch.SendMultiRequest(&ipsec.IpsecSpdDump{
		SpdID: entry.SpdID,
		SaID:  math.MaxUint32, // ~0 dumps every policy in the SPD
	})
	for {
		details := &ipsec.IpsecSpdDetails{}
		stop, err := req.ReceiveReply(details)
		if err != nil {
			return false, fmt.Errorf("vpp: ipsec spd %d dump: %w", entry.SpdID, err)
		}
		if stop {
			return present, nil
		}
		if vppSPDEntryMatchesDump(entry, details.Entry) {
			present = true
		}
	}
}

// removeRecordedSPDEntry deletes one recorded entry from VPP, forgets it from
// b.spdEntries and b.spdOrigin, and releases its protectLocal IKE bypass ref.
//
// When VPP refuses the delete (for example returning -1 on a fast-path SPD after
// an operator already deleted the entry via `vppctl ipsec policy del`), it reads
// the SPD back via ipsec_spd_dump: if VPP no longer holds the entry, it forgets
// it locally and returns (true, nil) so retries clear stranded entries. If VPP
// still holds the entry or the dump fails, it keeps the entry recorded and
// returns (false, err). b.mu is held.
func (b *vppBackend) removeRecordedSPDEntry(entry ipsec_types.IpsecSpdEntryV2) (removed bool, err error) {
	if sendErr := b.sendSPDEntry(false, entry); sendErr != nil {
		present, dumpErr := b.spdEntryPresent(entry)
		if dumpErr != nil {
			return false, errors.Join(sendErr, dumpErr)
		}
		if present {
			return false, sendErr
		}
	}
	b.forgetSPDEntry(entry)
	return true, errors.Join(b.releaseProtectIKEBypass(entry), b.releaseProtectEncapBypass(entry))
}

// spdCreated records what one ensureSPD call CREATED in VPP.
//
// A caller whose own request then fails undoes exactly that and no more: an SPD that
// already held this backend's other policies keeps them, and an interface another
// call bound stays bound. Creating the SPD implies binding it in the same call,
// because a backend that had no SPD had bound none.
type spdCreated struct {
	spd  bool
	bind bool
}

// undoSPD removes what one ensureSPD call created, after the request it was created
// for failed.
//
// Without it the "no empty SPD" invariant held for validation refusals alone. The SPD
// was already created and already BOUND when the entry add was sent. A refused add
// therefore left it bound with none of this backend's policies in it. What VPP does
// with a packet matching no entry in a bound SPD is VPP's own default disposition,
// which this tree cannot read. Either way the interface carries a database ze asked
// for and did not fill.
func (b *vppBackend) undoSPD(swIfIndex uint32, made spdCreated) error {
	var errs []error
	if made.bind {
		if err := b.unbindSPD(swIfIndex); err != nil {
			errs = append(errs, err)
		}
	}
	if made.spd {
		if err := b.deleteSPD(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// unbindSPD detaches this backend's SPD from one interface and forgets the binding.
// The interface stops enforcing the SPD. The SPD itself survives. b.mu is held.
func (b *vppBackend) unbindSPD(swIfIndex uint32) error {
	if b.ch == nil {
		return fmt.Errorf("vpp: ipsec spd %d unbind from interface %d: %w: %s", b.spdID, swIfIndex, ErrVPPRead, vppChannelClosedMsg)
	}
	req := &ipsec.IpsecInterfaceAddDelSpd{
		IsAdd:     false,
		SwIfIndex: interface_types.InterfaceIndex(swIfIndex),
		SpdID:     b.spdID,
	}
	reply := &ipsec.IpsecInterfaceAddDelSpdReply{}
	err := b.ch.SendRequest(req).ReceiveReply(reply)
	if vppAnswered(err, reply.Retval, api.INVALID_SW_IF_INDEX) {
		// The interface is gone, so there is nothing to take the SPD off.
		delete(b.spdBound, swIfIndex)
		return nil
	}
	if err == nil && reply.Retval != 0 {
		err = fmt.Errorf("retval %d", reply.Retval)
	}
	if err != nil {
		return fmt.Errorf("vpp: ipsec spd %d unbind from interface %d: %w", b.spdID, swIfIndex, err)
	}
	delete(b.spdBound, swIfIndex)
	return nil
}

// deleteSPD removes the SPD this backend created and forgets its id, so the next
// ensureSPD makes a new one. It is sent AFTER every interface is unbound: an SPD a
// packet can still reach is one VPP is still consulting. b.mu is held.
func (b *vppBackend) deleteSPD() error {
	if b.ch == nil {
		return fmt.Errorf("vpp: ipsec spd del id=%d: %w: %s", b.spdID, ErrVPPRead, vppChannelClosedMsg)
	}
	reply := &ipsec.IpsecSpdAddDelReply{}
	err := b.ch.SendRequest(&ipsec.IpsecSpdAddDel{IsAdd: false, SpdID: b.spdID}).ReceiveReply(reply)
	if err == nil && reply.Retval != 0 {
		err = fmt.Errorf("retval %d", reply.Retval)
	}
	if err != nil {
		return fmt.Errorf("vpp: ipsec spd del id=%d: %w", b.spdID, err)
	}
	b.spdID, b.ownSPD = 0, false
	return nil
}

// RemovePolicy is REFUSED, because VPP deletes an SPD entry by matching the whole
// entry rather than a key. ipsec_spd_entry_add_del_v2 with is_add 0 carries the same
// ipsec_spd_entry_v2 the add carried, and priority, action, SA id, protocol and both
// port ranges are part of it. Three arguments cannot name that entry, so a delete
// built from them would either miss or remove a different policy.
//
// Every caller in the tree already uses RemovePolicyParams, which carries the whole
// selector (engine/child.go, engine/spd_policy.go, plugins/ospf/ipsec_install.go).
func (b *vppBackend) RemovePolicy(_, _ *net.IPNet, _ SADir) error {
	return fmt.Errorf(
		"%w: vpp: a policy cannot be removed by address and direction alone, because VPP matches the whole SPD entry; use RemovePolicyParams",
		ErrNotSupported)
}

// RemovePolicyParams removes a policy by its full selector, sending back the entry
// InstallPolicy sent and recorded (recordedEntry). After LeaveRules the entry stays, and the
// answer is nil.
func (b *vppBackend) RemovePolicyParams(p SPParams) error {
	if err := vppRefuseKernelIfIndex(p); err != nil {
		return err
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if b.rulesStay {
		return nil
	}
	// The delete never CREATES an SPD. A policy this backend never installed lives in
	// no SPD of its, and creating one to delete from would report success over an
	// empty database.
	if b.spdID == 0 {
		return fmt.Errorf(
			"%w: vpp: this backend has created no SPD, so it installed no policy to remove",
			ErrNotSupported)
	}
	// The entry is the one this backend recorded, never one rebuilt from p: a removal
	// that failed is retried after the Child SA's SA is removed (removeChildSAOutgoing,
	// ike/engine/child.go), and rebuilding then has no SAD id to name, so the retry
	// answered "installed no such SA" and the engine read the policy as gone while VPP
	// still held it.
	entry, err := b.recordedEntry(p)
	if err != nil {
		return err
	}

	_, err = b.removeRecordedSPDEntry(entry)
	if err == nil && p.Role == PolicyRoleCatchAll {
		b.forgetDesiredFinalLocked(p)
	}
	return err
}

// recordedEntry returns the SPD entry this backend recorded (spdEntries) for p, the
// entry VPP matches a delete on. b.mu is held.
//
// Identical candidates are treated as one entry and deleted one per call, and
// multiple stranded orphan PROTECT entries (whose SAs are already gone) are
// deleted one by one rather than refused forever as ambiguous.
//
// For PROTECT entries, selection binds to the recorded entry's own SA rather
// than blindly resolving a newly installed SA that reused a removed SA's
// (SPI, dst, proto) identity:
//  1. An orphaned PROTECT entry matching p's selector whose SA is no longer live
//     and whose recorded origin (spdOrigin) equals p's SA identity.
//  2. While p's SA identity names a live SA, the recorded entry naming that
//     live sad_id.
//  3. Any remaining orphaned PROTECT entry matching p's selector whose SA is no
//     longer live (skipping entries whose recorded origin proves they belonged
//     to a different identity while p's SA is live).
//
// None recorded means this backend holds no such policy: it never installed it, or a
// removal already took it out. That is answered with ErrNotSupported, as a removal from
// no SPD is.
func (b *vppBackend) recordedEntry(p SPParams) (ipsec_types.IpsecSpdEntryV2, error) {
	probe, err := vppSPDSelector(p)
	if err != nil {
		// An entry the selector check refuses (an ICMP type selector, the ICMP error
		// return mapping) had its install refused by the same check before any write,
		// so this backend never held it: answered as a removal from no SPD is, so the
		// engine's ledger (policyGone) does not record it as left behind. The refusal is
		// kept as text only, because a chain that also carried ErrSAOptionRefused would
		// read as not removed (isXFRMUnsupported checks that sentinel first).
		if errors.Is(err, ErrSAOptionRefused) {
			return probe, fmt.Errorf("%w: vpp: this backend never installed the entry, its install was refused: %v", ErrNotSupported, err) //nolint:errorlint // the refusal must not join the chain, see above
		}
		return probe, err
	}
	probe.SpdID = b.spdID
	if probe.Policy != ipsec_types.IPSEC_API_SPD_ACTION_PROTECT {
		for _, held := range b.spdEntries {
			if held == probe {
				return held, nil
			}
		}
		// Template-free entries (BYPASS/DISCARD) on the same bound WAN SPD and
		// direction match within the caller's role scope (vppSameSPDScope) so
		// an absent operator wildcard never falls back to delete PolicyRoleCatchAll,
		// while removing a catch-all still matches regardless of disposition or priority.
		wantCatchAll := p.Role == PolicyRoleCatchAll
		for _, held := range b.spdEntries {
			if held.Policy == ipsec_types.IPSEC_API_SPD_ACTION_PROTECT {
				continue
			}
			if !vppSameSPDSelector(held, probe) {
				continue
			}
			if vppSameSPDScope(held, b.spdMeta[held].role, p.Role, wantCatchAll) {
				return held, nil
			}
		}
		return probe, fmt.Errorf(
			"%w: vpp: this backend holds no SPD entry for this policy in SPD %d, so it never installed it or has removed it; list the SPD with 'vppctl show ipsec spd %d'",
			ErrNotSupported, b.spdID, b.spdID)
	}

	identity, liveID, live, err := b.liveSADID(&p)
	if err != nil {
		return probe, err
	}

	// Priority 1: an orphaned PROTECT entry whose SA is gone and whose recorded
	// origin matches identity. When a new SA reuses a removed SA's (SPI, dst,
	// proto) with a fresh sad_id, this still targets the stranded entry instead
	// of missing it or deleting the new SA's live entry.
	for _, held := range b.spdEntries {
		if !vppMatchesProbe(&held, probe) {
			continue
		}
		if b.isLiveSADID(held.SaID) {
			continue
		}
		origin, hasOrigin := b.spdOrigin[held]
		if hasOrigin && origin == identity {
			return held, nil
		}
	}

	// Priority 2: while identity names a live SA, match the entry for that exact
	// sad_id (treating identical duplicates as one and deleting one per call).
	if live {
		for _, held := range b.spdEntries {
			if !vppMatchesProbe(&held, probe) {
				continue
			}
			if held.SaID == liveID {
				return held, nil
			}
		}
	}

	// Priority 3: remaining orphaned PROTECT entries matching probe whose SA is
	// no longer live, deleted one by one. Never selects an entry naming a live SA,
	// and while p's SA is live never steals an orphan attributed to a different
	// SA identity.
	for _, held := range b.spdEntries {
		if !vppMatchesProbe(&held, probe) {
			continue
		}
		if b.isLiveSADID(held.SaID) {
			continue
		}
		if live {
			if origin, hasOrigin := b.spdOrigin[held]; hasOrigin && origin != identity {
				continue
			}
		}
		return held, nil
	}

	return probe, fmt.Errorf(
		"%w: vpp: this backend holds no SPD entry for this policy in SPD %d, so it never installed it or has removed it; list the SPD with 'vppctl show ipsec spd %d'",
		ErrNotSupported, b.spdID, b.spdID)
}

func vppMatchesProbe(held *ipsec_types.IpsecSpdEntryV2, probe ipsec_types.IpsecSpdEntryV2) bool {
	match := *held
	match.SaID = 0
	return match == probe
}

// liveSADID returns the SA identity a PROTECT policy p names, the VPP sad_id
// currently mapped to it in b.sadIDs, and whether that SA is live. b.mu is held.
func (b *vppBackend) liveSADID(p *SPParams) (saIdentity, uint32, bool, error) {
	identity, err := saIdentityOf(p.SAID, p.TunnelDst, p.Proto)
	if err != nil {
		return saIdentity{}, 0, false, err
	}
	id, ok := b.sadIDs[identity]
	return identity, id, ok, nil
}

// PolicyDeleteCommand implements PolicyDeleteCommander with the VPP CLI command that
// removes the SPD entry this backend recorded for p, run through vppctl.
//
// VPP matches a delete on the whole entry, its SA id included: the `ipsec policy`
// command (ipsec_policy_add_del_command_fn, src/vnet/ipsec/ipsec_cli.c) parses `del`
// with the same spd, priority, direction, action, sa, protocol, address-range and
// port-range fields the add carried. The command is therefore written from the entry
// this backend recorded (spdEntries), never rebuilt from p: when a removal failure is
// reported the Child SA's states are already removed and their SAD ids forgotten
// (RemoveSA), so only the record still names the SA id. The entry is the one
// RemovePolicyParams would delete (recordedEntry), so the command and Ze's own retry
// name the same entry, and a selector no entry or several entries answer is refused.
func (b *vppBackend) PolicyDeleteCommand(p SPParams) (string, error) {
	if err := vppRefuseKernelIfIndex(p); err != nil {
		return "", err
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	entry, err := b.recordedEntry(p)
	if err != nil {
		return "", err
	}
	return vppPolicyDelCommand(&entry), nil
}

// vppPolicyDelCommand writes the `vppctl ipsec policy del` command for entry, every
// field VPP matches a delete on. An SA is named only for a PROTECT entry, the one action
// that carries one, and the action words are the ones unformat_ipsec_policy_action
// reads (src/vnet/ipsec/ipsec_format.c).
func vppPolicyDelCommand(entry *ipsec_types.IpsecSpdEntryV2) string {
	var b textbuf.Buffer
	b.Str("vppctl ipsec policy del spd ").Uint32(entry.SpdID)
	b.Str(" priority ").Int(int64(entry.Priority))
	if entry.IsOutbound {
		b.Str(" outbound")
	} else {
		b.Str(" inbound")
	}
	b.Str(" action ").Str(vppActionWord(entry.Policy))
	if entry.Policy == ipsec_types.IPSEC_API_SPD_ACTION_PROTECT {
		b.Str(" sa ").Uint32(entry.SaID)
	}
	b.Str(" protocol ").Uint8(entry.Protocol)
	b.Str(" local-ip-range ").Str(entry.LocalAddressStart.String()).Str(" - ").Str(entry.LocalAddressStop.String())
	b.Str(" remote-ip-range ").Str(entry.RemoteAddressStart.String()).Str(" - ").Str(entry.RemoteAddressStop.String())
	b.Str(" local-port-range ").Uint16(entry.LocalPortStart).Str(" - ").Uint16(entry.LocalPortStop)
	b.Str(" remote-port-range ").Uint16(entry.RemotePortStart).Str(" - ").Uint16(entry.RemotePortStop)
	return string(b.Bytes())
}

// vppActionWord is the VPP CLI word for an SPD action. The set is closed: vppSPDAction
// produces only bypass, discard and protect, so any other value is a Ze defect.
func vppActionWord(a ipsec_types.IpsecSpdAction) string {
	switch a {
	case ipsec_types.IPSEC_API_SPD_ACTION_BYPASS:
		return "bypass"
	case ipsec_types.IPSEC_API_SPD_ACTION_DISCARD:
		return "discard"
	case ipsec_types.IPSEC_API_SPD_ACTION_PROTECT:
		return "protect"
	case ipsec_types.IPSEC_API_SPD_ACTION_RESOLVE:
		panic("BUG: vppSPDAction never produces the resolve action")
	default:
		panic("BUG: SPD entry carries an action vppSPDAction never produces")
	}
}

// vppRefuseKernelIfIndex refuses any non-zero SPParams.IfIndex before VPP is
// touched. Every producer of a non-zero SPParams.IfIndex passes a Linux kernel
// interface index (buildIPsecPolicies in plugins/ospf/ipsec_install.go and
// xfrmInterfaceExemptions in engine/unmatched_xfrm_interface.go), which VPP must
// never interpret as a VPP sw_if_index.
func vppRefuseKernelIfIndex(p SPParams) error {
	if p.IfIndex != 0 {
		return fmt.Errorf(
			"%w: vpp: SPParams.IfIndex is %d (non-zero kernel interface index); VPP binds its one SPD to vpn ipsec interface and never interprets SPParams.IfIndex as a VPP sw_if_index",
			ErrNotSupported, p.IfIndex)
	}
	return nil
}

// vppPolicyInterface resolves the VPP sw_if_index for a policy's SPD bind. b.mu is held.
//
// VPP has no node-wide security policy database. Ze binds its one VPP SPD to the
// WAN interface named by `vpn ipsec interface` via SetPolicyInterface, and every
// IKE Child SA policy and operator SPD entry carries SPParams.IfIndex == 0.
//
//   - IfIndex != 0 is refused with ErrNotSupported (vppRefuseKernelIfIndex), so a
//     kernel ifindex from OSPF RFC 4552 or xfrmInterfaceExemptions never reaches VPP.
//   - IfIndex == 0 routes to the bound WAN SPD (b.policySwIfIndex). When
//     b.policySwIfIndex is 0 and b.policyIface is configured (for example a late WAN
//     whose initial SetPolicyInterface failed at startup), this resolves b.policyIface
//     lazily so the interface binds as soon as it appears. When b.policyIface is
//     unset, this returns an opererr wrapping ErrPolicyInterfaceUnresolvable (never
//     ErrNotSupported) naming `set vpn ipsec interface <name>`.
func (b *vppBackend) vppPolicyInterface(p SPParams) (uint32, []netip.Addr, error) {
	if err := vppRefuseKernelIfIndex(p); err != nil {
		return 0, nil, err
	}
	if b.policySwIfIndex != 0 {
		return b.policySwIfIndex, nil, nil
	}
	if b.policyIface == "" {
		return 0, nil, vppPolicyInterfaceUnsetError()
	}
	swIfIndex, err := b.resolveIndex(b.policyIface)
	if err != nil {
		return 0, nil, vppPolicyInterfaceResolveError(b.policyIface, err)
	}
	if swIfIndex == 0 {
		return 0, nil, vppPolicyInterfaceResolveError(b.policyIface, errors.New("resolved VPP sw_if_index 0 is local0 and cannot hold an IPsec SPD"))
	}
	rawAddrs, err := b.resolveAddrs(b.policyIface)
	if err != nil {
		return 0, nil, vppPolicyInterfaceAddrError(b.policyIface, err)
	}
	return swIfIndex, canonicalWANIKEAddrs(rawAddrs), nil
}

// ensureSPDCreated creates this backend's one SPD once, with the number VPPSPDID, and
// confirms its presence in VPP via ipsec_spds_dump. VPP creates no SPD of its own.
// Returns true when this call created the SPD. b.mu is held.
//
// An SPD that an earlier ze left is taken over before this runs (findOldRulesLocked). So a
// number that VPP refuses as in use appeared since, and is a conflict (vppSPDHeldError).
func (b *vppBackend) ensureSPDCreated() (bool, error) {
	if b.spdID != 0 {
		return false, nil
	}
	if b.ch == nil {
		return false, fmt.Errorf("%w: %s", ErrVPPRead, vppChannelClosedMsg)
	}
	reply := &ipsec.IpsecSpdAddDelReply{}
	err := b.ch.SendRequest(&ipsec.IpsecSpdAddDel{IsAdd: true, SpdID: VPPSPDID}).ReceiveReply(reply)
	if vppAnswered(err, reply.Retval, api.ENTRY_ALREADY_EXISTS) {
		return false, vppSPDHeldError(b.policyIface)
	}
	if err != nil {
		return false, fmt.Errorf("vpp: ipsec spd add id=%d: %w", VPPSPDID, err)
	}
	if reply.Retval != 0 {
		return false, fmt.Errorf("vpp: ipsec spd add id=%d: retval %d", VPPSPDID, reply.Retval)
	}
	b.spdID, b.ownSPD = VPPSPDID, true
	// VPP is asked whether the SPD exists rather than assumed to have made it.
	// A retval of 0 says the request was accepted; the dump says the database is
	// there to put a policy in.
	held, err := b.spdIDs()
	if err != nil {
		// VPP accepted the SPD, and would refuse its number to the next try. When the
		// delete fails too, b.spdID keeps it, and the next call goes on with it.
		return false, errors.Join(err, b.deleteSPD())
	}
	if !held[VPPSPDID] {
		b.spdID, b.ownSPD = 0, false
		return false, fmt.Errorf("vpp: ipsec spd add id=%d reported success and VPP does not hold that SPD", VPPSPDID)
	}
	return true, nil
}

// vppSPDHeldError says that an SPD with Ze's number appeared in VPP after Ze looked for one.
func vppSPDHeldError(name string) error {
	cause := fmt.Errorf("%w: vpp ipsec_spd_add_del spd=%d: retval %d (VNET_API_ERROR_ENTRY_ALREADY_EXISTS)",
		ErrPolicyInterfaceSPDConflict, VPPSPDID, int32(api.ENTRY_ALREADY_EXISTS))
	return opererr.Wrap(
		cause,
		"vpp: cannot put the IPsec rules of Ze in force on interface "+strconv.Quote(name)+": another client of VPP just made an SPD with the number of Ze's",
		"Ze takes an SPD with that number over at its next try, which comes within 10 seconds, and until then no tunnel comes up",
		"vppctl show ipsec spd",
	)
}

func hasAllFourCatchAllParams(finals []SPParams) bool {
	var seen [4]bool
	for i := range finals {
		f := &finals[i]
		if f.Role != PolicyRoleCatchAll {
			continue
		}
		if f.Src == nil {
			continue
		}
		if f.Src.IP == nil {
			continue
		}
		slot := 0
		if f.Src.IP.To4() == nil {
			slot += 2
		}
		switch f.Dir {
		case SADirIn:
		case SADirOut:
			slot++
		case SADirFwd:
			continue
		default:
			continue
		}
		seen[slot] = true
	}
	return seen[0] && seen[1] && seen[2] && seen[3]
}

func (b *vppBackend) hasAllFourFinalsInSPDLocked() bool {
	var seen [4]bool
	for i := range b.spdEntries {
		e := &b.spdEntries[i]
		if e.SpdID != b.spdID {
			continue
		}
		if !isVPPFinalEntry(e) {
			continue
		}
		slot := 0
		switch e.LocalAddressStart.Af {
		case ip_types.ADDRESS_IP4:
		case ip_types.ADDRESS_IP6:
			slot += 2
		default:
			continue
		}
		if e.IsOutbound {
			slot++
		}
		seen[slot] = true
	}
	return seen[0] && seen[1] && seen[2] && seen[3]
}

func (b *vppBackend) ensureSPD(swIfIndex uint32, wantAddrs []netip.Addr, isCatchAll bool) (uint32, spdCreated, map[netip.Addr][]ipsec_types.IpsecSpdEntryV2, []ipsec_types.IpsecSpdEntryV2, error) {
	var made spdCreated
	hasDesiredFinals := hasAllFourCatchAllParams(b.desiredFinals)
	if !b.spdBound[swIfIndex] {
		if !isCatchAll {
			if !hasDesiredFinals {
				return 0, made, nil, nil, opererr.Wrap(
					ErrPolicyInterfaceUnresolvable,
					"vpp: Ze puts no IPsec rule in force on "+strconv.Quote(b.policyIface)+", because the rule for all other traffic is not known yet",
					"without `vpn ipsec unmatched` in VPP, inbound packets that match no rule would pass in the clear",
					"set vpn ipsec interface <name>",
				)
			}
		}
	}

	created, err := b.ensureSPDCreated()
	if err != nil {
		return 0, made, nil, nil, err
	}
	made.spd = created

	// RFC 4301 Section 5.2: install explicit WAN IKE UDP 500/4500 BYPASS entries
	// before binding the SPD to the WAN interface.
	var addedWANBypass map[netip.Addr][]ipsec_types.IpsecSpdEntryV2
	if len(wantAddrs) > 0 {
		addedWANBypass, err = b.addWANIKEBypass(wantAddrs)
		if err != nil {
			rollbackErr := errors.Join(b.rollbackWANIKEBypass(addedWANBypass), b.undoSPD(swIfIndex, made))
			if rollbackErr != nil {
				return 0, made, nil, nil, errors.Join(err, rollbackErr)
			}
			return 0, made, nil, nil, err
		}
	}

	var addedFinals []ipsec_types.IpsecSpdEntryV2
	if !b.spdBound[swIfIndex] {
		if isCatchAll {
			if !hasDesiredFinals {
				// Let installSPDEntry add this catch-all into unbound b.spdID;
				// installSPDEntry binds only once all 4 catch-all entries are in.
				return b.spdID, made, addedWANBypass, nil, nil
			}
		}
		addedFinals, err = b.installPreBindFinalsLocked(b.desiredFinals, false)
		if err != nil {
			rollbackErr := errors.Join(
				b.rollbackPreBindFinalsLocked(addedFinals),
				b.rollbackWANIKEBypass(addedWANBypass),
				b.undoSPD(swIfIndex, made),
			)
			if rollbackErr != nil {
				return 0, made, nil, nil, errors.Join(err, rollbackErr)
			}
			return 0, made, nil, nil, err
		}
		if err := b.bindSPDToInterface(b.policyIface, swIfIndex); err != nil {
			rollbackErr := errors.Join(
				b.rollbackPreBindFinalsLocked(addedFinals),
				b.rollbackWANIKEBypass(addedWANBypass),
				b.undoSPD(swIfIndex, made),
			)
			if rollbackErr != nil {
				return 0, made, nil, nil, errors.Join(err, rollbackErr)
			}
			return 0, made, nil, nil, err
		}
		made.bind = true
	}
	return b.spdID, made, addedWANBypass, addedFinals, nil
}

// spdIDs reads the SPD ids VPP holds.
func (b *vppBackend) spdIDs() (map[uint32]bool, error) {
	if b.ch == nil {
		return nil, fmt.Errorf("vpp: ipsec spds dump: %w: %s", ErrVPPRead, vppChannelClosedMsg)
	}
	held := make(map[uint32]bool)
	req := b.ch.SendMultiRequest(&ipsec.IpsecSpdsDump{})
	for {
		details := &ipsec.IpsecSpdsDetails{}
		stop, err := req.ReceiveReply(details)
		if err != nil {
			return nil, fmt.Errorf("vpp: ipsec spds dump: %w", err)
		}
		if stop {
			break
		}
		held[details.SpdID] = true
	}
	return held, nil
}

// spdEntry builds the SPD entry InstallPolicy sends, less its SpdID: the caller sets
// that, so the entry can be validated before an SPD is created for it. For a PROTECT
// entry it also returns the SA identity that resolved SaID. A delete does not
// rebuild it: RemovePolicyParams sends back the entry InstallPolicy recorded
// (recordedEntry), byte-identical to the add, which is what VPP needs to match it.
// b.mu is held.
func (b *vppBackend) spdEntry(p SPParams) (ipsec_types.IpsecSpdEntryV2, saIdentity, error) {
	entry, err := vppSPDSelector(p)
	if err != nil {
		return entry, saIdentity{}, err
	}
	var identity saIdentity
	if entry.Policy == ipsec_types.IPSEC_API_SPD_ACTION_PROTECT {
		if err := vppProtectMode(p.Mode); err != nil {
			return entry, identity, err
		}
		// A PROTECT policy hands traffic to ONE SA, named by its SAD id. Zero is a
		// valid SAD id in VPP. A policy sent with SaID 0 therefore protects with
		// whatever SA holds that id, or with none. That is the
		// zero-looks-like-an-answer failure ai/rules/evidence.md names, and it is the
		// VPP form of the empty XFRM template that left the Linux backend forwarding
		// nothing.
		if p.SAID == 0 {
			return entry, identity, fmt.Errorf(
				"%w: vpp: a protect policy must name the SA that protects it, and SPParams.SAID is 0; the policy would resolve to no SA",
				ErrNotSupported)
		}
		// SPParams.SAID carries the SPI, and the SPI is not the VPP SAD id (saIdentity).
		// The SA is looked up by the identity this policy's direction implies: the
		// tunnel destination is the address the protected packets are sent to, which is
		// the SA's own destination for both directions (childPolicies reverses the
		// pair with the direction, ike/engine/child.go).
		identity, err = saIdentityOf(p.SAID, p.TunnelDst, p.Proto)
		if err != nil {
			return entry, identity, err
		}
		got, ok := b.sadIDs[identity]
		if !ok {
			return entry, identity, fmt.Errorf(
				"%w: vpp: a protect policy names SA spi=%d dst=%v proto=%d, and this backend has installed no such SA; the policy would resolve to an id it did not allocate",
				ErrNotSupported, p.SAID, p.TunnelDst, p.Proto)
		}
		entry.SaID = got
	}
	return entry, identity, nil
}

// vppSPDSelector builds every field of the SPD entry for p except its SpdID and its SA
// id (spdEntry), which are this backend's state. It is also what recordedEntry
// matches a recorded entry on, the SA id compared apart.
func vppSPDSelector(p SPParams) (ipsec_types.IpsecSpdEntryV2, error) {
	var entry ipsec_types.IpsecSpdEntryV2
	// DIRECTION FIRST, and refused explicitly, as vppUnsupportedSA refuses it for an
	// SA. ipsec_spd_entry_v2 carries one boolean, is_outbound, so SADirFwd and an unset
	// Dir both reached VPP as INBOUND. plugins/ospf/ipsec_install.go produces SADirFwd
	// (buildIPsecPolicies), and it was refused only because its policy is also
	// transport mode and the mode check happened to run first.
	if p.Dir != SADirIn && p.Dir != SADirOut {
		return entry, fmt.Errorf(
			"%w: vpp: policy direction %d names neither inbound (%d) nor outbound (%d), and an ipsec_spd_entry_v2 carries one direction; installing it would program an inbound policy",
			ErrNotSupported, p.Dir, SADirIn, SADirOut)
	}
	if p.Action == SPActionResolve {
		return entry, fmt.Errorf(
			"%w: vpp: resolve action is a foreign VPP SPD disposition and cannot be installed",
			ErrNotSupported)
	}
	// RFC 4301 Section 4.4.1: "Every SPD SHOULD have a nominal, final entry that
	// matches anything that is otherwise unmatched, and discards it."
	//
	// A final catch-all SPD entry must use a template-free disposition (BYPASS or
	// DISCARD), never PROTECT or an unknown action.
	if (p.Role == PolicyRoleCatchAll || p.Role == PolicyRoleInterfaceCatchAll || p.Role == PolicyRoleOSPFCatchAll) && !p.Action.isTemplateFree() {
		return entry, fmt.Errorf(
			"%w: vpp: final catch-all SPD entry must use a template-free disposition (bypass or discard), got action %d",
			ErrNotSupported, p.Action)
	}
	action := vppSPDAction(p.Action)
	priority := vppPriority(p.Priority)
	// No entry a caller asks for ranks with or ahead of this backend's IKE BYPASS
	// entries (vppIKEBypassPriority): VPP's order between two entries of one rank is not
	// Ze's to choose.
	if priority >= vppIKEBypassPriority {
		return entry, fmt.Errorf(
			"vpp: policy priority %d becomes VPP rank %d, which this backend keeps for its IKE bypass entries; a policy priority is 0 or above",
			p.Priority, priority)
	}
	upperProto, err := vppUpperProto(p.UpperProto)
	if err != nil {
		return entry, err
	}
	// RFC 4301 Section 4.4.1.1
	if err := vppICMPSelectorError(p); err != nil {
		return entry, err
	}
	// RFC 4301 Section 6.2
	if err := vppICMPErrorReturnError(p); err != nil {
		return entry, err
	}
	// SPParams names the selector by the PACKET'S fields, source and destination, and
	// the engine writes an inbound policy with Src on the remote side (childPairPolicy,
	// ike/engine/child.go). An ipsec_spd_entry_v2 names it by SIDE, local and remote:
	// VPP's outbound lookup compares a packet's source with the local range, and its
	// inbound lookup compares a packet's DESTINATION with the local range. So an
	// outbound policy's Src is the local side, and an inbound policy's Dst is.
	//
	// MEASURED on VPP v26.06 on 2026-11-20 by the cleartext probe
	// (internal/le/test/deployment/vppevidencecleartext.go). With Src written to the
	// local range for both directions, an inbound DISCARD for remote 100.64.47.0/24
	// left ESP from 100.64.47.10 to 100.64.45.1 unmatched ('discard' 0, 'not matched'
	// 1) and discarded ESP from 100.64.45.10 to 100.64.47.1 ('discard' 1): every
	// inbound entry was installed address-reversed.
	local, remote := p.Src, p.Dst
	localPort, remotePort := p.SrcPort, p.DstPort
	if p.Dir == SADirIn {
		local, remote = p.Dst, p.Src
		localPort, remotePort = p.DstPort, p.SrcPort
	}
	localPortStart, localPortStop, err := vppPortRange(localPort)
	if err != nil {
		return entry, fmt.Errorf("vpp: policy local port: %w", err)
	}
	remotePortStart, remotePortStop, err := vppPortRange(remotePort)
	if err != nil {
		return entry, fmt.Errorf("vpp: policy remote port: %w", err)
	}
	localStart, localStop, err := vppRange(local)
	if err != nil {
		return entry, fmt.Errorf("vpp: policy local selector: %w", err)
	}
	remoteStart, remoteStop, err := vppRange(remote)
	if err != nil {
		return entry, fmt.Errorf("vpp: policy remote selector: %w", err)
	}

	return ipsec_types.IpsecSpdEntryV2{
		// SpdID is set by the caller, from ensureSPD.
		Priority:   priority,
		IsOutbound: p.Dir == SADirOut,
		Policy:     action,
		// The SPD protocol is the UPPER-LAYER protocol of the matched traffic, never
		// the IPsec transform. Sending p.Proto here put ESP (50) in a field that names
		// TCP, UDP or OSPF, so the policy matched ESP-in-ESP and nothing else.
		Protocol:           upperProto,
		LocalAddressStart:  localStart,
		LocalAddressStop:   localStop,
		RemoteAddressStart: remoteStart,
		RemoteAddressStop:  remoteStop,
		// Any port is the WHOLE range. A zero pair stood here, and a zero pair is the
		// range that matches port 0 alone.
		LocalPortStart:  localPortStart,
		LocalPortStop:   localPortStop,
		RemotePortStart: remotePortStart,
		RemotePortStop:  remotePortStop,
	}, nil
}

// vppAnyProtocol is the value an ipsec_spd_entry_v2 takes to match EVERY upper-layer
// protocol. It is not zero.
//
// MEASURED on VPP v26.06 in the AC-7 deployment run. VPP's own CLI, given no protocol,
// creates a policy `show ipsec spd` prints as "protocol any", and asked for protocol
// 255 it prints the same. Asked for protocol 0 it prints
// "protocol IP6_HOP_BY_HOP_OPTIONS", which is IANA protocol number 0.
const vppAnyProtocol = 255

// vppUpperProto maps the Ze upper-layer protocol selector to the VPP one.
//
// ZERO IS NOT "ANY" IN VPP. SPParams.UpperProto is 0 for "match every protocol"
// (dataplane.go), which is what the IKE engine leaves. The zero used to be passed
// through, and the measurement above is what it produced: a policy matching IPv6
// hop-by-hop options and nothing else. Every Child SA policy would have protected no
// traffic while VPP reported the policy installed.
//
// 255 as an INPUT is refused rather than passed through. IANA reserves protocol 255,
// and sending it would be indistinguishable from the "any" above, so a caller asking
// for it would get a policy matching everything.
func vppUpperProto(proto uint8) (uint8, error) {
	switch proto {
	case 0:
		return vppAnyProtocol, nil
	case vppAnyProtocol:
		return 0, fmt.Errorf(
			"%w: vpp: upper-layer protocol %d is IANA reserved and is VPP's every-protocol selector, so a policy naming it would match every protocol",
			ErrNotSupported, proto)
	}
	return proto, nil
}

// vppSPDAction maps the Ze policy action to the VPP SPD action. It never defaults.
// PROTECT was hardcoded here, so a bypass policy reached VPP as a protect policy. It
// then black-holed the traffic it was meant to let through (SPParams.Action,
// dataplane.go).
func vppSPDAction(a SPAction) ipsec_types.IpsecSpdAction {
	switch a {
	case SPActionProtect:
		return ipsec_types.IPSEC_API_SPD_ACTION_PROTECT
	case SPActionBypass:
		return ipsec_types.IPSEC_API_SPD_ACTION_BYPASS
	case SPActionDiscard:
		// RFC 4301 Section 7.4: "All implementations MUST support DISCARDing of
		// fragments using the normal SPD packet classification mechanisms." VPP
		// carries the disposition itself, so the entry drops matching traffic in
		// the forwarding plane rather than being refused here.
		return ipsec_types.IPSEC_API_SPD_ACTION_DISCARD
	case SPActionResolve:
		panic("BUG: resolve action is read-only and must be rejected before vppSPDAction")
	default:
		panic("BUG: policy has an unknown VPP action")
	}
}

// vppPriority converts a Ze policy priority to the VPP one, and the SIGN FLIPS.
//
// Ze ranks LOWER first (SPParams.Priority: an operator entry at its default order 1000
// beats a peer at PriorityChildSA 2000). VPP keeps each SPD chain sorted by priority
// DESCENDING and takes the first match. A pass-through would therefore reverse the
// operator's order: the entry ranked last would decide every packet two entries both
// match. Negating preserves the ranking the operator wrote.
//
// The hardcoded 100 that stood here gave every policy one rank.
//
// A priority of 0 or above becomes a rank of 0 or below, and this backend's own IKE
// BYPASS entries sit above every one of them, at vppIKEBypassPriority (ensureIKEBypass).
// The per-socket policy that exempts Ze's IKE on Linux (BypassIKESocket)
// reaches the kernel's XFRM alone and does NOT exempt it from VPP's SPD, so on VPP that
// rank is what keeps a Child SA policy from capturing the exchange that rekeys it.
//
// MEASURED on VPP v26.06 in the AC-7 deployment run
// (internal/le/test/deployment/vppevidencerun.go, runIPsec). Two outbound policies go
// into one chain and `show ipsec spd` prints it in stored order. The bypass at Ze 100
// (VPP -100) is listed AHEAD of the Child SA policy (Ze 2000, VPP -2000), and two
// policies added afterwards at VPP priority 7 and 8 sort ahead of both, highest first.
// The chain is sorted DESCENDING, so the negation preserves the ranking.
// RFC 4301 Section 4.4.1: "Every SPD SHOULD have a nominal, final entry that matches
// anything that is otherwise unmatched, and discards it."
//
// Operator `order` ranges from 1 to math.MaxInt32 (2147483647 -> -2147483647 in
// VPP). Mapping PriorityUnmatched (and any priority above math.MaxInt32) to
// math.MinInt32 (-2147483648) ensures the final catch-all ranks strictly below
// every operator entry.
func vppPriority(p int) int32 {
	if p > math.MaxInt32 {
		return math.MinInt32
	}
	if p < -math.MaxInt32 {
		p = -math.MaxInt32
	}
	return int32(-p) //nolint:gosec // clamped to the int32 range on the lines above
}

// vppRange converts a CIDR selector to the address RANGE a VPP SPD entry takes.
//
// ipsec_spd_entry_v2 has no prefix field. It carries four addresses, a start and a
// stop for each side. A prefix is therefore the range from its network address to its
// broadcast address. The struct this replaced modeled two prefixes, which is a
// different concept rather than a different field order.
func vppRange(n *net.IPNet) (start, stop ip_types.Address, err error) {
	if n == nil || n.IP == nil {
		return start, stop, fmt.Errorf("%w: vpp: the policy selector carries no prefix", ErrNotSupported)
	}
	ip, mask := n.IP, n.Mask
	if v4 := ip.To4(); v4 != nil {
		ip = v4
		if len(mask) == net.IPv6len {
			mask = mask[net.IPv6len-net.IPv4len:]
		}
	} else {
		ip = ip.To16()
	}
	if ip == nil || len(mask) != len(ip) {
		return start, stop, fmt.Errorf("%w: vpp: prefix %s has a mask of %d octets for an address of %d", ErrNotSupported, n, len(n.Mask), len(ip))
	}
	first := make(net.IP, len(ip))
	last := make(net.IP, len(ip))
	for i := range ip {
		first[i] = ip[i] & mask[i]
		last[i] = first[i] | ^mask[i]
	}
	return ip_types.NewAddress(first), ip_types.NewAddress(last), nil
}
