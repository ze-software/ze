// Design: docs/architecture/exabgp-bridge.md -- ExaBGP 5.0.15 and 6.0 neighbor inspection reply rendering
// Related: bridge_show_neighbor.go -- command parsing, session-facts decoding, and selector matching
// Related: bridge_family.go -- exabgpFamilyName for ExaBGP AFI/SAFI spellings

package bridge

import (
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/bgp/fsmstate"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The words of ExaBGP's show neighbor replies.
// enumeration: exempt (ExaBGP's reply words for a capability and its add-path direction; ExaBGP owns these words, and Ze's add-path leaves do not declare them)
const (
	showValDisabled    = "disabled"
	showValEnabled     = "enabled"
	showValUnknown     = "unknown"
	showValNull        = "null"
	showValTrue        = "true"
	showValFalse       = "false"
	showValSend        = "send"
	showValReceive     = "receive"
	showValSendReceive = "send/receive"
	showValNone        = "none"
	showValDisabledFSM = "DISABLED"
	showConfigEnable   = "enable"
	showConfigDisable  = "disable"

	showCapASN4            = "asn4"
	showCapRouteRefresh    = "route-refresh"
	showCapMultiSession    = "multi-session"
	showCapOperational     = "operational"
	showCapAddPath         = "add-path"
	showCapExtendedMessage = "extended-message"
	showCapGracefulRestart = "graceful-restart"

	showUsageReply    = "usage: show neighbor [<ip>] [summary|extensive|configuration] [json]\n"
	showSummaryHeader = "Peer            AS        up/down state       |     #sent     #recvd\n"
)

// showNeighborCapSummary holds the precomputed local/remote values for the
// seven capabilities ordered identically in ExaBGP 5.0.15 and 6.0.
type showNeighborCapSummary struct {
	localAS4      bool
	remoteAS4     bool
	localRR       bool
	remoteRR      bool
	localAddPath  ShowNeighborAddPathDirs
	remoteAddPath ShowNeighborAddPathDirs
	localExtMsg   bool
	remoteExtMsg  bool
	localGR       bool
	localGRTime   uint16
	remoteGR      bool
	remoteGRTime  uint16
}

// ShowNeighborReply renders the ExaBGP process reply bytes for query over the
// authorized peer rows. An API 6 narrowing selector with no match returns
// errSelectorMatchesNoPeer.
func ShowNeighborReply(version APIVersion, query *ShowNeighborQuery, peers []ShowNeighborPeer) ([]byte, error) {
	if query == nil {
		panic("BUG: show neighbor reply called with nil query")
	}
	matched := filterShowNeighborPeers(query, peers)
	if query.API6 {
		if query.hasNarrowingSelector() {
			if len(matched) == 0 {
				return nil, errSelectorMatchesNoPeer
			}
		}
		return renderShowNeighborJSON(true, matched), nil
	}
	if query.UsageOnly {
		return []byte(showUsageReply), nil
	}
	if query.JSON {
		return renderShowNeighborJSON(false, matched), nil
	}
	if version == APIV6 {
		return renderShowNeighborJSON(true, matched), nil
	}
	switch query.Mode {
	case ShowNeighborModeSummary:
		return renderShowNeighborSummary(matched), nil
	case ShowNeighborModeExtensive:
		return renderShowNeighborExtensive(matched), nil
	case ShowNeighborModeConfiguration:
		return renderShowNeighborConfiguration(matched), nil
	case ShowNeighborModeNone:
		return []byte(showUsageReply), nil
	case ShowNeighborModeUnspecified:
		panic("BUG: show neighbor reply called with unspecified mode")
	default:
		panic("BUG: invalid show neighbor mode")
	}
}

func showNeighborFSMLabel(api6 bool, peer *ShowNeighborPeer) string {
	if api6 {
		if peer.FSM == fsmstate.Idle {
			if peer.StateReason == showReasonOpShutdown {
				return showValDisabledFSM
			}
		}
	}
	return peer.FSM.String()
}

func showNeighborDurationSeconds(peer *ShowNeighborPeer) (up bool, duration int64) {
	if peer.UptimeSeconds > 0 {
		return true, peer.UptimeSeconds
	}
	if peer.HasEstablished {
		if peer.DowntimeSeconds > 0 {
			return false, peer.DowntimeSeconds
		}
	}
	return false, 0
}

func summarizeShowNeighborCaps(p *ShowNeighborPeer) showNeighborCapSummary {
	remoteAS4 := p.RemoteCapabilities.AS4
	if p.NegotiationComplete {
		remoteAS4 = p.NegotiatedCapabilities.AS4
	}
	return showNeighborCapSummary{
		localAS4:      p.LocalCapabilities.AS4,
		remoteAS4:     remoteAS4,
		localRR:       p.LocalCapabilities.RouteRefresh || p.LocalCapabilities.EnhancedRR,
		remoteRR:      p.RemoteCapabilities.RouteRefresh || p.RemoteCapabilities.EnhancedRR,
		localAddPath:  aggregateAddPathDirs(p.ConfiguredAddPath),
		remoteAddPath: aggregateAddPathDirs(p.RemoteAddPath),
		localExtMsg:   p.LocalCapabilities.ExtendedMessage,
		remoteExtMsg:  p.RemoteCapabilities.ExtendedMessage,
		localGR:       p.LocalCapabilities.GracefulRestart,
		localGRTime:   p.LocalCapabilities.GracefulRestartTime,
		remoteGR:      p.RemoteCapabilities.GracefulRestart,
		remoteGRTime:  p.RemoteCapabilities.GracefulRestartTime,
	}
}

func aggregateAddPathDirs(m map[string]ShowNeighborAddPathDirs) ShowNeighborAddPathDirs {
	var out ShowNeighborAddPathDirs
	for _, d := range m {
		if d.Send {
			out.Send = true
		}
		if d.Receive {
			out.Receive = true
		}
	}
	return out
}

func addPathModeLabel(d ShowNeighborAddPathDirs) string {
	if d.Send {
		if d.Receive {
			return showValSendReceive
		}
		return showValSend
	}
	if d.Receive {
		return showValReceive
	}
	return showValDisabled
}

func peerCommonFamily(p *ShowNeighborPeer, zeFamily string) bool {
	if p.NegotiationComplete {
		return slices.Contains(p.NegotiatedFamilies, zeFamily)
	}
	return slices.Contains(p.RemoteFamilies, zeFamily)
}

func renderShowNeighborJSON(api6 bool, peers []ShowNeighborPeer) []byte {
	var tb textbuf.Buffer
	tb.Byte('[')
	emitted := 0
	for i := range peers {
		p := &peers[i]
		if !api6 {
			if !p.Live {
				continue
			}
		}
		if emitted > 0 {
			tb.Str(", ")
		}
		writeShowNeighborJSONRow(&tb, api6, p)
		emitted++
	}
	tb.Str("]\n")
	return tb.Bytes()
}

func writeShowNeighborJSONRow(tb *textbuf.Buffer, api6 bool, p *ShowNeighborPeer) {
	if !p.Live {
		tb.Str(`{"peer-address": `).Str(jsonString(p.Address.String()))
		tb.Str(`, "local-address": `)
		writeJSONOptionalAddr(tb, p.effectiveLocalAddress())
		tb.Str(`, "peer-as": `)
		writeJSONOptionalUint32(tb, p.HasPeerAS, p.PeerAS)
		tb.Str(`, "local-as": `)
		writeJSONOptionalUint32(tb, p.HasLocalAS, p.LocalAS)
		tb.Byte('}')
		return
	}

	up, duration := showNeighborDurationSeconds(p)
	state := showStateDown
	if up {
		state = showStateUp
	}
	fsm := showNeighborFSMLabel(api6, p)
	caps := summarizeShowNeighborCaps(p)

	tb.Str(`{"state": `).Str(jsonString(state))
	tb.Str(`, "duration": `).Int(duration)
	tb.Str(`, "fsm": `).Str(jsonString(fsm))

	// Local endpoint object: capabilities, families, add-path, address, as, id, hold.
	tb.Str(`, "local": {"capabilities": `)
	writeJSONLocalCapabilities(tb, &caps)
	tb.Str(`, "families": `)
	writeJSONLocalFamilies(tb, p.ConfiguredFamilies)
	tb.Str(`, "add-path": `)
	writeJSONSideAddPath(tb, p, true)
	tb.Str(`, "address": `)
	writeJSONOptionalAddr(tb, p.effectiveLocalAddress())
	tb.Str(`, "as": `)
	writeJSONOptionalUint32(tb, p.HasLocalAS, p.LocalAS)
	tb.Str(`, "id": `)
	writeJSONOptionalAddr(tb, p.RouterID)
	tb.Str(`, "hold": `).Int(int64(p.LocalHoldTime)).Byte('}')

	// Peer endpoint object: capabilities, families, add-path, address, as, id, hold.
	tb.Str(`, "peer": {"capabilities": `)
	writeJSONPeerCapabilities(tb, p.RemoteOpenReceived, &caps)
	tb.Str(`, "families": `)
	writeJSONPeerFamilies(tb, p)
	tb.Str(`, "add-path": `)
	writeJSONSideAddPath(tb, p, false)
	tb.Str(`, "address": `).Str(jsonString(p.Address.String()))
	tb.Str(`, "as": `)
	writeJSONOptionalUint32(tb, p.HasPeerAS, p.PeerAS)
	tb.Str(`, "id": `)
	if p.RemoteOpenReceived {
		writeJSONOptionalAddr(tb, p.RemoteRouterID)
	} else {
		tb.Str(showValNull)
	}
	tb.Str(`, "hold": `)
	if p.RemoteOpenReceived {
		if p.HasRemoteHoldTime {
			tb.Int(int64(p.RemoteHoldTime))
		} else {
			tb.Str(showValNull)
		}
	} else {
		tb.Str(showValNull)
	}
	tb.Byte('}')

	// Messages object: sent then received.
	tb.Str(`, "messages": {"sent": `)
	writeShowNeighborJSONMessages(tb, p.MessagesSent)
	tb.Str(`, "received": `)
	writeShowNeighborJSONMessages(tb, p.MessagesReceived)
	tb.Byte('}')

	// Top-level negotiated aggregates: capabilities, families, add-path.
	tb.Str(`, "capabilities": `)
	writeJSONAggregateCapabilities(tb, api6, p.RemoteOpenReceived, &caps)
	tb.Str(`, "families": `)
	writeJSONCommonFamilies(tb, p)
	tb.Str(`, "add-path": `)
	writeJSONAggregateAddPath(tb, p)

	if api6 {
		tb.Str(`, "prefixes": {"received": `).Uint(p.Prefixes.Received)
		tb.Str(`, "withdrawn": `).Uint(p.Prefixes.Withdrawn).Byte('}')
	}
	tb.Byte('}')
}

func writeJSONLocalCapabilities(tb *textbuf.Buffer, c *showNeighborCapSummary) {
	tb.Str(`{"`).Str(showCapASN4).Str(`": `)
	writeJSONBool(tb, c.localAS4)
	tb.Str(`, "`).Str(showCapRouteRefresh).Str(`": `)
	writeJSONBool(tb, c.localRR)
	tb.Str(`, "`).Str(showCapMultiSession).Str(`": `).Str(showValFalse)
	tb.Str(`, "`).Str(showCapOperational).Str(`": `).Str(showValFalse)
	tb.Str(`, "`).Str(showCapAddPath).Str(`": `)
	writeJSONAddPathCap(tb, c.localAddPath)
	tb.Str(`, "`).Str(showCapExtendedMessage).Str(`": `)
	writeJSONBool(tb, c.localExtMsg)
	tb.Str(`, "`).Str(showCapGracefulRestart).Str(`": `)
	writeJSONGRCap(tb, c.localGR, c.localGRTime)
	tb.Byte('}')
}

func writeJSONPeerCapabilities(tb *textbuf.Buffer, remoteOpen bool, c *showNeighborCapSummary) {
	if !remoteOpen {
		tb.Str(`{"`).Str(showCapASN4).Str(`": `).Str(showValNull)
		tb.Str(`, "`).Str(showCapRouteRefresh).Str(`": `).Str(showValNull)
		tb.Str(`, "`).Str(showCapMultiSession).Str(`": `).Str(showValNull)
		tb.Str(`, "`).Str(showCapOperational).Str(`": `).Str(showValNull)
		tb.Str(`, "`).Str(showCapAddPath).Str(`": `).Str(showValNull)
		tb.Str(`, "`).Str(showCapExtendedMessage).Str(`": `).Str(showValNull)
		tb.Str(`, "`).Str(showCapGracefulRestart).Str(`": `).Str(showValNull).Byte('}')
		return
	}
	tb.Str(`{"`).Str(showCapASN4).Str(`": `)
	writeJSONBool(tb, c.remoteAS4)
	tb.Str(`, "`).Str(showCapRouteRefresh).Str(`": `)
	writeJSONBool(tb, c.remoteRR)
	tb.Str(`, "`).Str(showCapMultiSession).Str(`": `).Str(showValFalse)
	tb.Str(`, "`).Str(showCapOperational).Str(`": `).Str(showValFalse)
	tb.Str(`, "`).Str(showCapAddPath).Str(`": `)
	writeJSONAddPathCap(tb, c.remoteAddPath)
	tb.Str(`, "`).Str(showCapExtendedMessage).Str(`": `)
	writeJSONBool(tb, c.remoteExtMsg)
	tb.Str(`, "`).Str(showCapGracefulRestart).Str(`": `)
	writeJSONGRCap(tb, c.remoteGR, c.remoteGRTime)
	tb.Byte('}')
}

func writeJSONAddPathCap(tb *textbuf.Buffer, d ShowNeighborAddPathDirs) {
	if !d.Send {
		if !d.Receive {
			tb.Str(showValFalse)
			return
		}
	}
	tb.Str(jsonString(addPathModeLabel(d)))
}

func writeJSONGRCap(tb *textbuf.Buffer, enabled bool, restartTime uint16) {
	if !enabled {
		tb.Str(showValFalse)
		return
	}
	if restartTime > 0 {
		tb.Uint32(uint32(restartTime))
		return
	}
	tb.Str(showValTrue)
}

func writeJSONAggregateCapabilities(tb *textbuf.Buffer, api6, remoteOpen bool, c *showNeighborCapSummary) {
	tb.Byte('[')
	if !remoteOpen {
		tb.Byte(']')
		return
	}
	localAP := c.localAddPath.Send || c.localAddPath.Receive
	remoteAP := c.remoteAddPath.Send || c.remoteAddPath.Receive
	entries := [7]struct {
		name   string
		local  bool
		remote bool
	}{
		{showCapASN4, c.localAS4, c.remoteAS4},
		{showCapRouteRefresh, c.localRR, c.remoteRR},
		{showCapMultiSession, false, false},
		{showCapOperational, false, false},
		{showCapAddPath, localAP, remoteAP},
		{showCapExtendedMessage, c.localExtMsg, c.remoteExtMsg},
		{showCapGracefulRestart, c.localGR, c.remoteGR},
	}
	emitted := 0
	for _, entry := range entries {
		include := entry.remote
		if api6 {
			include = entry.local && entry.remote
		}
		if !include {
			continue
		}
		if emitted > 0 {
			tb.Str(", ")
		}
		tb.Str(jsonString(entry.name))
		emitted++
	}
	tb.Byte(']')
}

func writeJSONLocalFamilies(tb *textbuf.Buffer, families []string) {
	tb.Byte('{')
	for i, zf := range families {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Str(jsonString(exabgpFamilyName(zf))).Str(": ").Str(showValTrue)
	}
	tb.Byte('}')
}

func writeJSONPeerFamilies(tb *textbuf.Buffer, p *ShowNeighborPeer) {
	tb.Byte('{')
	for i, zf := range p.ConfiguredFamilies {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Str(jsonString(exabgpFamilyName(zf))).Str(": ")
		if !p.RemoteOpenReceived {
			tb.Str(showValNull)
			continue
		}
		writeJSONBool(tb, peerCommonFamily(p, zf))
	}
	tb.Byte('}')
}

func writeJSONCommonFamilies(tb *textbuf.Buffer, p *ShowNeighborPeer) {
	tb.Byte('[')
	if !p.RemoteOpenReceived {
		tb.Byte(']')
		return
	}
	emitted := 0
	for _, zf := range p.ConfiguredFamilies {
		if !peerCommonFamily(p, zf) {
			continue
		}
		if emitted > 0 {
			tb.Str(", ")
		}
		tb.Str(jsonString(exabgpFamilyName(zf)))
		emitted++
	}
	tb.Byte(']')
}

func writeJSONSideAddPath(tb *textbuf.Buffer, p *ShowNeighborPeer, isLocal bool) {
	tb.Byte('{')
	for i, zf := range p.ConfiguredFamilies {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Str(jsonString(exabgpFamilyName(zf))).Str(": ")
		cfg := p.ConfiguredAddPath[zf]
		if !cfg.Send && !cfg.Receive {
			tb.Str(showValFalse)
			continue
		}
		if !p.RemoteOpenReceived {
			tb.Str(showValNull)
			continue
		}
		neg := p.NegotiatedAddPath[zf]
		if isLocal {
			writeJSONBool(tb, neg.Send)
		} else {
			writeJSONBool(tb, neg.Receive)
		}
	}
	tb.Byte('}')
}

func writeJSONAggregateAddPath(tb *textbuf.Buffer, p *ShowNeighborPeer) {
	tb.Byte('{')
	for i, zf := range p.ConfiguredFamilies {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Str(jsonString(exabgpFamilyName(zf))).Str(": ")
		cfg := p.ConfiguredAddPath[zf]
		if !cfg.Send && !cfg.Receive {
			tb.Str(jsonString(showValDisabled))
			continue
		}
		if !p.RemoteOpenReceived {
			tb.Str(showValNull)
			continue
		}
		tb.Str(jsonString(addPathModeLabel(p.NegotiatedAddPath[zf])))
	}
	tb.Byte('}')
}

func writeShowNeighborJSONMessages(tb *textbuf.Buffer, m ShowNeighborMessages) {
	tb.Str(`{"open": `).Uint(m.Open)
	tb.Str(`, "notification": `).Uint(m.Notification)
	tb.Str(`, "keepalive": `).Uint(m.Keepalive)
	tb.Str(`, "update": `).Uint(m.Update)
	tb.Str(`, "refresh": `).Uint(m.Refresh)
	tb.Str(`, "total": `).Uint(m.Total).Byte('}')
}

func writeJSONBool(tb *textbuf.Buffer, v bool) {
	if v {
		tb.Str(showValTrue)
		return
	}
	tb.Str(showValFalse)
}

func writeJSONOptionalAddr(tb *textbuf.Buffer, addr netip.Addr) {
	if addr.IsValid() {
		tb.Str(jsonString(addr.String()))
		return
	}
	tb.Str(showValNull)
}

func writeJSONOptionalUint32(tb *textbuf.Buffer, present bool, val uint32) {
	if present {
		tb.Uint32(val)
		return
	}
	tb.Str(showValNull)
}

// renderShowNeighborSummary renders ExaBGP 5.0.15 `show neighbor summary`:
// header plus one row per live runtime peer (including down peers, omitting
// configured-only rows).
func renderShowNeighborSummary(peers []ShowNeighborPeer) []byte {
	var tb textbuf.Buffer
	tb.Str(showSummaryHeader)

	for i := range peers {
		p := &peers[i]
		if !p.Live {
			continue
		}
		writeLeftPad(&tb, p.Address.String(), 15)
		tb.Byte(' ')
		asText := exabgpAutoWord
		if p.HasPeerAS {
			var asBuf textbuf.Buffer
			asText = asBuf.Uint32(p.PeerAS).String()
		}
		writeLeftPad(&tb, asText, 7)
		tb.Byte(' ')
		durText := showStateDown
		if p.UptimeSeconds > 0 {
			durText = formatShowNeighborDuration(p.UptimeSeconds)
		}
		writeRightPad(&tb, durText, 9)
		tb.Byte(' ')
		writeLeftPad(&tb, strings.ToLower(p.FSM.String()), 12)
		tb.Byte(' ')
		var sentBuf, recvBuf textbuf.Buffer
		writeRightPad(&tb, sentBuf.Uint(p.MessagesSent.Update).String(), 10)
		tb.Byte(' ')
		writeRightPad(&tb, recvBuf.Uint(p.MessagesReceived.Update).String(), 10)
		tb.Byte('\n')
	}
	return tb.Bytes()
}

// formatShowNeighborDuration formats whole seconds using Python's
// datetime.timedelta notation (`H:MM:SS`, `1 day, H:MM:SS`, `N days, H:MM:SS`).
func formatShowNeighborDuration(seconds int64) string {
	if seconds < 0 {
		seconds = 0
	}
	var tb textbuf.Buffer
	days := seconds / 86400
	rem := seconds % 86400
	hours := rem / 3600
	rem %= 3600
	mins := rem / 60
	secs := rem % 60
	if days == 1 {
		tb.Str("1 day, ")
	} else if days > 1 {
		tb.Int(days).Str(" days, ")
	}
	tb.Int(hours).Byte(':')
	writeTwoDigit(&tb, mins)
	tb.Byte(':')
	writeTwoDigit(&tb, secs)
	return tb.String()
}

func writeTwoDigit(tb *textbuf.Buffer, n int64) {
	if n < 10 {
		tb.Byte('0')
	}
	tb.Int(n)
}

func writeLeftPad(tb *textbuf.Buffer, s string, width int) {
	tb.Str(s)
	for range width - len(s) {
		tb.Byte(' ')
	}
}

func writeRightPad(tb *textbuf.Buffer, s string, width int) {
	for range width - len(s) {
		tb.Byte(' ')
	}
	tb.Str(s)
}

// renderShowNeighborExtensive renders ExaBGP 5.0.15 `show neighbor extensive`
// for each live runtime peer in exact section and field order.
func renderShowNeighborExtensive(peers []ShowNeighborPeer) []byte {
	var tb textbuf.Buffer
	for i := range peers {
		p := &peers[i]
		if !p.Live {
			continue
		}
		writeExtensivePeer(&tb, p)
	}
	return tb.Bytes()
}

func writeExtensivePeer(tb *textbuf.Buffer, p *ShowNeighborPeer) {
	_, duration := showNeighborDurationSeconds(p)
	caps := summarizeShowNeighborCaps(p)

	localAddr := exabgpAutoWord
	if addr := p.effectiveLocalAddress(); addr.IsValid() {
		localAddr = addr.String()
	}
	localAS := exabgpAutoWord
	if p.HasLocalAS {
		var buf textbuf.Buffer
		localAS = buf.Uint32(p.LocalAS).String()
	}
	peerAS := exabgpAutoWord
	if p.HasPeerAS {
		var buf textbuf.Buffer
		peerAS = buf.Uint32(p.PeerAS).String()
	}
	localID := showValNone
	if p.RouterID.IsValid() {
		localID = p.RouterID.String()
	}
	remoteID := showValUnknown
	if p.RemoteOpenReceived {
		if p.RemoteRouterID.IsValid() {
			remoteID = p.RemoteRouterID.String()
		} else {
			remoteID = showValNone
		}
	}
	var localHoldBuf textbuf.Buffer
	localHold := localHoldBuf.Int(int64(p.LocalHoldTime)).String()
	remoteHold := showValUnknown
	if p.RemoteOpenReceived {
		if p.HasRemoteHoldTime {
			var buf textbuf.Buffer
			remoteHold = buf.Int(int64(p.RemoteHoldTime)).String()
		}
	}

	tb.Str("Neighbor ").Addr(p.Address).Str("\n\n")
	tb.Str("    Session                         Local\n")
	writeExtRow1(tb, zeKeywordLocalAddress, localAddr)
	writeExtRow1(tb, "state", p.FSM.String())
	writeExtRow1(tb, "duration", formatShowNeighborDuration(duration))
	tb.Byte('\n')

	tb.Str("    Setup                           Local          Remote\n")
	writeExtRow2(tb, "AS", localAS, peerAS)
	writeExtRow2(tb, "ID", localID, remoteID)
	writeExtRow2(tb, "Hold-time", localHold, remoteHold)
	tb.Byte('\n')

	tb.Str("    Capability                      Local          Remote\n")
	writeExtRow2(tb, "AS4", extBoolLabel(caps.localAS4), extRemoteBoolLabel(p.RemoteOpenReceived, caps.remoteAS4))
	writeExtRow2(tb, "Route Refresh", extBoolLabel(caps.localRR), extRemoteBoolLabel(p.RemoteOpenReceived, caps.remoteRR))
	writeExtRow2(tb, "Multi Session", showValDisabled, extRemoteBoolLabel(p.RemoteOpenReceived, false))
	writeExtRow2(tb, "Operational", showValDisabled, extRemoteBoolLabel(p.RemoteOpenReceived, false))
	writeExtRow2(tb, "ADD-PATH", addPathModeLabel(caps.localAddPath), extRemoteAddPathLabel(p.RemoteOpenReceived, caps.remoteAddPath))
	writeExtRow2(tb, "Extended Message", extBoolLabel(caps.localExtMsg), extRemoteBoolLabel(p.RemoteOpenReceived, caps.remoteExtMsg))
	writeExtRow2(tb, "Graceful Restart", extGRLabel(caps.localGR, caps.localGRTime), extRemoteGRLabel(p.RemoteOpenReceived, caps.remoteGR, caps.remoteGRTime))
	tb.Byte('\n')

	tb.Str("    Families                        Local          Remote        Add-Path\n")
	for _, zf := range p.ConfiguredFamilies {
		remoteFam := showValUnknown
		if p.RemoteOpenReceived {
			remoteFam = extBoolLabel(peerCommonFamily(p, zf))
		}
		apLabel := showValDisabled
		cfg := p.ConfiguredAddPath[zf]
		if cfg.Send || cfg.Receive {
			if p.RemoteOpenReceived {
				apLabel = addPathModeLabel(p.NegotiatedAddPath[zf])
			} else {
				apLabel = showValUnknown
			}
		}
		writeExtRow3(tb, exabgpFamilyName(zf), showValEnabled, remoteFam, apLabel)
	}
	tb.Byte('\n')

	tb.Str("    Message Statistic                Sent        Received\n")
	writeExtMsgRow(tb, "open", p.MessagesSent.Open, p.MessagesReceived.Open)
	writeExtMsgRow(tb, "notification", p.MessagesSent.Notification, p.MessagesReceived.Notification)
	writeExtMsgRow(tb, "keepalive", p.MessagesSent.Keepalive, p.MessagesReceived.Keepalive)
	writeExtMsgRow(tb, "update", p.MessagesSent.Update, p.MessagesReceived.Update)
	writeExtMsgRow(tb, "refresh", p.MessagesSent.Refresh, p.MessagesReceived.Refresh)
	writeExtMsgRow(tb, "total", p.MessagesSent.Total, p.MessagesReceived.Total)
	tb.Byte('\n')
}

func writeExtRow1(tb *textbuf.Buffer, label, v1 string) {
	tb.Str("    ")
	writeLeftPad(tb, label, 20)
	tb.Byte(' ')
	writeRightPad(tb, v1, 16)
	tb.Byte('\n')
}

func writeExtRow2(tb *textbuf.Buffer, label, v1, v2 string) {
	tb.Str("    ")
	writeLeftPad(tb, label, 20)
	tb.Byte(' ')
	writeRightPad(tb, v1, 16)
	tb.Byte(' ')
	writeRightPad(tb, v2, 15)
	tb.Byte('\n')
}

func writeExtRow3(tb *textbuf.Buffer, label, v1, v2, v3 string) {
	tb.Str("    ")
	writeLeftPad(tb, label, 20)
	tb.Byte(' ')
	writeRightPad(tb, v1, 16)
	tb.Byte(' ')
	writeRightPad(tb, v2, 15)
	tb.Byte(' ')
	writeRightPad(tb, v3, 15)
	tb.Byte('\n')
}

func writeExtMsgRow(tb *textbuf.Buffer, label string, sent, recv uint64) {
	var sentBuf, recvBuf textbuf.Buffer
	writeExtRow2(tb, label, sentBuf.Uint(sent).String(), recvBuf.Uint(recv).String())
}

func extBoolLabel(v bool) string {
	if v {
		return showValEnabled
	}
	return showValDisabled
}

func extRemoteBoolLabel(remoteOpen, v bool) string {
	if !remoteOpen {
		return showValUnknown
	}
	return extBoolLabel(v)
}

func extRemoteAddPathLabel(remoteOpen bool, d ShowNeighborAddPathDirs) string {
	if !remoteOpen {
		return showValUnknown
	}
	return addPathModeLabel(d)
}

func extGRLabel(enabled bool, restartTime uint16) string {
	if !enabled {
		return showValDisabled
	}
	if restartTime > 0 {
		var buf textbuf.Buffer
		return buf.Uint32(uint32(restartTime)).String()
	}
	return showValEnabled
}

func extRemoteGRLabel(remoteOpen, enabled bool, restartTime uint16) string {
	if !remoteOpen {
		return showValUnknown
	}
	return extGRLabel(enabled, restartTime)
}

// renderShowNeighborConfiguration renders an allowlisted ExaBGP 5.0.15
// neighbor block for each selected configured peer (both live and
// configured-only). Authentication keys and other scripts' API configuration
// are never included.
func renderShowNeighborConfiguration(peers []ShowNeighborPeer) []byte {
	var tb textbuf.Buffer
	for i := range peers {
		writeConfigurationPeer(&tb, &peers[i])
	}
	return tb.Bytes()
}

func writeConfigurationPeer(tb *textbuf.Buffer, p *ShowNeighborPeer) {
	caps := summarizeShowNeighborCaps(p)
	tb.Str("neighbor ").Addr(p.Address).Str(" {\n")
	if p.RouterID.IsValid() {
		tb.Str("    router-id ").Addr(p.RouterID).Str(";\n")
	}
	if p.ConfiguredLocalAddress.IsValid() {
		tb.Str("    local-address ").Addr(p.ConfiguredLocalAddress).Str(";\n")
	} else {
		tb.Str("    local-address ").Str(exabgpAutoWord).Str(";\n")
	}
	if p.HasLocalAS {
		tb.Str("    local-as ").Uint32(p.LocalAS).Str(";\n")
	} else {
		tb.Str("    local-as ").Str(exabgpAutoWord).Str(";\n")
	}
	if p.HasPeerAS {
		tb.Str("    peer-as ").Uint32(p.PeerAS).Str(";\n")
	} else {
		tb.Str("    peer-as ").Str(exabgpAutoWord).Str(";\n")
	}
	if p.LocalHoldTime > 0 {
		tb.Str("    hold-time ").Int(int64(p.LocalHoldTime)).Str(";\n")
	}
	if p.Passive {
		tb.Str("    passive true;\n")
	}
	if p.TTL > 0 {
		tb.Str("    outgoing-ttl ").Int(int64(p.TTL)).Str(";\n")
	}
	if p.GTSMMinTTL > 0 {
		tb.Str("    incoming-ttl ").Int(int64(p.GTSMMinTTL)).Str(";\n")
	}

	tb.Str("    capability {\n")
	tb.Str("        asn4 ").Str(configEnableWord(caps.localAS4)).Str(";\n")
	tb.Str("        route-refresh ").Str(configEnableWord(caps.localRR)).Str(";\n")
	tb.Str("        extended-message ").Str(configEnableWord(caps.localExtMsg)).Str(";\n")
	if caps.localGR {
		if caps.localGRTime > 0 {
			tb.Str("        graceful-restart ").Uint32(uint32(caps.localGRTime)).Str(";\n")
		} else {
			tb.Str("        graceful-restart ").Str(showConfigEnable).Str(";\n")
		}
	} else {
		tb.Str("        graceful-restart ").Str(showConfigDisable).Str(";\n")
	}
	if caps.localAddPath.Send || caps.localAddPath.Receive {
		tb.Str("        add-path ").Str(addPathModeLabel(caps.localAddPath)).Str(";\n")
	} else {
		tb.Str("        add-path ").Str(showConfigDisable).Str(";\n")
	}
	tb.Str("    }\n")

	if len(p.ConfiguredFamilies) > 0 {
		tb.Str("    family {\n")
		for _, zf := range p.ConfiguredFamilies {
			tb.Str("        ").Str(exabgpFamilyName(zf)).Str(";\n")
		}
		tb.Str("    }\n")
	}
	tb.Str("}\n")
}

func configEnableWord(enabled bool) string {
	if enabled {
		return showConfigEnable
	}
	return showConfigDisable
}
