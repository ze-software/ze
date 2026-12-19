// Design: docs/architecture/core-design.md — BGP capability negotiation
// Overview: session.go — BGP session struct and lifecycle
// Related: negotiated.go — NegotiatedCapabilities produced by negotiation
// Related: dynamic_peer_as.go — openingSettings, the settings snapshot prepareOpen takes

package reactor

import (
	"encoding/binary"
	"fmt"
	"net"
	"slices"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/family"
)

// capabilityCodeLLGR is the Long-Lived Graceful Restart Capability code. The
// capability package names no constant for it, because no core decoder exists:
// the GR plugin emits and reads its value. RFC 9494 Section 8: "IANA has
// assigned a value of 71 from the "Capability Codes" registry".
const capabilityCodeLLGR capability.Code = 71

// retainAdvertisedLLGR records whether our own OPEN carried the LLGR
// Capability. negotiateWith calls it, on the receive goroutine, so the ingress
// step is told before this session's first UPDATE is read; a session whose OPEN
// did not carry it forgets the previous session's answer.
//
// RFC 9494 Section 4.3: "A BGP speaker that has advertised the Long-Lived
// Graceful Restart Capability to a neighbor MUST perform the following upon
// receiving a route from that neighbor with the LLGR_STALE community".
func (s *Session) retainAdvertisedLLGR(localCaps []capability.Capability) {
	advertised := false
	for _, cap := range localCaps {
		if cap.Code() == capabilityCodeLLGR {
			advertised = true
			break
		}
	}
	s.localLLGR.Store(advertised)
}

// advertisedLLGR reports whether the OPEN this session sent carried the LLGR
// Capability. Safe for concurrent use: localLLGR is an atomic, so it takes no
// lock. The relay rail calls it for a source session from a goroutine that is
// not that session's reader, while the reactor lock is held, so it MUST NOT take
// s.mu: a holder of s.mu can wait for the session's write path
// (connectionEstablished), and a stuck source would then stall the reactor.
func (s *Session) advertisedLLGR() bool {
	return s.localLLGR.Load()
}

// prepareNegotiation computes capabilities with this immutable proposal identity.
func (proposal *preparedOpen) prepareNegotiation(open *message.Open, localCaps, peerCaps []capability.Capability) *capability.Negotiated {
	// Negotiate. The peer's AS is resolved ONCE (preparedOpen.judgedPeerAS, session_open_proposal.go) and the
	// internal verdict comes from the one rule that owns it (isIBGPWith,
	// session_as_migration.go), because negotiation itself can read neither off the wire.
	//
	// RFC 6793 Section 4.1: "When a NEW BGP speaker processes an OPEN message from another
	// NEW BGP speaker, it MUST use the AS number encoded in the Capability Value field of
	// the "support for four-octet AS number capability" in lieu of the "My Autonomous
	// System" field of the OPEN message." capability.OpenPeerAS is where ze obeys it, and
	// judgedPeerAS reaches it for a peer with no configured AS.
	//
	// RFC 7705 Section 4.2 is the second reason: a renumbering speaker forms one iBGP
	// session under either of two configured ASNs, so the internal verdict is a question
	// about configuration rather than about the two numbers being equal.
	//
	// s.peerOpen.ASN4 used to be passed here as the peer's AS. UnpackOpen never populates
	// that field, so the identity carried PeerASN 0 on every established session, and every
	// reader of the encoding context's IsIBGP -- the commit rail's LOCAL_PREF and AS_PATH
	// decisions among them (rib/commit.go) -- took the eBGP arm for a genuine iBGP peer.
	peerAS := proposal.judgedPeerAS(open)
	return capability.Negotiate(localCaps, peerCaps, capability.PeerIdentity{
		LocalASN: proposal.settings.LocalAS,
		PeerASN:  peerAS,
		Internal: proposal.settings.isIBGPWith(peerAS),
	})
}

// negotiateWith publishes an already prepared OPEN pair. It shares the pure
// calculation and publication with ordinary and candidate OPEN admissions.
func (s *Session) negotiateWith(localCaps, peerCaps []capability.Capability) {
	s.mu.RLock()
	open, proposal := s.peerOpen, s.proposal
	s.mu.RUnlock()
	if proposal == nil {
		return
	}
	if open == nil {
		return
	}
	s.publishNegotiation(proposal, open, localCaps, proposal.prepareNegotiation(open, localCaps, peerCaps))
}

func (s *Session) publishNegotiation(proposal *preparedOpen, open *message.Open, localCaps []capability.Capability, negotiated *capability.Negotiated) {
	s.mu.Lock()
	s.peerOpen = open
	// Writers read ASN4 while holding writeMu, so publish the negotiated
	// pointer under that lock as well as mu. No writer needs mu in reverse.
	s.writeMu.Lock()
	s.negotiated = negotiated
	// Published for readers that hold neither lock, or writeMu alone
	// (Reactor.notifyOneMessage on the sent direction).
	s.negotiatedPeerAS.Store(negotiated.PeerASN)

	// RFC 9234 Section 4.1: Role is code(1), length(1), value(1); value 2
	// denotes the LOCAL RS-client. Retain our advertised role, not the peer's:
	// loose-mode sessions need the transparent-RS exception without negotiation.
	s.localRSClient = false
	for _, cap := range localCaps {
		if cap.Code() != capability.CodeRole || cap.Len() != 3 {
			continue
		}
		var role [3]byte
		cap.WriteTo(role[:], 0)
		s.localRSClient = role[2] == 2
		break
	}

	// RFC 9494 Section 4.3
	s.retainAdvertisedLLGR(localCaps)

	// RFC 7313 Section 4 binds the BoRR sender to its own GR support, unlike
	// the receiver rule, which binds receipt of the remote GR capability.
	s.localGR = false
	for _, cap := range localCaps {
		if cap.Code() == capability.CodeGracefulRestart {
			s.localGR = true
			break
		}
	}

	s.initPathsLimit(s.negotiated.Encoding)
	s.initPathsLimitRecv(s.negotiated.Encoding)
	// RFC 8654 Section 4: "A BGP speaker MAY send BGP Extended Messages to a
	// peer only if the BGP Extended Message Capability was received from that peer."
	s.writeBuf.Resize(s.negotiated.ExtendedMessageSend)
	s.writeMu.Unlock()

	// RFC 8654 Section 6: "For all messages except for OPEN and KEEPALIVE
	// messages, if the receiver has advertised the BGP Extended Message
	// Capability, this document raises that limit to 65,535."
	s.extendedMessage = s.negotiated.ExtendedMessageRecv

	// RFC 4724 Section 4.2: a session without Graceful Restart removes the
	// stale routes at once, so the held generations that mirror them go too.
	s.negotiationEpoch.begin(s, s.negotiated.GracefulRestart != nil)

	// RFC 4271 Section 4.2: "A BGP speaker MUST calculate the value of the
	// Hold Timer by using the smaller of its configured Hold Time and the
	// Hold Time received in the OPEN message. The Hold Time MUST be either
	// zero or at least three seconds."
	localHold := time.Duration(proposal.message.HoldTime) * time.Second
	peerHold := time.Duration(open.HoldTime) * time.Second

	var negotiatedHold time.Duration
	if localHold == 0 || peerHold == 0 {
		negotiatedHold = 0
	} else {
		negotiatedHold = min(peerHold, localHold)
		// RFC 4271 Section 4.2: Hold time value MUST be either zero or at least 3 seconds.
		if negotiatedHold > 0 && negotiatedHold < 3*time.Second {
			negotiatedHold = 3 * time.Second
		}
	}

	s.negotiated.HoldTime = uint16(negotiatedHold / time.Second) //nolint:gosec // Hold time max 65535s
	s.timers.SetHoldTime(negotiatedHold)

	// RFC 4271 Section 10: clamp keepalive when negotiated hold-time shrinks.
	// A configured keepalive >= negotiated hold-time would cause session flap.
	// The effective keepalive is: configured value if valid, otherwise hold/3.
	effectiveKeepalive := proposal.settings.KeepaliveTime
	if effectiveKeepalive == 0 || (negotiatedHold > 0 && effectiveKeepalive >= negotiatedHold) {
		effectiveKeepalive = negotiatedHold / 3
	}
	if ka := proposal.settings.KeepaliveTime; ka > 0 && negotiatedHold > 0 && ka >= negotiatedHold {
		s.timers.SetKeepaliveTime(effectiveKeepalive)
	}

	s.mu.Unlock()
	// Peer callbacks can take Peer.mu. Never retain Session.mu across one.
	if s.onNegotiated != nil {
		s.onNegotiated(uint32(negotiatedHold/time.Second), uint32(effectiveKeepalive/time.Second))
	}
}

// sendOpen sends an OPEN message.
//
// RFC 7607 Section 2: "A router MUST NOT initiate a connection claiming to be AS 0."
// The refusal sits here rather than in buildOpen because this is the one place an OPEN
// reaches a socket, and buildOpen is also called by the reload swap decision to compare
// two OPENs that are never sent (peer_settings_negotiation.go).
//
// The YANG type already refuses AS 0 at config load (zt:asn is range "1..4294967295" in
// internal/component/config/yang/modules/ze-types.yang), so an operator cannot reach this
// through configuration. It is the second half of the pair: a peering whose LocalAS
// arrived from anywhere else still cannot put AS 0 on the wire.
func (s *Session) sendOpen(conn net.Conn) error {
	if s.settings.LocalAS == 0 {
		return ErrLocalASZero
	}

	s.mu.RLock()
	proposal := s.proposal
	s.mu.RUnlock()
	if proposal == nil {
		if err := s.prepareOpen(); err != nil {
			return err
		}
		s.mu.RLock()
		proposal = s.proposal
		s.mu.RUnlock()
	}

	err := s.writeMessage(conn, proposal.message)
	if err == nil && s.onOpenSent != nil {
		s.onOpenSent()
	}
	return err
}

// prepareOpen builds the proposal once, before negotiation or transmission.
// The caller MUST serialize initial OPEN work with openMu.
func (s *Session) prepareOpen() error {
	s.proposalMu.Lock()
	defer s.proposalMu.Unlock()
	s.mu.RLock()
	prepared := s.proposal != nil
	s.mu.RUnlock()
	if prepared {
		return nil
	}
	settings := s.openSettingsSnapshot()
	plugins := s.pluginCapabilitySnapshot()
	// RFC 5492 Section 1
	open, err := s.buildOpenFromSnapshot(settings, settings.Capabilities, plugins)
	if err != nil {
		return err
	}
	s.mu.Lock()
	proposal := &preparedOpen{message: open, settings: settings, pluginDeclarations: plugins.declarations}
	s.proposal = proposal
	if transport := s.transport.Load(); transport != nil {
		transport.localAS.Store(open.ASN4)
	}
	s.mu.Unlock()
	if s.captureProposal != nil {
		s.captureProposal.publish(proposal)
	}
	return nil
}

// openSettingsSnapshot captures OPEN inputs under the owning Peer's lock.
// A standalone Session has no concurrent settings writer and copies directly.
// The caller MUST retain this value with the OPEN it constructs.
func (s *Session) openSettingsSnapshot() *PeerSettings {
	if s.settingsSnapshot != nil {
		return s.settingsSnapshot()
	}
	snapshot := *s.settings
	return &snapshot
}

// buildOpenFromSnapshot builds the OPEN message from the given settings,
// configured capability list and captured plugin offer.
//
// It is the ONE producer of ze's OPEN. sendOpen writes what it returns, and the
// reload swap decision calls it a second time with the settings a reload proposes
// to answer "would the OPEN come out the same?" (peer_settings_negotiation.go).
// A second builder would let the decision be taken against an OPEN ze never sends.
//
// settings and configCaps MUST come from one immutable settings snapshot. The
// reload probe supplies its proposed settings; prepareOpen takes the owning
// Peer's locked snapshot, including dynamically resolved AS and capabilities.
// RFC 5492 Section 1: "When a BGP speaker [RFC4271] that supports capabilities
// advertisement sends an OPEN message to its BGP peer, the message MAY include
// an Optional Parameter, called Capabilities."
func (s *Session) buildOpenFromSnapshot(settings *PeerSettings, configCaps []capability.Capability, plugins pluginCapabilitySnapshot) (*message.Open, error) {
	return buildOpenMessage(settings, configCaps, s.pluginFamiliesGetter, s.asMigrationFallback, plugins)
}

// ValidatePeerOpenSize verifies that settings's configured OPEN message fits
// within the RFC 8654 Section 6 4096-octet ceiling using the single OPEN
// producer (buildOpenMessage). Called by config validation, commit, and reload.
func ValidatePeerOpenSize(settings *PeerSettings) error {
	if settings == nil {
		return nil
	}
	_, err := buildOpenMessage(settings, settings.Capabilities, nil, nil, pluginCapabilitySnapshot{})
	return err
}

// buildOpenMessage is the single producer of Ze's OPEN message, shared by
// Session.buildOpenFromSnapshot, ValidatePeerOpenSize, and startup peer checks.
func buildOpenMessage(settings *PeerSettings, configCaps []capability.Capability, pluginFamilies func() []string, asMigrationFallback *atomic.Bool, plugins pluginCapabilitySnapshot) (*message.Open, error) {
	// Build capabilities in RFC-expected order:
	// 1. Multiprotocol (from config OR per-peer attached plugin decode families - not both)
	// 2. ASN4
	// 3. Other capabilities (extended-message, route-refresh, etc.)
	// 4. Plugin-declared capabilities
	caps := offeredMultiprotocol(configCaps, pluginFamilies)
	var otherCaps []capability.Capability
	for _, c := range configCaps {
		if c.Code() != capability.CodeMultiprotocol {
			otherCaps = append(otherCaps, c)
		}
	}

	// The AS this OPEN speaks under, resolved ONCE. The header field, the Four-octet AS
	// capability and the ASN4 field the encoder reads all take it from here, because two
	// resolutions is how a header saying one AS and a capability saying another get
	// written (openLocalAS, session_as_migration.go).
	openAS := openLocalAS(settings, asMigrationFallback)

	// Add ASN4 unless disabled in config.
	if !settings.DisableASN4 {
		caps = append(caps, &capability.ASN4{ASN: openAS})
	}

	// Add remaining capabilities.
	caps = append(caps, otherCaps...)

	// Add plugin-declared capabilities (e.g., hostname from RFC 9234 plugin),
	// deduplicating exact (code, value) TLVs already present in configured or
	// earlier plugin capabilities.
	caps = appendUniquePluginCapabilities(caps, plugins.capabilities)

	// draft-abraitis-idr-addpath-paths-limit-04 Section 3: multiple families
	// "MUST" be included "in a single instance of the PATHS-LIMIT capability."
	// Merge configuration and plugin declarations before any length is encoded.
	caps, err := coalescePathsLimit(caps)
	if err != nil {
		return nil, err
	}

	// RFC 7911 Section 4 / Q-E9: merge disjoint-family ADD-PATH capability
	// entries across configuration and plugin declarations into one canonical
	// sorted capability, refusing conflicting send/receive modes on the same
	// family rather than letting a later declaration overwrite an earlier one.
	caps, err = coalesceAddPath(caps)
	if err != nil {
		return nil, err
	}

	// Every capability rides in one type-2 parameter; the packer chooses the
	// framing from the whole field length.
	// RFC 9072 Section 2
	var params []capability.OptionalParam
	if len(caps) > 0 {
		params = []capability.OptionalParam{capability.CapabilitiesParam(caps)}
	}
	optParams, extendedParams, err := capability.PackOptionalParams(params)
	if err != nil {
		return nil, fmt.Errorf("build OPEN: %w", err)
	}

	// Determine AS to put in header (AS_TRANS if > 65535).
	//
	// RFC 6793 Section 3: a speaker whose AS does not fit two octets sends AS_TRANS here
	// and its real AS in the Four-octet AS capability. openAS is what both read, so a
	// four-octet RFC 7705 migration ASN narrows to AS_TRANS on exactly the same terms as a
	// four-octet local AS.
	myAS := uint16(openAS) //nolint:gosec // Truncation intended for AS_TRANS
	if openAS > 65535 {
		myAS = 23456 // AS_TRANS
	}

	open := &message.Open{
		Version:        4,
		MyAS:           myAS,
		HoldTime:       uint16(settings.ReceiveHoldTime / time.Second), //nolint:gosec // Hold time max 65535s
		BGPIdentifier:  settings.RouterID,
		ASN4:           openAS,
		OptionalParams: optParams,
		ExtendedParams: extendedParams,
	}

	// RFC 8654 Section 4: "Applications generating information that might be
	// encapsulated within BGP messages MUST limit the size of their payload to
	// take the maximum message size into account."
	// RFC 8654 Section 6: "This document changes the latter number to 65,535
	// for all messages except for OPEN and KEEPALIVE messages."
	if openLen := open.Len(nil); openLen > message.MaxMsgLen {
		return nil, newOpenTooLargeError(settings, openLen, caps)
	}

	return open, nil
}

// appendUniquePluginCapabilities appends pluginCaps to base, skipping any
// plugin capability whose encoded (code, value) TLV already appears in base or
// an earlier entry of pluginCaps. Distinct values sharing a capability code
// (such as multiple Multiprotocol families) are retained, and entries whose
// declared length falls outside RFC 5492 TLV bounds pass through so downstream
// length validation refuses them explicitly.
func appendUniquePluginCapabilities(base, pluginCaps []capability.Capability) []capability.Capability {
	if len(pluginCaps) == 0 {
		return base
	}
	seen := make(map[string]struct{}, len(base)+len(pluginCaps))
	var wire [257]byte
	for _, c := range base {
		if tlv, ok := encodeCapabilityTLV(c, &wire); ok {
			seen[string(tlv)] = struct{}{}
		}
	}
	for _, c := range pluginCaps {
		tlv, ok := encodeCapabilityTLV(c, &wire)
		if !ok {
			base = append(base, c)
			continue
		}
		if _, dup := seen[string(tlv)]; dup {
			continue
		}
		seen[string(tlv)] = struct{}{}
		base = append(base, c)
	}
	return base
}

// encodeCapabilityTLV writes c into wire when its declared length fits one
// RFC 5492 capability TLV (2..257 octets) and WriteTo matches that length.
func encodeCapabilityTLV(c capability.Capability, wire *[257]byte) ([]byte, bool) {
	size := c.Len()
	if size < 2 {
		return nil, false
	}
	if size > len(wire) {
		return nil, false
	}
	n := c.WriteTo(wire[:size], 0)
	if n != size {
		return nil, false
	}
	return wire[:n], true
}

// coalescePathsLimit compacts the builder-owned slice in place. Caller-owned
// capability objects remain unchanged, including their entry slices.
func coalescePathsLimit(caps []capability.Capability) ([]capability.Capability, error) {
	var merged *capability.PathsLimit
	var seen map[family.Family]bool
	count := 0
	for _, c := range caps {
		if c.Code() != capability.CodePathsLimit {
			caps[count] = c
			count++
			continue
		}

		var entries []capability.PathsLimitEntry
		if pl, ok := c.(*capability.PathsLimit); ok {
			entries = pl.Entries
		} else {
			// Plugins supply raw value bytes. Validate before WriteTo can narrow
			// the length to one octet; retain zero tuples for duplicate precedence.
			size := c.Len()
			if size < 2 || size > 257 || (size-2)%5 != 0 {
				return nil, fmt.Errorf("%w: PATHS-LIMIT value must contain at most 51 five-octet tuples", capability.ErrInvalidLength)
			}
			var wire [257]byte
			if c.WriteTo(wire[:], 0) != size {
				return nil, fmt.Errorf("%w: PATHS-LIMIT encoded size differs from declared size", capability.ErrInvalidLength)
			}
			entries = make([]capability.PathsLimitEntry, (size-2)/5)
			for i := range entries {
				off := 2 + i*5
				entries[i] = capability.PathsLimitEntry{
					AFI:   family.AFI(binary.BigEndian.Uint16(wire[off:])),
					SAFI:  family.SAFI(wire[off+2]),
					Limit: binary.BigEndian.Uint16(wire[off+3:]),
				}
			}
		}

		if merged == nil {
			merged = &capability.PathsLimit{}
			seen = make(map[family.Family]bool)
			caps[count] = merged
			count++
		}
		for _, entry := range entries {
			f := family.Family{AFI: entry.AFI, SAFI: entry.SAFI}
			// Section 3: "All others MUST be ignored." A first zero also wins.
			if seen[f] {
				continue
			}
			if len(merged.Entries) == 51 {
				return nil, fmt.Errorf("%w: PATHS-LIMIT exceeds 51 distinct AFI/SAFI tuples", capability.ErrInvalidLength)
			}
			seen[f] = true
			merged.Entries = append(merged.Entries, entry)
		}
	}
	return caps[:count], nil
}

// coalesceAddPath merges all ADD-PATH (code 69) capabilities in caps into one
// canonical sorted *capability.AddPath (Q-E9). Disjoint families merge cleanly;
// identical (AFI, SAFI, mode) entries deduplicate; conflicting modes for the
// same (AFI, SAFI) return an error rather than silently letting one win.
func coalesceAddPath(caps []capability.Capability) ([]capability.Capability, error) {
	var merged *capability.AddPath
	var modes map[family.Family]capability.AddPathMode
	count := 0
	for _, c := range caps {
		if c.Code() != capability.CodeAddPath {
			caps[count] = c
			count++
			continue
		}

		var entries []capability.AddPathFamily
		if ap, ok := c.(*capability.AddPath); ok {
			entries = ap.Families
		} else {
			size := c.Len()
			if size < 6 {
				return nil, fmt.Errorf("%w: ADD-PATH value must contain 1..63 four-octet tuples", capability.ErrInvalidLength)
			}
			if size > 257 {
				return nil, fmt.Errorf("%w: ADD-PATH value must contain 1..63 four-octet tuples", capability.ErrInvalidLength)
			}
			if (size-2)%4 != 0 {
				return nil, fmt.Errorf("%w: ADD-PATH value must contain 1..63 four-octet tuples", capability.ErrInvalidLength)
			}
			var wire [257]byte
			if c.WriteTo(wire[:], 0) != size {
				return nil, fmt.Errorf("%w: ADD-PATH encoded size differs from declared size", capability.ErrInvalidLength)
			}
			entries = make([]capability.AddPathFamily, (size-2)/4)
			for i := range entries {
				off := 2 + i*4
				entries[i] = capability.AddPathFamily{
					AFI:  family.AFI(binary.BigEndian.Uint16(wire[off:])),
					SAFI: family.SAFI(wire[off+2]),
					Mode: capability.AddPathMode(wire[off+3]),
				}
			}
		}

		if merged == nil {
			merged = &capability.AddPath{}
			modes = make(map[family.Family]capability.AddPathMode)
			caps[count] = merged
			count++
		}
		for _, entry := range entries {
			f := family.Family{AFI: entry.AFI, SAFI: entry.SAFI}
			if prev, exists := modes[f]; exists {
				if prev != entry.Mode {
					return nil, fmt.Errorf("capability conflict: ADD-PATH (code 69) for %s declares conflicting modes (%v vs %v)", f, prev, entry.Mode)
				}
				continue
			}
			if len(merged.Families) == 63 {
				return nil, fmt.Errorf("%w: ADD-PATH exceeds 63 distinct AFI/SAFI tuples", capability.ErrInvalidLength)
			}
			modes[f] = entry.Mode
			merged.Families = append(merged.Families, entry)
		}
	}
	if merged != nil && len(merged.Families) > 1 {
		slices.SortFunc(merged.Families, func(a, b capability.AddPathFamily) int {
			if a.AFI != b.AFI {
				if a.AFI < b.AFI {
					return -1
				}
				return 1
			}
			if a.SAFI < b.SAFI {
				return -1
			}
			if a.SAFI > b.SAFI {
				return 1
			}
			return 0
		})
	}
	return caps[:count], nil
}

// offeredMultiprotocol is the Multiprotocol capability list ze's OPEN offers a
// peer: the configured families when the config names any, and the decode
// families of plugins attached to this peer otherwise (Peer.getPluginFamilies).
// buildOpenMessage sends it, and reactorAPIAdapter.SelectedPeersCarry reads it
// to answer whether a selected peer is configured for a route's family, so the
// two cannot disagree.
//
// When neither a `family` block nor an attached decode plugin supplies a family,
// this returns an empty slice so capability.Negotiate applies RFC 4271 implicit
// ipv4/unicast without advertising unrelated loaded decode plugins (owner
// decision 2026-12-06, Choice 1 Option A).
func offeredMultiprotocol(configCaps []capability.Capability, pluginFamilies func() []string) []capability.Capability {
	var caps []capability.Capability
	for _, c := range configCaps {
		if c.Code() == capability.CodeMultiprotocol {
			caps = append(caps, c)
		}
	}
	if len(caps) > 0 || pluginFamilies == nil {
		return caps
	}
	seen := make(map[family.Family]bool)
	for _, famStr := range pluginFamilies() {
		fam, ok := family.LookupFamily(famStr)
		if !ok {
			continue // Invalid family string, skip
		}
		if seen[fam] {
			continue // Avoid duplicates from multiple plugins
		}
		caps = append(caps, &capability.Multiprotocol{AFI: fam.AFI, SAFI: fam.SAFI})
		seen[fam] = true
	}
	return caps
}
