// Design: docs/architecture/plugin/rib-storage-design.md -- L3VPN PE customer route export, zero-copy attributes, and same-PE distribution
// Design: docs/architecture/mpls/mpls-kernel.md -- synchronous EnsureVRFLabels gating before VPNv4/VPNv6 origination
// RFC: standards/rfc/short/rfc4364.md -- Section 4.3.1 CE RT stripping/filtering, Section 4.3.6 same-PE forwarding, Section 7 SoO
// Related: rib_l3vpn_pe.go -- l3vpnPEController coordination
// Related: rib_l3vpn_import.go -- defaultVPNBest and vpnImportStore

package rib

import (
	"encoding/hex"
	"errors"
	"hash/fnv"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/attrpool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/component/bgp/route"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// overrideEntryExtCommunities replaces ExtendedCommunities inside entry.Bundle
// while keeping ASPath, Origin, LocalPref, MED, Communities, LargeCommunities,
// OtherAttrs, and retained Partial flags shared zero-copy with the source entry.
func overrideEntryExtCommunities(entry *storage.RouteEntry, ecs []attribute.ExtendedCommunity) error {
	b := entry.GetBundle()
	newEC := attrpool.InvalidHandle
	if len(ecs) > 0 {
		var stack [64]byte
		need := len(ecs) * 8
		var buf []byte
		if need <= len(stack) {
			buf = stack[:need]
		} else {
			// pool-fallback: extended community list exceeds 8 entries (64 bytes); packed once for pool interning.
			buf = make([]byte, need)
		}
		for i, ec := range ecs {
			copy(buf[i*8:], ec[:])
		}
		interned, err := pool.ExtCommunities.Intern(buf)
		if err != nil {
			return err
		}
		newEC = interned
	}

	if err := b.AddRefInnerHandles(); err != nil {
		if newEC.IsValid() {
			_ = pool.ExtCommunities.Release(newEC)
		}
		return err
	}
	if b.ExtCommunities.IsValid() {
		_ = pool.ExtCommunities.Release(b.ExtCommunities)
	}
	b.ExtCommunities = newEC
	newBundle := storage.Bundles.Intern(b)
	if entry.Bundle.IsValid() {
		storage.Bundles.Release(entry.Bundle)
	}
	entry.Bundle = newBundle
	if wireBytes, err := entry.ToWireBytes(); err == nil {
		h := fnv.New64a()
		_, _ = h.Write(wireBytes)
		entry.AttrFingerprint = h.Sum64()
		entry.AttrLen = uint32(len(wireBytes))
	}
	return nil
}

// sanitizeCEExtCommunities enforces RFC 4364 Section 4.3.1 on extended
// communities before exporting a VRF customer route into VPNv4/VPNv6 or
// same-PE VRFs:
//   - Non-Route-Target extended communities (e.g. Site-of-Origin, Section 7)
//     are always preserved.
//   - When allowCE is empty (default): all CE-attached Route Targets are stripped.
//   - When allowCE is non-empty: any CE Route Target not in allowCE drops the route.
//   - The VRF's configured export Route Targets are appended without duplicates.
//
// RFC 4364 Section 4.3.1: "Unauthorized RT from CE | RT not in allowed set | Filter route"
func sanitizeCEExtCommunities(entry *storage.RouteEntry, allowCE, exportRTs []attribute.ExtendedCommunity, isCE bool) ([]attribute.ExtendedCommunity, bool) {
	var kept []attribute.ExtendedCommunity
	seen := make(map[attribute.ExtendedCommunity]struct{}, len(exportRTs)+4)

	if entry != nil {
		b := entry.GetBundle()
		if b.ExtCommunities.IsValid() {
			if data, err := pool.ExtCommunities.Get(b.ExtCommunities); err == nil {
				for off := 0; off+8 <= len(data); off += 8 {
					var ec attribute.ExtendedCommunity
					copy(ec[:], data[off:off+8])
					if !attribute.IsRouteTarget(ec) {
						if _, dup := seen[ec]; !dup {
							seen[ec] = struct{}{}
							kept = append(kept, ec)
						}
						continue
					}
					if !isCE {
						if _, dup := seen[ec]; !dup {
							seen[ec] = struct{}{}
							kept = append(kept, ec)
						}
						continue
					}
					if len(allowCE) == 0 {
						// Default security rule: strip all CE-supplied Route Targets.
						continue
					}
					if !slices.Contains(allowCE, ec) {
						// refuse-by-default: guards sanitizeCEExtCommunities -- reject CE route carrying unauthorized Route Target.
						return nil, false
					}
					if _, dup := seen[ec]; !dup {
						seen[ec] = struct{}{}
						kept = append(kept, ec)
					}
				}
			}
		}
	}

	for _, rt := range exportRTs {
		if _, dup := seen[rt]; dup {
			continue
		}
		seen[rt] = struct{}{}
		kept = append(kept, rt)
	}
	return kept, true
}

// stripNextHopAttrsWire copies encoded RFC 4271 path attributes while omitting
// NEXT_HOP (3), MP_REACH_NLRI (14), and MP_UNREACH_NLRI (15) so cross-family
// `update hex attr set <raw> nhop set self` rebuilds the target family reach.
func stripNextHopAttrsWire(wire []byte) []byte {
	var out []byte
	i := 0
	for i < len(wire) {
		if i+2 > len(wire) {
			break
		}
		flags := wire[i]
		code := attribute.AttributeCode(wire[i+1])
		hdrLen := 3
		var valLen int
		// RFC 4271 Section 4.3: Bit 3 (0x10) indicates 2-octet Extended Length.
		const bgpAttrExtendedLenMask byte = 0x10
		if flags&bgpAttrExtendedLenMask == 0 {
			if i+3 > len(wire) {
				break
			}
			valLen = int(wire[i+2])
		} else {
			if i+4 > len(wire) {
				break
			}
			hdrLen = 4
			valLen = int(wire[i+2])<<8 | int(wire[i+3])
		}
		total := hdrLen + valLen
		if i+total > len(wire) {
			break
		}
		skip := code == attribute.AttrNextHop
		if code == attribute.AttrMPReachNLRI {
			skip = true
		}
		if code == attribute.AttrMPUnreachNLRI {
			skip = true
		}
		if !skip {
			out = append(out, wire[i:i+total]...)
		}
		i += total
	}
	return out
}

func (ctrl *l3vpnPEController) applyVRFUnicastBestSnapshot(snap *l3vpnBestSnapshot) {
	if snap == nil {
		return
	}
	if snap.isCEOrigin {
		ctrl.withdrawCustomerRoute(snap.vrfName, snap.fam, snap.pfx)
		ctrl.syncCEOrigination(snap.vrfName, snap.fam, snap.pfx, &snap.entry, true)
		snap.release()
		return
	}
	if !snap.present {
		ctrl.syncCEOrigination(snap.vrfName, snap.fam, snap.pfx, nil, false)
		ctrl.withdrawCustomerRoute(snap.vrfName, snap.fam, snap.pfx)
		snap.release()
		return
	}

	ctrl.syncCEOrigination(snap.vrfName, snap.fam, snap.pfx, nil, false)
	key := localCustomerKey{vrfName: snap.vrfName, fam: snap.fam, pfx: snap.pfx}
	cloned := snap.entry.Clone()
	if cloned != nil {
		ctrl.recordLocalBest(key, *cloned, true)
	}
	ctrl.exportCustomerRoute(snap.vrfName, snap.fam, snap.pfx, &snap.entry, true)
	snap.release()
}

func (ctrl *l3vpnPEController) recordLocalBest(key localCustomerKey, entry storage.RouteEntry, isCE bool) {
	ctrl.mu.Lock()
	old, existed := ctrl.localBest[key]
	ctrl.localBest[key] = localCustomerEntry{entry: entry, isCE: isCE}
	ctrl.mu.Unlock()
	if existed {
		old.entry.Release()
	}
}

func (ctrl *l3vpnPEController) removeLocalBest(key localCustomerKey) {
	ctrl.mu.Lock()
	old, existed := ctrl.localBest[key]
	if existed {
		delete(ctrl.localBest, key)
	}
	ctrl.mu.Unlock()
	if existed {
		old.entry.Release()
	}
}

func (ctrl *l3vpnPEController) exportCustomerRoute(vrfName string, fam family.Family, pfx netip.Prefix, entry *storage.RouteEntry, isCE bool) {
	if entry == nil {
		return
	}
	if !pfx.IsValid() {
		return
	}
	if !ctrl.ready.Load() {
		// Defer MPLS label RPCs and VPN/same-PE origination until OnStarted;
		// callers already recorded the route in ctrl.localBest.
		return
	}
	vcfg, ok := ctrl.lookupVRFByName(vrfName)
	if !ok {
		return
	}
	if !vcfg.hasRD {
		ctrl.withdrawOriginatedVPNOnly(vrfName, fam, pfx)
		ctrl.withdrawSamePEOnly(vrfName, fam, pfx)
		return
	}
	if len(vcfg.routeTargets.ExportWire) == 0 {
		ctrl.withdrawOriginatedVPNOnly(vrfName, fam, pfx)
		ctrl.withdrawSamePEOnly(vrfName, fam, pfx)
		return
	}

	combinedECs, allowed := sanitizeCEExtCommunities(entry, vcfg.routeTargets.AllowCEWire, vcfg.routeTargets.ExportWire, isCE)
	if !allowed {
		// Filtered by RFC 4364 Section 4.3.1 allow-ce policy: withdraw any prior export.
		ctrl.withdrawOriginatedVPNOnly(vrfName, fam, pfx)
		ctrl.withdrawSamePEOnly(vrfName, fam, pfx)
		return
	}

	cloned := entry.Clone()
	if cloned == nil {
		return
	}
	defer cloned.Release()
	if err := overrideEntryExtCommunities(cloned, combinedECs); err != nil {
		return
	}

	// Gate VPNv4/VPNv6 BGP origination on synchronous MPLS VRF pop label install.
	labels, err := ctrl.allocator.EnsureVRFLabels(ctrl.ctx, vcfg.tableID)
	vpnLabel := uint32(0)
	if err == nil {
		if fam.AFI == family.AFIIPv6 {
			vpnLabel = labels.IPv6
		} else {
			vpnLabel = labels.IPv4
		}
	}
	if err != nil || vpnLabel == 0 {
		ctrl.withdrawOriginatedVPNOnly(vrfName, fam, pfx)
	} else {
		ctrl.originateVPNRoute(vrfName, &vcfg, vpnLabel, fam, pfx, cloned, isCE)
	}

	// Distribute directly to matching same-PE VRFs without MPLS encapsulation.
	ctrl.distributeSamePE(&vcfg, fam, pfx, cloned, combinedECs)
}

func (ctrl *l3vpnPEController) originateVPNRoute(vrfName string, vcfg *l3vpnVRFConfig, vpnLabel uint32, fam family.Family, pfx netip.Prefix, entry *storage.RouteEntry, isCE bool) {
	ctrl.originateVPNRouteTo(vrfName, vcfg, vpnLabel, fam, pfx, entry, isCE, "")
}

func (ctrl *l3vpnPEController) originateVPNRouteTo(vrfName string, vcfg *l3vpnVRFConfig, vpnLabel uint32, fam family.Family, pfx netip.Prefix, entry *storage.RouteEntry, isCE bool, peerSelector string) {
	vpnFam := family.Family{AFI: fam.AFI, SAFI: family.SAFIVPN}
	var nlriScratch [36]byte
	n := writeVPNWireNLRI(nlriScratch[:], vcfg.rd, vpnLabel, pfx)
	if n == 0 {
		return
	}
	nlriBytes := slices.Clone(nlriScratch[:n])

	wireBytes, err := entry.ToWireBytes()
	if err != nil {
		return
	}
	strippedWire := stripNextHopAttrsWire(wireBytes)
	h := fnv.New64a()
	_, _ = h.Write(strippedWire)
	attrHash := h.Sum64()

	key := localCustomerKey{vrfName: vrfName, fam: fam, pfx: pfx}
	ctrl.mu.Lock()
	sink := ctrl.updateSink
	prev, existed := ctrl.originatedVPN[key]
	ctrl.mu.Unlock()

	if sink == nil {
		return
	}

	targeted := peerSelector != ""
	if !targeted {
		if existed {
			if prev.label == vpnLabel && prev.attrHash == attrHash && slices.Equal(prev.nlri, nlriBytes) {
				return
			}
			// If RD or allocated VPN label changed for this key, withdraw the old NLRI first.
			if !slices.Equal(prev.nlri, nlriBytes) {
				delCmd := formatHexWithdrawCommand(prev.fam, prev.nlri)
				if err := sink.UpdateRoute(ctrl.ctx, rpc.UpdateRouteInput{
					NetworkInstance: "",
					PeerSelector:    "*",
					Command:         delCmd,
				}); err != nil {
					ctrl.reportUpdateRouteError("withdraw-before-relabel", vrfName, prev.fam, pfx, err)
				}
			}
		}
		peerSelector = "*"
	}

	cmd := formatHexAnnounceCommand(vpnFam, strippedWire, nlriBytes)
	if err := sink.UpdateRoute(ctrl.ctx, rpc.UpdateRouteInput{
		NetworkInstance: "",
		PeerSelector:    peerSelector,
		Command:         cmd,
	}); err != nil {
		ctrl.reportUpdateRouteError("vpn-announce", vrfName, vpnFam, pfx, err)
		return
	}

	if targeted {
		return
	}

	ctrl.mu.Lock()
	ctrl.originatedVPN[key] = originatedVPNState{
		fam:      vpnFam,
		nlri:     nlriBytes,
		attrHash: attrHash,
		label:    vpnLabel,
	}
	ctrl.mu.Unlock()

	incL3VPNExported()
	if !isCE {
		incL3VPNNonBGPExported()
	}
}

// distributeSamePE installs or withdraws local VRF routes directly into any
// co-located VRF on the same PE whose import policy matches combinedECs.
// RFC 4364 Section 4.3.6: local PE VRF-to-VRF delivery skips MPLS tunneling and
// uses direct next-hop lookup in the originating VRF's table.
func (ctrl *l3vpnPEController) distributeSamePE(srcVRF *l3vpnVRFConfig, fam family.Family, pfx netip.Prefix, entry *storage.RouteEntry, combinedECs []attribute.ExtendedCommunity) {
	vrfs, _ := ctrl.snapshotVRFs()
	key := localCustomerKey{vrfName: srcVRF.name, fam: fam, pfx: pfx}

	var nextTargets []l3vpnVRFConfig
	nextSet := make(map[string]struct{})
	for i := range vrfs {
		dst := &vrfs[i]
		if dst.name == srcVRF.name {
			continue
		}
		if routeTargetIntersects(combinedECs, dst.routeTargets.ImportWire) {
			nextTargets = append(nextTargets, *dst)
			nextSet[dst.name] = struct{}{}
		}
	}

	ctrl.mu.Lock()
	prevNames := slices.Clone(ctrl.samePESent[key])
	if len(nextTargets) == 0 {
		delete(ctrl.samePESent, key)
	} else {
		names := make([]string, 0, len(nextTargets))
		for i := range nextTargets {
			names = append(names, nextTargets[i].name)
		}
		ctrl.samePESent[key] = names
	}
	ctrl.mu.Unlock()

	for _, prevName := range prevNames {
		if _, still := nextSet[prevName]; still {
			continue
		}
		if dst, ok := ctrl.lookupVRFByName(prevName); ok {
			ctrl.removeImportedRouteFromVRF(&dst, srcVRF.rd, fam, pfx)
		}
	}

	if len(nextTargets) == 0 {
		return
	}

	rec := defaultVPNBest{
		fam:      family.Family{AFI: fam.AFI, SAFI: family.SAFIVPN},
		rd:       srcVRF.rd,
		pfx:      pfx,
		nextHop:  entryNextHopAddr(fam, *entry),
		entry:    *entry,
		hasEntry: true,
		peerAddr: hex.EncodeToString(srcVRF.rd.Bytes()),
		seq:      nextL3VPNSeq(),
	}
	for i := range nextTargets {
		ctrl.installImportedRouteInVRF(&nextTargets[i], &rec, fam, srcVRF.tableID, true)
	}
}

func (ctrl *l3vpnPEController) withdrawCustomerRoute(vrfName string, fam family.Family, pfx netip.Prefix) {
	key := localCustomerKey{vrfName: vrfName, fam: fam, pfx: pfx}
	ctrl.removeLocalBest(key)
	ctrl.withdrawOriginatedVPNOnly(vrfName, fam, pfx)
	ctrl.withdrawSamePEOnly(vrfName, fam, pfx)
}

func (ctrl *l3vpnPEController) withdrawOriginatedVPNOnly(vrfName string, fam family.Family, pfx netip.Prefix) {
	key := localCustomerKey{vrfName: vrfName, fam: fam, pfx: pfx}
	ctrl.mu.Lock()
	sink := ctrl.updateSink
	prev, existed := ctrl.originatedVPN[key]
	if existed {
		delete(ctrl.originatedVPN, key)
	}
	ctrl.mu.Unlock()

	if !existed {
		return
	}
	if sink == nil {
		return
	}
	cmd := formatHexWithdrawCommand(prev.fam, prev.nlri)
	if err := sink.UpdateRoute(ctrl.ctx, rpc.UpdateRouteInput{
		NetworkInstance: "",
		PeerSelector:    "*",
		Command:         cmd,
	}); err != nil {
		ctrl.reportUpdateRouteError("vpn-withdraw", vrfName, prev.fam, pfx, err)
	}
	incL3VPNWithdrawn()
}

func isNoPeersMatchError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, route.ErrNoPeersMatch) {
		return true
	}
	return strings.Contains(err.Error(), "no peers match selector")
}

func (ctrl *l3vpnPEController) reportUpdateRouteError(op, vrfName string, fam family.Family, pfx netip.Prefix, err error) {
	var msgBuf textbuf.Buffer
	msgBuf.Str("l3vpn: UpdateRoute ").Str(op).Str(" failed for vrf ").Str(vrfName).
		Byte(' ').Str(fam.String()).Byte(' ').Str(pfx.String()).Str(": ").Err(err)
	msg := msgBuf.String()
	if isNoPeersMatchError(err) {
		logger().Debug(msg,
			"op", op,
			"vrf", vrfName,
			"family", fam.String(),
			"prefix", pfx.String(),
			"error", err)
		return
	}
	if ctrl.rp != nil {
		if ctrl.rp.issues != nil {
			_ = raiseTransientIssue(ctrl.rp.issues, codeDoctorBGPForwardRefused, vrfName, msg, fixShowErrors)
		}
	}
	logger().Warn(msg,
		"code", codeDoctorBGPForwardRefused,
		"op", op,
		"vrf", vrfName,
		"family", fam.String(),
		"prefix", pfx.String(),
		"fix", fixShowErrors,
		"error", err)
}

func (ctrl *l3vpnPEController) withdrawSamePEOnly(vrfName string, fam family.Family, pfx netip.Prefix) {
	key := localCustomerKey{vrfName: vrfName, fam: fam, pfx: pfx}
	ctrl.mu.Lock()
	prevNames := slices.Clone(ctrl.samePESent[key])
	if len(prevNames) > 0 {
		delete(ctrl.samePESent, key)
	}
	ctrl.mu.Unlock()

	if len(prevNames) == 0 {
		return
	}
	srcCfg, ok := ctrl.lookupVRFByName(vrfName)
	if !ok {
		return
	}
	for _, dstName := range prevNames {
		if dst, exists := ctrl.lookupVRFByName(dstName); exists {
			ctrl.removeImportedRouteFromVRF(&dst, srcCfg.rd, fam, pfx)
		}
	}
}

func (ctrl *l3vpnPEController) withdrawVRFOriginations(vcfg *l3vpnVRFConfig) {
	ctrl.mu.Lock()
	var keys []localCustomerKey
	seen := make(map[localCustomerKey]struct{})
	for k := range ctrl.originatedVPN {
		if k.vrfName == vcfg.name {
			if _, ok := seen[k]; !ok {
				seen[k] = struct{}{}
				keys = append(keys, k)
			}
		}
	}
	for k := range ctrl.samePESent {
		if k.vrfName == vcfg.name {
			if _, ok := seen[k]; !ok {
				seen[k] = struct{}{}
				keys = append(keys, k)
			}
		}
	}
	ctrl.mu.Unlock()

	for _, k := range keys {
		ctrl.withdrawOriginatedVPNOnly(k.vrfName, k.fam, k.pfx)
		ctrl.withdrawSamePEWithRD(vcfg.rd, k)
	}
}

func (ctrl *l3vpnPEController) withdrawSamePEWithRD(srcRD nlri.RouteDistinguisher, key localCustomerKey) {
	ctrl.mu.Lock()
	prevNames := slices.Clone(ctrl.samePESent[key])
	if len(prevNames) > 0 {
		delete(ctrl.samePESent, key)
	}
	ctrl.mu.Unlock()

	for _, dstName := range prevNames {
		if dst, exists := ctrl.lookupVRFByName(dstName); exists {
			ctrl.removeImportedRouteFromVRF(&dst, srcRD, key.fam, key.pfx)
		}
	}
}

func (ctrl *l3vpnPEController) reevaluateLocalExports() {
	type localItem struct {
		key   localCustomerKey
		entry storage.RouteEntry
		isCE  bool
	}
	ctrl.mu.Lock()
	var items []localItem
	for k := range ctrl.localBest {
		v := ctrl.localBest[k]
		if cloned := v.entry.Clone(); cloned != nil {
			items = append(items, localItem{key: k, entry: *cloned, isCE: v.isCE})
		}
	}
	ctrl.mu.Unlock()

	for i := range items {
		it := &items[i]
		ctrl.exportCustomerRoute(it.key.vrfName, it.key.fam, it.key.pfx, &it.entry, it.isCE)
		it.entry.Release()
	}
}

func (ctrl *l3vpnPEController) reofferCustomerRouteToPeer(vrfName string, fam family.Family, pfx netip.Prefix, entry *storage.RouteEntry, isCE bool, peerSelector string) {
	if entry == nil {
		return
	}
	if !pfx.IsValid() {
		return
	}
	if !ctrl.ready.Load() {
		return
	}
	if peerSelector == "" {
		return
	}
	vcfg, ok := ctrl.lookupVRFByName(vrfName)
	if !ok {
		return
	}
	if !vcfg.hasRD {
		return
	}
	if len(vcfg.routeTargets.ExportWire) == 0 {
		return
	}
	combinedECs, allowed := sanitizeCEExtCommunities(entry, vcfg.routeTargets.AllowCEWire, vcfg.routeTargets.ExportWire, isCE)
	if !allowed {
		return
	}
	cloned := entry.Clone()
	if cloned == nil {
		return
	}
	defer cloned.Release()
	if err := overrideEntryExtCommunities(cloned, combinedECs); err != nil {
		return
	}
	labels, err := ctrl.allocator.EnsureVRFLabels(ctrl.ctx, vcfg.tableID)
	if err != nil {
		return
	}
	vpnLabel := labels.IPv4
	if fam.AFI == family.AFIIPv6 {
		vpnLabel = labels.IPv6
	}
	if vpnLabel == 0 {
		return
	}
	ctrl.originateVPNRouteTo(vrfName, &vcfg, vpnLabel, fam, pfx, cloned, isCE, peerSelector)
}

func (ctrl *l3vpnPEController) handlePeerUpResync(instance string, peer netip.Addr) {
	if !ctrl.ready.Load() {
		return
	}
	if instance != "" {
		ctrl.resyncVRFCEOriginations(instance, peer)
		return
	}
	type localItem struct {
		key   localCustomerKey
		entry storage.RouteEntry
		isCE  bool
		orig  bool
	}
	ctrl.mu.Lock()
	var items []localItem
	for k := range ctrl.localBest {
		v := ctrl.localBest[k]
		if cloned := v.entry.Clone(); cloned != nil {
			_, alreadyOriginated := ctrl.originatedVPN[k]
			items = append(items, localItem{
				key:   k,
				entry: *cloned,
				isCE:  v.isCE,
				orig:  alreadyOriginated,
			})
		}
	}
	ctrl.mu.Unlock()

	peerSel := ""
	if peer.IsValid() {
		peerSel = peer.String()
	}
	for i := range items {
		it := &items[i]
		if !it.orig {
			ctrl.exportCustomerRoute(it.key.vrfName, it.key.fam, it.key.pfx, &it.entry, it.isCE)
		} else if peerSel != "" {
			ctrl.reofferCustomerRouteToPeer(it.key.vrfName, it.key.fam, it.key.pfx, &it.entry, it.isCE, peerSel)
		}
		it.entry.Release()
	}
}
