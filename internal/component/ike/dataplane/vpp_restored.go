// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- VPP dataplane recovery on vpp/reconnected and vpp/adopted
// Overview: vpp.go -- VPP IPsec dataplane backend and SA installation
// Related: vpp_policy.go -- VPP SPD installation and policy tracking

//go:build ze_vpp

package dataplane

import (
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

func (b *vppBackend) onDataplaneRestored() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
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
						return
					}
				}
			}
		}
	}

	if b.sameProcessLocked() {
		b.reconcileAdoptedLocked(curGen, hasGen)
		return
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
		return
	}
	b.reconcileDesiredStateLocked("reconnect")
}

func (b *vppBackend) reconcileAdoptedLocked(curGen uint64, hasGen bool) {
	if err := b.reopenChannelLocked(); err != nil {
		b.logger().Warn("vpp: could not open channel after VPP adoption; IPsec reconciliation skipped",
			"code", CodeDoctorIPsecVPPRecovery, "fix", vppRecoveryFix, "error", err)
		return
	}
	if hasGen {
		b.recordedGen = curGen
		b.hasRecordedGen = true
	}
	b.reconcileDesiredStateLocked("adoption")
}

func (b *vppBackend) resetVPPHandlesLocked() {
	b.sadIDs = nil
	b.nextSadID = 0
	b.spdID = 0
	b.spdBound = nil
	b.spdEntries = nil
	b.policyIface = ""
	b.policySwIfIndex = 0
	b.wanIKEAddrs = nil
	b.ikeBypass = nil
	b.protectLocal = nil
	b.encapBypass = nil
	b.protectEncap = nil
	b.spdOrigin = nil
	b.spdMeta = nil
	for i := range b.desiredPolicies {
		b.desiredPolicies[i].hasEntry = false
		b.desiredPolicies[i].entry = ipsec_types.IpsecSpdEntryV2{}
	}
}

func (b *vppBackend) reconcileDesiredStateLocked(phase string) {
	if b.desiredPolicyIface != "" {
		if err := b.setPolicyInterfaceLocked(b.desiredPolicyIface); err != nil {
			b.logger().Warn("vpp: failed to reapply IPsec WAN policy interface",
				"code", CodeDoctorIPsecVPPRecovery, "fix", vppRecoveryFix,
				"phase", phase, "interface", b.desiredPolicyIface, "error", err)
		}
	} else if b.policySwIfIndex != 0 {
		if err := b.clearPolicyInterfaceLocked(); err != nil {
			b.logger().Warn("vpp: failed to clear IPsec WAN policy interface",
				"code", CodeDoctorIPsecVPPRecovery, "fix", vppRecoveryFix,
				"phase", phase, "error", err)
		}
	}

	for _, id := range b.desiredSAOrder {
		sa := b.desiredSAs[id]
		if _, err := b.installSALocked(&sa); err != nil {
			b.logger().Warn("vpp: failed to reapply IPsec SA",
				"code", CodeDoctorIPsecVPPRecovery, "fix", vppRecoveryFix,
				"phase", phase, "spi", sa.SPI, "dst", sa.Dst, "proto", sa.Proto, "error", err)
		}
	}

	for i := range b.desiredPolicies {
		entry, installed, err := b.installPolicyLocked(&b.desiredPolicies[i].params)
		if installed {
			b.desiredPolicies[i].hasEntry = true
			b.desiredPolicies[i].entry = entry
		}
		if err != nil {
			b.logger().Warn("vpp: failed to reapply IPsec SPD policy",
				"code", CodeDoctorIPsecVPPRecovery, "fix", vppRecoveryFix,
				"phase", phase, "role", b.desiredPolicies[i].params.Role,
				"owner", b.desiredPolicies[i].params.Owner, "error", err)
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
