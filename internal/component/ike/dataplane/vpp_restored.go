// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- VPP dataplane recovery on vpp/reconnected and vpp/adopted
// Overview: vpp.go -- VPP IPsec dataplane backend and SA installation
// Related: vpp_policy.go -- VPP SPD installation and policy tracking
// Related: vpp_takeover.go -- the rules that the replay finds in a VPP it lost

//go:build ze_vpp

package dataplane

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ipsec_types"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/ze"
)

const vppRecoveryFix = "ze show vpn ipsec dataplane sa"

type vppDesiredPolicy struct {
	hasEntry bool
	entry    ipsec_types.IpsecSpdEntryV2
	params   SPParams
}

// AttachEventBus subscribes the VPP dataplane backend to
// iface.FollowDataplaneRestored, which triggers after iface reconciles on both
// form-2 vpp/reconnected restarts and form-1 vpp/adopted adoptions (or
// subscribes directly to connected/reconnected/adopted when no iface engine is
// active). Idempotent and safe for concurrent use.
func (b *vppBackend) AttachEventBus(bus ze.EventBus) {
	if bus == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	if b.restoredFollower != nil {
		return
	}
	b.restoredFollower = iface.FollowDataplaneRestored(bus, b.onDataplaneRestored)
}

func (b *vppBackend) logger() *slog.Logger {
	if b.log != nil {
		return b.log
	}
	return slogutil.Logger("ike.dataplane")
}

func (b *vppBackend) newChannelLocked() (api.Channel, error) {
	if b.openChannel != nil {
		return b.openChannel()
	}
	if b.conn == nil {
		return nil, fmt.Errorf("%w: vpp connector not available", ErrNotSupported)
	}
	return b.conn.NewChannel()
}

func (b *vppBackend) reopenChannelLocked() error {
	if b.ch != nil {
		b.ch.Close()
		b.ch = nil
	}
	ch, err := b.newChannelLocked()
	if err != nil {
		return err
	}
	b.ch = ch
	return nil
}

func (b *vppBackend) sameProcessLocked() bool {
	if b.sameProcess != nil {
		return b.sameProcess()
	}
	if b.conn != nil {
		return b.process.Same(b.conn)
	}
	return false
}

func notifyVPPRecoveryCatchAll(ev VPPRecoveryCatchAllEvent) {
	if sink := vppRecoveryCatchAllSink.Load(); sink != nil && *sink != nil {
		(*sink)(ev)
	}
}

func (b *vppBackend) onDataplaneRestored() {
	notify, catchAllErr := b.onDataplaneRestoredLocked()
	// Notify strictly after b.mu.Unlock() returns so the engine sink can wake
	// addressWorker without risking b.mu -> applyMu lock inversion.
	if notify {
		notifyVPPRecoveryCatchAll(VPPRecoveryCatchAllEvent{Err: catchAllErr})
	}
}

func (b *vppBackend) onDataplaneRestoredLocked() (notify bool, catchAllErr error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return false, nil
	}

	var curGen uint64
	var hasGen bool
	if b.conn != nil {
		gen, genErr := b.connGen()
		if genErr == nil {
			curGen = gen
			hasGen = true
		}
		if hasGen {
			if b.hasRecordedGen {
				if curGen == b.recordedGen {
					if b.ch != nil {
						return false, nil
					}
				}
			}
		}
	}

	if b.sameProcessLocked() {
		return b.reconcileAdoptedLocked(curGen, hasGen)
	}

	if b.conn != nil {
		if hasGen {
			b.recordedGen = curGen
			b.hasRecordedGen = true
		}
		if err := b.process.Record(b.conn); err != nil {
			b.logger().Warn("vpp: could not record restarted VPP process lease",
				"code", CodeDoctorIPsecVPPRecovery, "fix", vppRecoveryFix, "error", err)
		}
	}

	b.resetVPPHandlesLocked()
	if err := b.reopenChannelLocked(); err != nil {
		b.logger().Warn("vpp: could not open channel after VPP restart; IPsec state awaits next reconnect",
			"code", CodeDoctorIPsecVPPRecovery, "fix", vppRecoveryFix, "error", err)
		return false, nil
	}
	return b.reconcileDesiredStateLocked("reconnect")
}

func (b *vppBackend) reconcileAdoptedLocked(curGen uint64, hasGen bool) (bool, error) {
	if err := b.reopenChannelLocked(); err != nil {
		b.logger().Warn("vpp: could not open channel after VPP adoption; IPsec reconciliation skipped",
			"code", CodeDoctorIPsecVPPRecovery, "fix", vppRecoveryFix, "error", err)
		return false, nil
	}
	if hasGen {
		b.recordedGen = curGen
		b.hasRecordedGen = true
	}
	return b.reconcileDesiredStateLocked("adoption")
}

func (b *vppBackend) resetVPPHandlesLocked() {
	b.sadIDs = nil
	b.nextSadID = 0
	b.spdID = 0
	b.spdBound = nil
	b.spdEntries = nil
	b.policyIface = ""
	b.policySwIfIndex = 0
	b.policyAddrs = nil
	b.wanIKEAddrs = nil
	b.ikeBypass = nil
	b.protectLocal = nil
	b.encapBypass = nil
	b.protectEncap = nil
	b.spdOrigin = nil
	b.spdMeta = nil
	// The claims stay: a hold is replayed as every other entry of this ze. ownSPD stays too,
	// because it says whose rules the next look at VPP finds.
	b.old, b.oldErr = nil, nil
	for i := range b.desiredPolicies {
		b.desiredPolicies[i].hasEntry = false
		b.desiredPolicies[i].entry = ipsec_types.IpsecSpdEntryV2{}
	}
}

func (b *vppBackend) reconcileDesiredStateLocked(phase string) (bool, error) {
	if b.desiredPolicyIface == "" {
		if b.policySwIfIndex != 0 {
			if err := b.clearPolicyInterfaceLocked(); err != nil {
				b.logger().Warn("vpp: failed to clear IPsec WAN policy interface",
					"code", CodeDoctorIPsecVPPRecovery, "fix", vppRecoveryFix,
					"phase", phase, "error", err)
			}
		}
		return false, nil
	}

	// Without a proof that this is the same process, its rules count as old ones until the
	// state of this ze is back beside them. When this ze had not settled its takeover yet,
	// they are still those of an earlier ze, and wait for the holds (HoldTunnels).
	if _, err := b.findOldRulesLocked(); err != nil {
		b.logger().Warn("vpp: cannot tell which IPsec rules VPP still holds",
			"code", CodeDoctorIPsecVPPRecovery, "fix", vppRecoveryFix,
			"phase", phase, "interface", b.desiredPolicyIface, "error", err)
		return true, err
	}

	swIfIndex, wantAddrs, err := b.resolveWANBind(b.desiredPolicyIface)
	if err != nil {
		b.logger().Warn("vpp: failed to reapply IPsec WAN policy interface",
			"code", CodeDoctorIPsecVPPRecovery, "fix", vppRecoveryFix,
			"phase", phase, "interface", b.desiredPolicyIface, "error", err)
		return true, err
	}

	binding := vppBindingNone
	if b.spdID != 0 {
		binding, err = b.bindingLocked(swIfIndex)
		if err != nil {
			err = vppBindingUnknownError(b.desiredPolicyIface, err)
			b.logger().Warn("vpp: failed to reapply IPsec WAN policy interface",
				"code", CodeDoctorIPsecVPPRecovery, "fix", vppRecoveryFix,
				"phase", phase, "interface", b.desiredPolicyIface, "error", err)
			return true, err
		}
	}
	if binding == vppBindingNone {
		delete(b.spdBound, swIfIndex)
	}

	// Same VPP process that judges swIfIndex by Ze's SPD: keep the binding intact,
	// refresh WAN IKE bypasses, and idempotently replay missing SAs/policies.
	if b.policySwIfIndex == swIfIndex && binding == vppBindingJudging {
		b.policyIface = b.desiredPolicyIface
		if err := b.followWANAddrsLocked(wantAddrs); err != nil {
			b.logger().Warn("vpp: failed to refresh IPsec WAN IKE bypass entries",
				"code", CodeDoctorIPsecVPPRecovery, "fix", vppRecoveryFix,
				"phase", phase, "interface", b.desiredPolicyIface, "error", err)
		}
		catchAllErr, _ := b.replayStateLocked(phase, false)
		if catchAllErr == nil {
			if hasAllFourCatchAllParams(b.desiredFinals) && !b.hasAllFourFinalsInSPDLocked() {
				return false, nil
			}
		}
		return true, catchAllErr
	}

	// Unbound / restarted VPP: create SPD, install WAN IKE bypasses, install
	// SAs, install PolicyRoleCatchAll final entries, install remaining policies,
	// and call bindSPDToInterface LAST (still binding under C-1 Option A if a
	// final entry failed so tunnels recover while doctor reports and retries).
	b.policyIface = b.desiredPolicyIface
	if _, err := b.ensureSPDCreated(); err != nil {
		b.logger().Warn("vpp: failed to recreate IPsec SPD",
			"code", CodeDoctorIPsecVPPRecovery, "fix", vppRecoveryFix,
			"phase", phase, "interface", b.desiredPolicyIface, "error", err)
		return true, err
	}
	if _, err := b.addWANIKEBypass(wantAddrs); err != nil {
		b.logger().Warn("vpp: failed to reapply IPsec WAN IKE bypass entries",
			"code", CodeDoctorIPsecVPPRecovery, "fix", vppRecoveryFix,
			"phase", phase, "interface", b.desiredPolicyIface, "error", err)
	}
	catchAllErr, complete := b.replayStateLocked(phase, true)

	if binding != vppBindingJudging {
		if err := b.attachSPDLocked(b.desiredPolicyIface, swIfIndex, binding); err != nil {
			b.logger().Warn("vpp: failed to bind replayed IPsec SPD to WAN interface",
				"code", CodeDoctorIPsecVPPRecovery, "fix", vppRecoveryFix,
				"phase", phase, "interface", b.desiredPolicyIface, "error", err)
			return true, errors.Join(catchAllErr, err)
		}
	}
	b.policySwIfIndex = swIfIndex
	b.policyAddrs = wantAddrs
	b.markWANIKEAddrsLocked(wantAddrs)
	b.settleAfterReplayLocked(phase, complete)
	return true, catchAllErr
}

// settleAfterReplayLocked removes what the replay found in VPP and did not put back itself.
// While a part of the state of this ze is missing, everything stays, because the old form of
// that part is then the one in force. The next settlement of the engine tries it again. It
// releases no interface, because a commit can be under way: the engine does, when it hears
// that VPP is back. b.mu is held.
func (b *vppBackend) settleAfterReplayLocked(phase string, complete bool) {
	if b.old == nil {
		return
	}
	b.old.bound = true
	if !b.old.replay {
		return
	}
	if !complete {
		return
	}
	b.old.replay, b.old.settled = false, true
	outcome := b.settleOldRulesLocked()
	b.logger().Info("vpp: removed the IPsec rules from before VPP was lost",
		"phase", phase, "entries", outcome.Entries, "sas", outcome.SAs)
	if len(outcome.Refused) > 0 || len(outcome.Unread) > 0 {
		b.logger().Warn("vpp: some IPsec rules from before VPP was lost are still in force",
			"code", CodeDoctorIPsecVPPRecovery, "fix", vppRecoveryFix,
			"phase", phase, "refused", outcome.Refused, "unread", outcome.Unread)
	}
}

// replayStateLocked puts the SAs and the entries of this ze back in VPP. complete says that
// every entry is in. b.mu is held.
func (b *vppBackend) replayStateLocked(phase string, unbound bool) (catchAllErr error, complete bool) {
	b.replayDesiredSAsLocked(phase)
	return b.replayDesiredPoliciesLocked(phase, unbound)
}

func (b *vppBackend) replayDesiredSAsLocked(phase string) {
	for _, id := range b.desiredSAOrder {
		sa := b.desiredSAs[id]
		if _, err := b.installSALocked(&sa); err != nil {
			b.logger().Warn("vpp: failed to reapply IPsec SA",
				"code", CodeDoctorIPsecVPPRecovery, "fix", vppRecoveryFix,
				"phase", phase, "spi", sa.SPI, "dst", sa.Dst, "proto", sa.Proto, "error", err)
		}
	}
}

func (b *vppBackend) replayDesiredPoliciesLocked(phase string, unbound bool) (catchAllErr error, complete bool) {
	var catchAllErrs []error
	complete = true
	hasCatchAllSlot := func(p SPParams) bool {
		for i := range b.desiredPolicies {
			dp := b.desiredPolicies[i].params
			if dp.Role == PolicyRoleCatchAll && dp.Dir == p.Dir && sameSPDFamily(dp.Src, p.Src) {
				return true
			}
		}
		return false
	}
	installReplay := func(p *SPParams) (ipsec_types.IpsecSpdEntryV2, bool, error) {
		if unbound {
			return b.installPolicyIntoUnboundSPDLocked(p)
		}
		return b.installPolicyLocked(p)
	}

	// Pass 1: PolicyRoleCatchAll final entries before any non-final rule or bind.
	for i := range b.desiredPolicies {
		if b.desiredPolicies[i].params.Role != PolicyRoleCatchAll {
			continue
		}
		entry, installed, err := installReplay(&b.desiredPolicies[i].params)
		if installed {
			b.desiredPolicies[i].hasEntry = true
			b.desiredPolicies[i].entry = entry
		}
		if err != nil {
			catchAllErrs = append(catchAllErrs, err)
			b.logger().Warn("vpp: failed to reapply IPsec catch-all SPD policy",
				"code", CodeDoctorIPsecVPPRecovery, "fix", vppRecoveryFix,
				"phase", phase, "dir", b.desiredPolicies[i].params.Dir, "error", err)
		}
	}
	if unbound {
		for i := range b.desiredFinals {
			f := b.desiredFinals[i]
			if hasCatchAllSlot(f) {
				continue
			}
			entry, installed, err := installReplay(&f)
			if installed {
				b.recordDesiredPolicyLocked(entry, &f)
			}
			if err != nil {
				catchAllErrs = append(catchAllErrs, err)
				b.logger().Warn("vpp: failed to reapply desired IPsec catch-all SPD policy",
					"code", CodeDoctorIPsecVPPRecovery, "fix", vppRecoveryFix,
					"phase", phase, "dir", f.Dir, "error", err)
			}
		}
	}

	// Pass 2: remaining non-final policies (operator rules and Child SA PROTECT).
	for i := range b.desiredPolicies {
		if b.desiredPolicies[i].params.Role == PolicyRoleCatchAll {
			continue
		}
		entry, installed, err := installReplay(&b.desiredPolicies[i].params)
		if installed {
			b.desiredPolicies[i].hasEntry = true
			b.desiredPolicies[i].entry = entry
		}
		if err != nil {
			complete = false
			b.logger().Warn("vpp: failed to reapply IPsec SPD policy",
				"code", CodeDoctorIPsecVPPRecovery, "fix", vppRecoveryFix,
				"phase", phase, "role", b.desiredPolicies[i].params.Role,
				"owner", b.desiredPolicies[i].params.Owner, "error", err)
		}
	}
	if len(catchAllErrs) > 0 {
		complete = false
	}
	return errors.Join(catchAllErrs...), complete
}

func sameSPDFamily(a, b *net.IPNet) bool {
	if a == nil {
		return b == nil
	}
	if b == nil {
		return false
	}
	return (a.IP.To4() != nil) == (b.IP.To4() != nil)
}

func cloneSPParamsSlice(src []SPParams) []SPParams {
	if len(src) == 0 {
		return nil
	}
	out := make([]SPParams, len(src))
	for i := range src {
		out[i] = cloneSPParams(&src[i])
	}
	return out
}

func (b *vppBackend) recordDesiredFinalLocked(p SPParams) {
	for i := range b.desiredFinals {
		cur := b.desiredFinals[i]
		if cur.Dir == p.Dir && sameSPDFamily(cur.Src, p.Src) {
			b.desiredFinals[i] = cloneSPParams(&p)
			return
		}
	}
	b.desiredFinals = append(b.desiredFinals, cloneSPParams(&p))
}

func (b *vppBackend) forgetDesiredFinalLocked(p SPParams) {
	for i := range b.desiredFinals {
		cur := b.desiredFinals[i]
		if cur.Dir == p.Dir && sameSPDFamily(cur.Src, p.Src) {
			b.desiredFinals = slices.Delete(b.desiredFinals, i, i+1)
			return
		}
	}
}

func (b *vppBackend) recordDesiredSALocked(identity saIdentity, p *SAParams) {
	if b.desiredSAs == nil {
		b.desiredSAs = make(map[saIdentity]SAParams)
	}
	if old, exists := b.desiredSAs[identity]; exists {
		clearSAParamsKeys(&old)
	} else {
		b.desiredSAOrder = append(b.desiredSAOrder, identity)
	}
	b.desiredSAs[identity] = cloneSAParams(p)
}

func (b *vppBackend) deleteDesiredSALocked(identity saIdentity) {
	if old, exists := b.desiredSAs[identity]; exists {
		clearSAParamsKeys(&old)
		delete(b.desiredSAs, identity)
	}
	if idx := slices.Index(b.desiredSAOrder, identity); idx >= 0 {
		b.desiredSAOrder = slices.Delete(b.desiredSAOrder, idx, idx+1)
	}
}

func (b *vppBackend) recordDesiredPolicyLocked(entry ipsec_types.IpsecSpdEntryV2, p *SPParams) {
	cloned := cloneSPParams(p)
	for i := range b.desiredPolicies {
		if b.desiredPolicies[i].hasEntry {
			if b.desiredPolicies[i].entry == entry {
				b.desiredPolicies[i].params = cloned
				return
			}
		}
	}
	b.desiredPolicies = append(b.desiredPolicies, vppDesiredPolicy{
		hasEntry: true,
		entry:    entry,
		params:   cloned,
	})
}

func (b *vppBackend) forgetDesiredPolicyLocked(entry ipsec_types.IpsecSpdEntryV2) {
	for i := range b.desiredPolicies {
		if b.desiredPolicies[i].hasEntry {
			if b.desiredPolicies[i].entry == entry {
				b.desiredPolicies = slices.Delete(b.desiredPolicies, i, i+1)
				return
			}
		}
	}
}

func (b *vppBackend) clearDesiredStateLocked() {
	b.desiredPolicyIface = ""
	b.desiredFinals = nil
	for id := range b.desiredSAs {
		sa := b.desiredSAs[id]
		clearSAParamsKeys(&sa)
	}
	clear(b.desiredSAs)
	b.desiredSAs = nil
	b.desiredSAOrder = nil
	b.desiredPolicies = nil
}

func clearSAParamsKeys(p *SAParams) {
	clear(p.EncKey)
	clear(p.AuthKey)
}

func cloneSAParams(p *SAParams) SAParams {
	out := *p
	out.Src = slices.Clone(p.Src)
	out.Dst = slices.Clone(p.Dst)
	out.EncKey = slices.Clone(p.EncKey)
	out.AuthKey = slices.Clone(p.AuthKey)
	if p.Sel != nil {
		sel := *p.Sel
		sel.Src = cloneIPNet(p.Sel.Src)
		sel.Dst = cloneIPNet(p.Sel.Dst)
		out.Sel = &sel
	}
	return out
}

func cloneSPParams(p *SPParams) SPParams {
	out := *p
	out.Src = cloneIPNet(p.Src)
	out.Dst = cloneIPNet(p.Dst)
	out.TunnelSrc = slices.Clone(p.TunnelSrc)
	out.TunnelDst = slices.Clone(p.TunnelDst)
	return out
}

func cloneIPNet(n *net.IPNet) *net.IPNet {
	if n == nil {
		return nil
	}
	return &net.IPNet{
		IP:   slices.Clone(n.IP),
		Mask: slices.Clone(n.Mask),
	}
}
