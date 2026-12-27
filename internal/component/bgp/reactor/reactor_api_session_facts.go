// Design: docs/architecture/exabgp-bridge.md — neutral per-session inspection facts and applied static peers
// Overview: reactor_api.go — reactorAPIAdapter and PeerInfo snapshots
// Related: delivery_graph.go — canonical bus path derivation for peers

package reactor

import (
	"maps"
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/family"
)

var _ plugin.AppliedPeerSettingsProvider = (*reactorAPIAdapter)(nil)

// populateSessionFactsSnapshot fills the neutral session-inspection fields on
// info from s (allowlisted non-secret config), the selected physical session
// (remote OPEN facts, per-kind frame counters, cumulative validated NLRI
// counters, negotiated ADD-PATH directions), and the peer's negotiated state.
//
// Lock ordering: callers MUST NOT hold Peer.mu when calling this function,
// because it acquires session.mu.RLock.
func populateSessionFactsSnapshot(
	info *plugin.PeerInfo,
	s *PeerSettings,
	session *Session,
	peerNeg *NegotiatedCapabilities,
) {
	info.CanonicalPath = deliveryPeerPathForSettings(s)
	info.ConfiguredPort = s.PeerKey().Port()
	info.ConfiguredLocalAddress = s.LocalAddress
	info.ConfiguredHoldTime = s.ReceiveHoldTime
	info.ConfiguredPassive = !s.Connection.Connect && s.Connection.Accept
	info.ConfiguredTTL = s.OutTTL

	cfgCaps, cfgAddPath, _ := configuredCapabilitiesFromSettings(s)
	info.ConfiguredCapabilities = cfgCaps
	info.ConfiguredAddPath = cfgAddPath

	var sessionNeg *capability.Negotiated
	if session != nil {
		info.SessionMessageCounts = session.sessionMessages.snapshot()
		info.SessionPrefixCounts = session.sessionPrefixes.snapshot()

		session.mu.RLock()
		peerOpen := session.peerOpen
		sessionNeg = session.negotiated
		session.mu.RUnlock()

		if peerOpen != nil {
			info.RemoteOpenReceived = true
			info.RemoteHoldTime = peerOpen.HoldTime
			if peerOpen.BGPIdentifier != 0 {
				info.RemoteRouterID = peerOpen.BGPIdentifier
			}
			info.RemoteCapabilities, info.RemoteFamilies, info.RemoteAddPath = remoteOpenFacts(peerOpen)
		}
	}

	info.NegotiatedAddPathDirs = negotiatedAddPathDirs(sessionNeg, peerNeg)
}

// configuredCapabilitiesFromSettings projects allowlisted local capability
// configuration from PeerSettings without reading any authentication secret.
func configuredCapabilitiesFromSettings(s *PeerSettings) (
	plugin.PeerCapabilityOffer,
	[]plugin.PeerAddPathDirections,
	[]family.Family,
) {
	offer := plugin.PeerCapabilityOffer{
		AS4: !s.DisableASN4,
	}
	var addPathMap map[family.Family]capability.AddPathMode
	var famSet map[family.Family]bool

	for _, c := range s.Capabilities {
		switch capVal := c.(type) {
		case *capability.RouteRefresh:
			offer.RouteRefresh = true
		case *capability.EnhancedRouteRefresh:
			offer.EnhancedRR = true
		case *capability.ExtendedMessage:
			offer.ExtendedMessage = true
		case *capability.GracefulRestart:
			offer.GracefulRestart = true
			offer.GRRestartTime = capVal.RestartTime
		case *capability.AddPath:
			addPathMap = mergeAddPathCapability(addPathMap, capVal)
		case *capability.Multiprotocol:
			if famSet == nil {
				famSet = make(map[family.Family]bool)
			}
			famSet[family.Family{AFI: capVal.AFI, SAFI: capVal.SAFI}] = true
		}
	}

	if !offer.GracefulRestart {
		if grCfg, ok := s.RawCapabilityConfig["graceful-restart"]; ok {
			if !slices.Contains(s.RefusedCapabilities, capability.CodeGracefulRestart) {
				offer.GracefulRestart = true
				if restartTimeText, hasRT := grCfg["restart-time"]; hasRT {
					if rt, err := strconv.ParseUint(restartTimeText, 10, 16); err == nil {
						offer.GRRestartTime = uint16(rt)
					}
				}
			}
		}
	}

	var fams []family.Family
	if len(famSet) == 0 {
		fams = []family.Family{family.IPv4Unicast}
	} else {
		fams = make([]family.Family, 0, len(famSet))
		for f := range famSet {
			fams = append(fams, f)
		}
		slices.SortFunc(fams, compareFamily)
	}

	return offer, sortedAddPathDirs(addPathMap), fams
}

// remoteOpenFacts extracts raw remote capabilities, families, and ADD-PATH
// advertisements from an admitted remote OPEN message.
func remoteOpenFacts(open *message.Open) (
	plugin.PeerCapabilityOffer,
	[]family.Family,
	[]plugin.PeerAddPathDirections,
) {
	caps, err := capability.ParseFromOptionalParams(open.OptionalParams, open.ExtendedParams)
	if err != nil {
		// Remote OPEN already passed admission; tolerate any unexpected tail gracefully.
		return plugin.PeerCapabilityOffer{}, []family.Family{family.IPv4Unicast}, nil
	}

	var offer plugin.PeerCapabilityOffer
	var addPathMap map[family.Family]capability.AddPathMode
	var famSet map[family.Family]bool

	for _, c := range caps {
		switch capVal := c.(type) {
		case *capability.ASN4:
			offer.AS4 = true
		case *capability.RouteRefresh:
			offer.RouteRefresh = true
		case *capability.EnhancedRouteRefresh:
			offer.EnhancedRR = true
		case *capability.ExtendedMessage:
			offer.ExtendedMessage = true
		case *capability.GracefulRestart:
			offer.GracefulRestart = true
			offer.GRRestartTime = capVal.RestartTime
		case *capability.AddPath:
			addPathMap = mergeAddPathCapability(addPathMap, capVal)
		case *capability.Multiprotocol:
			if famSet == nil {
				famSet = make(map[family.Family]bool)
			}
			famSet[family.Family{AFI: capVal.AFI, SAFI: capVal.SAFI}] = true
		}
	}

	var fams []family.Family
	if len(famSet) == 0 {
		fams = []family.Family{family.IPv4Unicast}
	} else {
		fams = make([]family.Family, 0, len(famSet))
		for f := range famSet {
			fams = append(fams, f)
		}
		slices.SortFunc(fams, compareFamily)
	}

	return offer, fams, sortedAddPathDirs(addPathMap)
}

func mergeAddPathCapability(
	dst map[family.Family]capability.AddPathMode,
	ap *capability.AddPath,
) map[family.Family]capability.AddPathMode {
	if ap == nil {
		return dst
	}
	for _, entry := range ap.Families {
		if entry.Mode == capability.AddPathNone {
			continue
		}
		if dst == nil {
			dst = make(map[family.Family]capability.AddPathMode)
		}
		f := family.Family{AFI: entry.AFI, SAFI: entry.SAFI}
		dst[f] |= entry.Mode
	}
	return dst
}

func negotiatedAddPathDirs(
	sessionNeg *capability.Negotiated,
	peerNeg *NegotiatedCapabilities,
) []plugin.PeerAddPathDirections {
	var modes map[family.Family]capability.AddPathMode
	if sessionNeg != nil {
		for _, f := range sessionNeg.Families() {
			if m := sessionNeg.AddPathMode(f); m != 0 {
				if modes == nil {
					modes = make(map[family.Family]capability.AddPathMode)
				}
				modes[f] = m
			}
		}
		return sortedAddPathDirs(modes)
	}
	if peerNeg != nil {
		return sortedAddPathDirs(peerNeg.addPath)
	}
	return nil
}

func sortedAddPathDirs(modes map[family.Family]capability.AddPathMode) []plugin.PeerAddPathDirections {
	if len(modes) == 0 {
		return nil
	}
	out := make([]plugin.PeerAddPathDirections, 0, len(modes))
	for f, mode := range modes {
		send := mode&capability.AddPathSend != 0
		recv := mode&capability.AddPathReceive != 0
		if !send {
			if !recv {
				continue
			}
		}
		out = append(out, plugin.PeerAddPathDirections{
			Family:  f,
			Send:    send,
			Receive: recv,
		})
	}
	slices.SortFunc(out, func(a, b plugin.PeerAddPathDirections) int {
		return compareFamily(a.Family, b.Family)
	})
	return out
}

func compareFamily(a, b family.Family) int {
	if family.FamilyLess(a, b) {
		return -1
	}
	if family.FamilyLess(b, a) {
		return 1
	}
	return 0
}

// AppliedStaticPeers resolves concrete static peers from the immutable applied
// configuration tree, skipping incomplete peers and excluding addressless
// dynamic templates. Authentication secrets are never included.
func (a *reactorAPIAdapter) AppliedStaticPeers() ([]plugin.AppliedPeerInfo, error) {
	return a.AppliedStaticPeersInInstance("")
}

// AppliedStaticPeersInInstance resolves concrete static peers belonging
// strictly to networkInstance ("" or "default" = top-level bgp; named VRF =
// network > instance > <name> > bgp).
func (a *reactorAPIAdapter) AppliedStaticPeersInInstance(networkInstance string) ([]plugin.AppliedPeerInfo, error) {
	inst := canonicalInstance(networkInstance)
	tree := a.GetConfigTree()
	// refuse-by-default: guards reactorAPIAdapter -- an empty applied tree declares no static BGP peers.
	if len(tree) == 0 {
		return nil, nil
	}

	a.r.mu.RLock()
	resolver := a.r.staticPeersFromTreeFunc
	a.r.mu.RUnlock()

	var resolved []*PeerSettings
	if inst == "" {
		if resolver != nil {
			var err error
			resolved, err = resolver(tree)
			if err != nil {
				return nil, err
			}
		} else {
			bgpTree, ok := tree[configRootNameBGP].(map[string]any)
			// refuse-by-default: guards reactorAPIAdapter -- an applied tree without a bgp section declares no static BGP peers.
			if !ok {
				return nil, nil
			}
			var err error
			resolved, _, err = PeersAndSkippedFromTree(bgpTree)
			if err != nil {
				return nil, err
			}
		}
	} else {
		bgpTree, ok := bgpSubtreeInConfigTree(tree, inst)
		// refuse-by-default: guards reactorAPIAdapter -- an applied tree without this instance's bgp section declares no static BGP peers.
		if !ok {
			return nil, nil
		}
		if resolver != nil {
			synthetic := maps.Clone(tree)
			synthetic[configRootNameBGP] = bgpTree
			var err error
			resolved, err = resolver(synthetic)
			if err != nil {
				return nil, err
			}
		} else {
			var err error
			resolved, _, err = PeersAndSkippedFromTree(bgpTree)
			if err != nil {
				return nil, err
			}
		}
		for _, ps := range resolved {
			if ps != nil {
				ps.NetworkInstance = inst
			}
		}
	}

	out := make([]plugin.AppliedPeerInfo, 0, len(resolved))
	for _, ps := range resolved {
		if ps == nil {
			continue
		}
		if ps.IsDynamic {
			continue
		}
		if !ps.Address.IsValid() {
			continue
		}
		dp := deliveryPeerFromSettings(ps)
		cfgCaps, cfgAddPath, cfgFams := configuredCapabilitiesFromSettings(ps)
		out = append(out, plugin.AppliedPeerInfo{
			Name:                   ps.Name,
			GroupName:              ps.GroupName,
			CanonicalPath:          deliveryPeerPathForSettings(ps),
			Address:                ps.Address,
			ConfiguredPort:         ps.PeerKey().Port(),
			ConfiguredLocalAddress: ps.LocalAddress,
			LocalAS:                ps.LocalAS,
			PeerAS:                 ps.PeerAS,
			RouterID:               ps.RouterID,
			ConfiguredHoldTime:     ps.ReceiveHoldTime,
			ConfiguredPassive:      !ps.Connection.Connect && ps.Connection.Accept,
			ConfiguredTTL:          ps.OutTTL,
			GTSMMinTTL:             ps.MinTTL,
			ConfiguredFamilies:     cfgFams,
			ConfiguredCapabilities: cfgCaps,
			ConfiguredAddPath:      cfgAddPath,
			Bus: plugin.AppliedPeerBusInfo{
				Path:            dp.Path,
				ParentPath:      dp.ParentPath,
				SecondaryPaths:  slices.Clone(dp.SecondaryPaths),
				Bus:             dp.Bus.Clone(),
				BusInherited:    dp.BusOrigin == busgraph.BusOriginInherited,
				BusSource:       dp.BusSource,
				OwnBus:          dp.OwnBus.Clone(),
				ParentBus:       dp.ParentBus.Clone(),
				ParentBusSource: dp.ParentBusSource,
				SessionFacts:    maps.Clone(dp.SessionFacts),
			},
		})
	}
	return out, nil
}
