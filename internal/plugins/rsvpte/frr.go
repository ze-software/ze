// Design: docs/architecture/rsvpte/mpls-rsvp-te-fast-reroute.md -- RSVP-TE Fast Reroute
// RFC: standards/rfc/short/rfc4090.md
// Related: wire.go -- base object codecs and the protection-flag constants
// Related: build.go -- composes FAST_REROUTE/SESSION_ATTRIBUTE into PATH
// Related: engine.go -- PLR arming, local repair, head-end re-optimization
//
// RFC 4090 Fast Reroute extensions: the FAST_REROUTE (class 205) and DETOUR
// (class 63) object codecs, the SESSION_ATTRIBUTE (class 207) codec that carries
// the protection-desired flags, and the PLR/Merge-Point local-protection logic.
// Facility backup (Section 3.2) is the primary mode; one-to-one detour backup
// (Section 3.1) is secondary. The protection-flag constants (FRRFlag*,
// SessAttr*, RROFlag*) live in wire.go next to the other wire constants.
package rsvpte

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"net/netip"
	"slices"
	"time"
)

// fastReroute is the FAST_REROUTE object (RFC 4090 Section 4.1). The head-end
// adds it to the PATH to request local protection; transit PLRs read its Flags
// (facility vs one-to-one) and Hop-limit. ze does not track resource affinities,
// so IncludeAny/ExcludeAny/IncludeAll are carried as zero.
type fastReroute struct {
	SetupPrio  uint8
	HoldPrio   uint8
	HopLimit   uint8
	Flags      uint8
	Bandwidth  float32
	IncludeAny uint32
	ExcludeAny uint32
	IncludeAll uint32
}

// frrBodyLen is the FAST_REROUTE body: Setup/Hold/Hop-limit/Flags (4) + Bandwidth
// (4) + Include-any/Exclude-any/Include-all (12). Object Length adds objHdrLen.
const frrBodyLen = 20

// encodeFastReroute writes a FAST_REROUTE object. Returns bytes written.
func encodeFastReroute(buf []byte, fr fastReroute) int {
	objLen := uint16(objHdrLen + frrBodyLen)
	encodeObjectHeader(buf, objectHeader{Length: objLen, ClassNum: ClassFastReroute, CType: CTypeFastReroute})
	buf[4] = fr.SetupPrio
	buf[5] = fr.HoldPrio
	buf[6] = fr.HopLimit
	buf[7] = fr.Flags
	binary.BigEndian.PutUint32(buf[8:12], math.Float32bits(fr.Bandwidth))
	binary.BigEndian.PutUint32(buf[12:16], fr.IncludeAny)
	binary.BigEndian.PutUint32(buf[16:20], fr.ExcludeAny)
	binary.BigEndian.PutUint32(buf[20:24], fr.IncludeAll)
	return int(objLen)
}

// decodeFastReroute reads a FAST_REROUTE object body (after the object header).
func decodeFastReroute(body []byte) (fastReroute, error) {
	if len(body) < frrBodyLen {
		return fastReroute{}, errShortObject
	}
	return fastReroute{
		SetupPrio:  body[0],
		HoldPrio:   body[1],
		HopLimit:   body[2],
		Flags:      body[3],
		Bandwidth:  math.Float32frombits(binary.BigEndian.Uint32(body[4:8])),
		IncludeAny: binary.BigEndian.Uint32(body[8:12]),
		ExcludeAny: binary.BigEndian.Uint32(body[12:16]),
		IncludeAll: binary.BigEndian.Uint32(body[16:20]),
	}, nil
}

// maxSessionName bounds the SESSION_ATTRIBUTE display name so a malicious or
// malformed object cannot grow the encode past the message buffer; it also keeps
// the name well inside a single subobject. RFC 3209 does not cap it.
const maxSessionName = 64

// maxSessionAttrLen covers C-Type 1's object header (4), affinity masks (12),
// priorities/flags/name length (4), and the padded one-octet name (256).
//
// RFC 3209 Section 4.7.1, byte offsets:
//
//	0..3   Length | Class-Num | C-Type
//	4..15  Exclude-any | Include-any | Include-all
//	16..19 Setup | Hold | Flags | Name Length
//	20..   Session Name, padded to a four-byte boundary
const maxSessionAttrLen = 276

// sessionAttribute is the SESSION_ATTRIBUTE object (RFC 3209 Section 4.7.2,
// C-Type 7 LSP_TUNNEL without resource affinities). The Flags byte carries the
// RFC 4090 Section 4.3 local/node/bandwidth protection-desired bits.
type sessionAttribute struct {
	SetupPrio uint8
	HoldPrio  uint8
	Flags     uint8
	Name      string
}

// encodeSessionAttr writes a SESSION_ATTRIBUTE object (C-Type 7). The Session
// Name is null-padded to a 4-byte boundary (RFC 3209 Section 4.7.2). Returns
// bytes written. copy(dst []byte, src string) does not allocate.
func encodeSessionAttr(buf []byte, sa sessionAttribute) int {
	name := sa.Name
	if len(name) > maxSessionName {
		name = name[:maxSessionName]
	}
	nameLen := len(name)
	padded := (nameLen + 3) &^ 3 // round up to a 4-byte boundary
	objLen := uint16(objHdrLen + 4 + padded)
	encodeObjectHeader(buf, objectHeader{Length: objLen, ClassNum: ClassSessionAttr, CType: CTypeSessionAttr})
	buf[4] = sa.SetupPrio
	buf[5] = sa.HoldPrio
	buf[6] = sa.Flags
	buf[7] = uint8(nameLen)
	for i := 8; i < 8+padded; i++ {
		buf[i] = 0
	}
	copy(buf[8:8+nameLen], name)
	return int(objLen)
}

// decodeSessionAttr reads a SESSION_ATTRIBUTE object body (after the header) for
// the given C-Type. C-Type 1 (LSP_TUNNEL_RA) prefixes the priorities with three
// 4-byte resource-affinity masks (Exclude-any / Include-any / Include-all, RFC
// 3209 Section 4.7.1) that ze does not use; C-Type 7 (LSP_TUNNEL) has no prefix.
// Without this the protection Flags byte would be misread for a C-Type 1 peer.
func decodeSessionAttr(body []byte, cType uint8) (sessionAttribute, error) {
	if len(body) > maxSessionAttrLen-objHdrLen {
		return sessionAttribute{}, errBadObjLen
	}
	off := 0
	if cType == CTypeSessionAttrRA {
		off = 12 // skip Exclude-any / Include-any / Include-all
	}
	if len(body) < off+4 {
		return sessionAttribute{}, errShortObject
	}
	sa := sessionAttribute{
		SetupPrio: body[off],
		HoldPrio:  body[off+1],
		Flags:     body[off+2],
	}
	nameLen := int(body[off+3])
	if nameLen > 0 {
		if off+4+nameLen > len(body) {
			return sessionAttribute{}, errShortObject
		}
		sa.Name = string(body[off+4 : off+4+nameLen])
	}
	return sa, nil
}

// protectionRequest holds the head-end's configured local-protection parameters
// for an LSP (RFC 4090). It drives the SESSION_ATTRIBUTE protection flags and the
// FAST_REROUTE object added to the PATH, and a transit PLR reconstructs it from a
// received PATH to learn what protection to arm. A nil pathStateBlock.Protection
// means no protection is requested.
type protectionRequest struct {
	Facility            bool  // facility backup (Section 3.2) vs one-to-one (Section 3.1)
	NodeProtection      bool  // request NNHOP (node) protection rather than NHOP (link)
	BandwidthProtection bool  // request a backup that guarantees the reserved bandwidth
	HopLimit            uint8 // bound on the backup path length
	Bandwidth           float32
	SetupPrio           uint8
	HoldPrio            uint8
	Name                string // tunnel name, carried in SESSION_ATTRIBUTE for display
	// Transit marks a request reconstructed from a received PATH. Received is the
	// FAST_REROUTE object exactly as it arrived, or nil when the head-end sent
	// none. RFC 4090 Section 4.1: the object "MUST only be inserted into the PATH
	// message by the head-end LER and MUST NOT be changed by downstream LSRs", so
	// a transit relays Received unchanged and never builds one of its own; only
	// the head-end (Transit false) builds the object from its configuration.
	Transit  bool
	Received *fastReroute
}

// sessionAttr builds the SESSION_ATTRIBUTE object carrying the protection-desired
// flags (RFC 4090 Section 4.3): always local-protection-desired, plus node and
// bandwidth protection when requested.
func (pr *protectionRequest) sessionAttr() sessionAttribute {
	// RFC 3209 Section 4.4.3 / RFC 4090 Section 6.4.2: request label recording so
	// the RESV RRO carries each hop's label. The PLR needs the merge point's label
	// to build the backup forwarding (the NNHOP label for node protection).
	// RFC 4090 Section 4.3: also advertise SE style so the head-end's
	// make-before-break re-optimization shares bandwidth on common links (the
	// reroute already reserves with the SE style).
	flags := SessAttrLocalProtection | SessAttrLabelRecording | SessAttrSEStyle
	if pr.NodeProtection {
		flags |= SessAttrNodeProtection
	}
	if pr.BandwidthProtection {
		flags |= SessAttrBandwidthProtection
	}
	return sessionAttribute{SetupPrio: pr.SetupPrio, HoldPrio: pr.HoldPrio, Flags: flags, Name: pr.Name}
}

// fastRerouteObject returns the FAST_REROUTE object a PATH built from this
// request carries, and false when it carries none. The head-end builds it from
// its configuration; a transit relays the received object unchanged, and relays
// none when the head-end sent none (RFC 4090 Section 4.1).
func (pr *protectionRequest) fastRerouteObject() (fastReroute, bool) {
	if !pr.Transit {
		return pr.fastReroute(), true
	}
	if pr.Received == nil {
		return fastReroute{}, false
	}
	return *pr.Received, true
}

// fastReroute builds the head-end's FAST_REROUTE object (RFC 4090 Section 4.1)
// requesting either facility or one-to-one backup.
func (pr *protectionRequest) fastReroute() fastReroute {
	flags := FRRFlagFacilityBackup
	if !pr.Facility {
		flags = FRRFlagOneToOneBackup
	}
	return fastReroute{
		SetupPrio: pr.SetupPrio,
		HoldPrio:  pr.HoldPrio,
		HopLimit:  pr.HopLimit,
		Flags:     flags,
		Bandwidth: pr.Bandwidth,
	}
}

// protectionFromPath reconstructs a protectionRequest from a received PATH so a
// transit node can learn what local protection the head-end wants. It returns nil
// when the PATH requests no protection (no FAST_REROUTE and no SESSION_ATTRIBUTE
// local-protection flag), so a non-protected LSP carries no protection state.
func protectionFromPath(msg *ParsedMessage) *protectionRequest {
	saProtect := msg.HasSessionAttr && msg.SessionAttr.Flags&SessAttrLocalProtection != 0
	if !msg.HasFastReroute && !saProtect {
		return nil
	}
	pr := &protectionRequest{Facility: true, Transit: true}
	if msg.HasFastReroute {
		received := msg.FastReroute
		pr.Received = &received
		pr.Facility = msg.FastReroute.Flags&FRRFlagFacilityBackup != 0 || msg.FastReroute.Flags&FRRFlagOneToOneBackup == 0
		pr.HopLimit = msg.FastReroute.HopLimit
		pr.Bandwidth = msg.FastReroute.Bandwidth
		pr.SetupPrio = msg.FastReroute.SetupPrio
		pr.HoldPrio = msg.FastReroute.HoldPrio
	}
	if msg.HasSessionAttr {
		pr.NodeProtection = msg.SessionAttr.Flags&SessAttrNodeProtection != 0
		pr.BandwidthProtection = msg.SessionAttr.Flags&SessAttrBandwidthProtection != 0
		pr.Name = msg.SessionAttr.Name
	}
	return pr
}

// bypassTunnelIDBase reserves the top 4096 tunnel-ids (0xF000-0xFFFF) for
// configured bypass LSPs so a bypass never shares an lspKey with a protected
// tunnel to the same destination (A-3: bypasses live in the same lspTable, keyed
// distinctly). parseConfig rejects a configured tunnel-id in this range.
const bypassTunnelIDBase uint16 = 0xF000

// Each bypass owns a distinct mark-selected forwarding table even when several
// bypasses merge at the same address. The MPLS owner guards this mark namespace.
func bypassTableID(key lspKey) uint32 {
	return 0x5a000000 | uint32(key.TunnelID)
}

// bypassNameHash derives a stable 12-bit id from the bypass name (FNV-1a). The
// bypass lspKey is keyed by this, not by the slice index, so a bypass keeps the
// same key across a config reload that reorders the bypass list (the index is not
// stable; the name is). Collisions within the 4096-slot space are detected at
// config time (parseConfig).
func bypassNameHash(name string) uint16 {
	const offset, prime = uint32(2166136261), uint32(16777619)
	h := offset
	for i := range len(name) {
		h = (h ^ uint32(name[i])) * prime
	}
	return uint16(h) & 0x0FFF
}

// bypassKey is the lspKey a configured bypass signals under: this PLR as the
// sender, the bypass merge point as the tunnel endpoint, and a reserved tunnel-id
// derived (stably) from the bypass name.
func bypassKey(bc bypassConfig, routerID netip.Addr) lspKey {
	return lspKey{
		TunnelEndpoint: bc.MergePoint,
		TunnelID:       bypassTunnelIDBase | bypassNameHash(bc.Name),
		ExtTunnelID:    addrToUint32(routerID),
		SenderAddr:     routerID,
		LSPID:          1,
	}
}

// selectBypass finds the configured bypass that protects the protected LSP's
// downstream resource: its merge point is the NHOP for link protection, or the
// NNHOP for node protection (RFC 4090 Section 3.2). rem is the remaining ERO at
// this transit node (rem[0] is the NHOP, rem[1] the NNHOP). It returns the bypass
// LSP key and true on a match.
func (e *engine) selectBypass(rem []eroHop, pr *protectionRequest) (lspKey, bool) {
	if len(rem) == 0 {
		return lspKey{}, false
	}
	mp := rem[0].Address.Addr() // NHOP (link protection)
	if pr.NodeProtection {
		if len(rem) < 2 {
			return lspKey{}, false // no NNHOP in the ERO: cannot node-protect here
		}
		mp = rem[1].Address.Addr() // NNHOP (node protection)
	}
	cfg := e.cfg() // single consistent snapshot (a reload mid-scan must not mix configs)
	for _, bc := range cfg.Bypasses {
		if bc.MergePoint != mp {
			continue
		}
		// Node protection needs a bypass that merges at the NNHOP; a link-only
		// bypass (merging at the NHOP) does not protect against the node failing.
		if pr.NodeProtection && !bc.NodeProtection {
			continue
		}
		return bypassKey(bc, cfg.RouterID), true
	}
	return lspKey{}, false
}

// rroProtectionFlags computes the RFC 4090 RRO subobject flags a PLR records for
// a protected transit LSP: protection-available once a bypass is armed,
// protection-in-use once local repair has switched traffic onto it, plus the
// node protection bit when the armed bypass protects the next node (selectBypass
// arms a node-protecting bypass only for a node-protection request, so the
// request bit is the armed bypass's capability). The bandwidth protection bit
// stays clear: a bypass reserves no bandwidth of its own (setupBypass), so it
// never guarantees the protected LSP's bandwidth, and RFC 4090 Section 4.4 says
// "If the requested bandwidth is not guaranteed, the PLR MUST NOT set this
// flag". Callers hold lsp.mu, and MUST call it only once bypassEstablished
// has answered true for lsp.Bypass: an armed bypass is a configuration match,
// and RFC 4090 Section 6 says "Until a PLR has a backup path available, the
// PLR MUST clear the relevant four flags in the corresponding RRO IPv4 or IPv6
// sub-object", so the flags follow the bypass LSP's state, not the match.
func rroProtectionFlags(lsp *LSP) uint8 {
	if lsp.Bypass == nil {
		return 0
	}
	if lsp.Role != RoleIngress && lsp.InLabel == 0 || lsp.BackupLabel == 0 {
		return 0
	}
	flags := RROFlagProtectionAvailable
	if lsp.ProtectionInUse {
		flags |= RROFlagProtectionInUse
	}
	if lsp.PSB != nil && lsp.PSB.Protection != nil && lsp.PSB.Protection.NodeProtection {
		flags |= RROFlagNodeProtection
	}
	return flags
}

// bypassEstablished reports whether the armed bypass has forwarding state:
// the LSP is Up with an outgoing label and next hop. It answers false for no
// bypass, a removed bypass, or one without usable forwarding state.
// RFC 4090 Section 6: "If no established
// one-to-one backup LSP or bypass tunnel exists, or if the one-to-one LSP and
// the bypass tunnel is in 'DOWN' state, the PLR MUST clear the 'local
// protection available' flag in its IPv4 (or IPv6) address sub-object of the
// RRO". Callers MUST NOT hold the protected LSP's mu: the bypass LSP's state is
// read under the bypass's own mu, and the two LSPs share no lock order.
func (e *engine) bypassEstablished(key *lspKey) bool {
	if key == nil {
		return false
	}
	bypass, ok := e.table.Get(*key)
	if !ok {
		return false
	}
	bypass.mu.Lock()
	defer bypass.mu.Unlock()
	return bypass.State == LSPStateUp && bypass.OutLabel != 0 && bypass.NextHop.IsValid()
}

// tryLocalRepair performs RFC 4090 facility-backup local repair for a protected
// LSP whose downstream link failed: it redirects transit traffic with a
// two-label swap, or ingress traffic with a two-label push. The bypass label
// is outermost, above the merge point's protected label, and the LSP marks
// protection in use. It returns true when the LSP is now protected and MUST be
// retained (the caller skips teardown), and false when no usable bypass is
// available (the caller falls back to the base tear-down behavior). Idempotent:
// a repeated link-down event for an already-repaired LSP keeps the repair.
func (e *engine) tryLocalRepair(lsp *LSP, key lspKey) bool {
	var (
		bypass                         *lspKey
		inLabel, protectedOut, pathMTU uint32
		role                           lspRole
		already                        bool
		sender                         netip.Addr
	)
	lsp.locked(func() {
		bypass = lsp.Bypass
		inLabel = lsp.InLabel
		role = lsp.Role
		// The inner label the PLR pushes under the bypass is the merge point's label
		// for the protected LSP: the NHOP's advertised label for link protection, or
		// the NNHOP's recorded label for node protection (RFC 4090 Section 6.4.2).
		// handleResvTransit resolves it into BackupLabel; 0 means "unresolved" (node
		// protection whose NNHOP label was never recorded), which must NOT be repaired
		// even if a PATH refresh re-armed the bypass.
		protectedOut = lsp.BackupLabel
		already = lsp.ProtectionInUse
		sender = e.repairSender(lsp.Key.SenderAddr)
		if lsp.RSB != nil {
			pathMTU = lsp.RSB.PathMTU
		}
	})
	if already {
		return true
	}
	// No bypass armed, no forwarding state yet (a transit LSP still in PathReceived
	// with no swap entry), or no resolved merge-point label: nothing to safely
	// redirect, so fall back to the base tear-down rather than claim a repair the
	// data plane never made or would deliver to the wrong label.
	if bypass == nil || role != RoleIngress && inLabel == 0 || protectedOut == 0 || !sender.IsValid() {
		return false
	}

	// The bypass must be up with a known out-label and next hop to carry traffic.
	bl, ok := e.table.Get(*bypass)
	if !ok {
		return false
	}
	bl.mu.Lock()
	bypassLabel := bl.OutLabel
	bypassNextHop := bl.NextHop
	bypassUp := bl.State == LSPStateUp
	if bl.RSB == nil {
		pathMTU = 0
	} else {
		pathMTU = min(pathMTU, bl.RSB.PathMTU)
	}
	bl.mu.Unlock()
	if !bypassUp || !bypassNextHop.IsValid() || bypassLabel == 0 {
		e.log.Warn("rsvp-te: bypass not ready, cannot locally repair", "lsp", key.String(), "bypass", bypass.String())
		return false
	}

	if e.fib == nil {
		return false
	}
	// RFC 4090 Section 3.2: push the bypass label on top of the swapped protected
	// label and forward over the bypass next hop. labels[0] is the outermost label
	// (the bypass label), so the merge point pops it and continues the protected
	// LSP. The kernel AF_MPLS swap accepts this multi-label stack directly. An
	// Implicit NULL bypass or inner label is left out of the stack (imposedLabels).
	if e.fib != nil {
		var err error
		if role == RoleIngress {
			err = e.fib.programPush(netip.PrefixFrom(key.TunnelEndpoint, key.TunnelEndpoint.BitLen()), imposedLabels(bypassLabel, protectedOut), bypassNextHop, 0, pathMTU, uint32(key.TunnelID))
		} else {
			err = e.programBackupStack(inLabel, imposedLabels(bypassLabel, protectedOut), bypassNextHop, pathMTU)
		}
		if err != nil {
			e.log.Error("rsvp-te: local repair FIB program failed", "lsp", key.String(), "error", err)
			return false
		}
	}

	lsp.mu.Lock()
	lsp.ProtectionInUse = true
	lsp.RepairSender = sender
	lsp.mu.Unlock()
	// RFC 4090 Section 6.4.3 moves control traffic as well as data traffic.
	// The bypass's ingress host route imposes its label on packets to the MP.
	if err := e.sendPath(lsp); err != nil {
		e.log.Warn("rsvp-te: protected PATH through bypass failed", "lsp", key.String(), "error", err)
	}
	if err := e.sendResv(lsp); err != nil {
		e.log.Warn("rsvp-te: local-repair RESV refresh failed", "lsp", key.String(), "error", err)
	}
	if m := rsvpteMetricsPtr.Load(); m != nil {
		m.localRepairs.Inc()
	}
	e.log.Info("rsvp-te: local repair onto bypass", "lsp", key.String(), "bypass", bypass.String(),
		"in-label", inLabel, "bypass-label", bypassLabel, "protected-label", protectedOut, "next-hop", bypassNextHop)
	return true
}

// reoptimizeOnNotify handles a Notify ("Tunnel locally repaired", RFC 4090
// Section 6.5) at the head-end: it starts a make-before-break reroute of the
// ingress LSP onto a fresh path (its configured ERO), which tears the old,
// locally-repaired LSP once the replacement is up. It only acts on an ingress
// LSP this node head-ends, and skips if a replacement is already in flight so
// repeated Notifies do not spawn a storm of replacements.
func (e *engine) reoptimizeOnNotify(key lspKey) {
	lsp, ok := e.table.Get(key)
	if !ok {
		return
	}
	lsp.mu.Lock()
	isIngress := lsp.Role == RoleIngress
	var ero []eroHop
	if lsp.PSB != nil {
		ero = lsp.PSB.ERO
	}
	lsp.mu.Unlock()
	if !isIngress {
		return
	}
	for _, replacement := range e.table.All() {
		replacement.mu.Lock()
		inFlight := replacement.Replaces != nil && *replacement.Replaces == key
		replacement.mu.Unlock()
		if inFlight {
			return
		}
	}
	if _, started := e.reroute(key, ero); started {
		e.log.Info("rsvp-te: head-end re-optimizing after local-repair Notify", "lsp", key.String())
	}
}

// clearBypassReferences withdraws repairs that depended on a departing bypass.
// A protected PSB survives so a subsequent PATH/RESV can re-establish forwarding,
// but no stale reservation or repair stack remains advertised as usable.
func (e *engine) clearBypassReferences(bypass lspKey) {
	for _, lsp := range e.table.All() {
		var (
			protected, repaired bool
			route               PathRoute
			raw                 []byte
			key                 lspKey
			role                lspRole
			label               uint32
		)
		lsp.locked(func() {
			if lsp.Bypass == nil {
				return
			}
			if *lsp.Bypass != bypass {
				return
			}
			protected = true
			repaired = lsp.ProtectionInUse
			if repaired {
				route, raw = e.pathTearLocked(lsp)
			}
			key, role, label = lsp.Key, lsp.Role, lsp.InLabel
			lsp.Bypass = nil
			lsp.ProtectionInUse = false
			lsp.RepairSender = netip.Addr{}
			lsp.RepairPathMTU = 0
			if repaired {
				lsp.RSB = nil
				lsp.BackupLabel = 0
				lsp.OutLabel = 0
				if role == RoleIngress {
					lsp.setState(LSPStatePathSent)
				} else {
					lsp.setState(LSPStatePathReceived)
				}
			}
		})
		if !protected {
			continue
		}
		if !repaired {
			continue
		}
		if len(raw) > 0 {
			if err := e.transport.SendPath(route, raw); err != nil {
				e.log.Warn("rsvp-te: retiring backup sender failed", "lsp", key.String(), "error", err)
			}
		}
		if e.fib != nil {
			var err error
			if role == RoleIngress {
				err = e.fib.removePush(netip.PrefixFrom(key.TunnelEndpoint, key.TunnelEndpoint.BitLen()), 0, uint32(key.TunnelID))
			} else if label != 0 {
				err = e.fib.removeSwap(label)
			}
			if err != nil {
				e.log.Warn("rsvp-te: retiring backup forwarding failed", "lsp", key.String(), "error", err)
			}
		}
		emitLSPDown(e.log, lsp, e.table.Len())
	}
}

// updateFRRGauges recomputes the protected/bypass LSP gauges from the table.
// Called from the refresh loop and after a tunnel reconcile.
func updateFRRGauges(lspTable *lspTable) {
	m := rsvpteMetricsPtr.Load()
	if m == nil {
		return
	}
	var protected, bypass int
	for _, lsp := range lspTable.All() {
		lsp.mu.Lock()
		switch {
		case lsp.IsBypass:
			bypass++
		case lsp.Bypass != nil:
			protected++
		}
		lsp.mu.Unlock()
	}
	m.protectedLSPs.Set(float64(protected))
	m.bypassLSPs.Set(float64(bypass))
}

// backupPath constructs the sender-template-specific PATH carried inside an
// established bypass. The original PSB is not mutated: upstream refreshes and
// RESVs still name the protected sender.
func backupPath(psb *pathStateBlock, mp, plr, sender netip.Addr, period time.Duration, bypassMTU uint32) (*pathStateBlock, error) {
	index := slices.IndexFunc(psb.ERO, func(h eroHop) bool { return h.Address.Contains(mp) })
	if index < 0 {
		return nil, fmt.Errorf("rsvp-te: merge point %s absent from protected ERO", mp)
	}
	backup := *psb
	// RFC 4090 Sections 6.4.3 and 6.4.4: "The PLR MUST generate an
	// EXPLICIT_ROUTE object toward the egress", removing nodes before the MP
	// and replacing its first subobject with the bypass destination.
	backup.ERO = slices.Clone(psb.ERO[index:])
	backup.ERO[0] = eroHop{Address: netip.PrefixFrom(mp, mp.BitLen())}
	backup.SenderTemplate.SenderAddr = sender
	backup.RefreshPeriod = period
	// Do not retain the failed primary link's minimum in the repaired PATH.
	// A transit starts from its received advertisement; a head-end starts a
	// fresh advertisement of the selected bypass's actual budget.
	backup.Adspec = nil
	if len(psb.ReceivedAdspec) > 0 {
		backup.Adspec = bytes.Clone(psb.ReceivedAdspec)
		if err := updateAdspec(backup.Adspec, bypassMTU); err != nil {
			return nil, err
		}
	} else if len(psb.Adspec) > 0 && bypassMTU != 0 {
		service := psb.SenderTSpec.Service
		if service == 0 || service == serviceGeneral {
			service = serviceControlledLoad
		}
		backup.Adspec = make([]byte, adspecSize)
		if encodeAdspec(backup.Adspec, bypassMTU, service) <= 0 {
			return nil, errIntserv
		}
	}
	backup.Protection = nil
	backup.SessionAttr = bytes.Clone(psb.SessionAttr)
	if len(backup.SessionAttr) == 0 && psb.Protection != nil {
		buf := make([]byte, maxSessionAttrLen)
		n := encodeSessionAttr(buf, psb.Protection.sessionAttr())
		backup.SessionAttr = buf[:n]
	}
	if len(backup.SessionAttr) > 0 {
		flags := 6
		if backup.SessionAttr[3] == CTypeSessionAttrRA {
			flags = 18
		}
		// Section 6.4.3 allows only these protection bits to change.
		backup.SessionAttr[flags] &^= SessAttrLocalProtection | SessAttrNodeProtection | SessAttrBandwidthProtection
	}
	backup.RRO = slices.Clone(psb.RRO)
	if len(backup.RRO) > 0 && backup.RRO[0].Address == plr {
		backup.RRO[0].Flags |= RROFlagProtectionAvailable | RROFlagProtectionInUse
	}
	return &backup, nil
}

func (e *engine) bypassPathMTU(key *lspKey) uint32 {
	if key == nil {
		return 0
	}
	bypass, ok := e.table.Get(*key)
	if !ok {
		return 0
	}
	bypass.mu.Lock()
	defer bypass.mu.Unlock()
	if bypass.State != LSPStateUp || bypass.RSB == nil {
		return 0
	}
	return bypass.RSB.PathMTU
}

// repairedPathSelection answers an upstream PATH refresh for an LSP this PLR
// holds under local repair with the downstream selection it accepted before the
// failure. RFC 4090 Section 6.4.3: "When the PLR detects a link or/and node
// failure condition, it has to reroute the data traffic onto the bypass tunnel
// and to start sending the control traffic for the protected LSP onto the
// bypass tunnel." The refresh is that control traffic. Resolving its ERO again
// asks routing that no longer holds the failed link, so a strict hop across it
// is refused as a Bad strict node, the PSB stops being refreshed, and the repair
// is withdrawn when it times out.
//
// Only a refresh naming the route already accepted qualifies: its ERO after the
// subobjects naming this node MUST equal the PSB's ReceivedERO, the same view of
// the PATH that was accepted. The resolved ERO is no key for this, because
// resolution may drop a hop or prepend the adjacent one. Any other ERO is a new
// route request and gets ordinary resolution.
func (e *engine) repairedPathSelection(msg *ParsedMessage) (pathSelection, bool) {
	// The ERO checks resolveReceivedPath makes before any routing still apply:
	// an empty ERO, or one whose first subobject is not this node, is refused
	// there and never counts as a refresh here.
	if msg.HasERO && len(msg.ERO) == 0 {
		return pathSelection{}, false
	}
	if msg.HasERO && !e.isLocalPrefix(msg.ERO[0].Address) {
		return pathSelection{}, false
	}
	lsp, ok := e.table.Get(keyFromMessage(msg))
	if !ok {
		return pathSelection{}, false
	}
	lsp.mu.Lock()
	defer lsp.mu.Unlock()
	if !lsp.ProtectionInUse {
		return pathSelection{}, false
	}
	if lsp.PSB == nil {
		return pathSelection{}, false
	}
	if !slices.Equal(lsp.PSB.ReceivedERO, e.remainingERO(msg.ERO)) {
		return pathSelection{}, false
	}
	return pathSelection{Route: lsp.PSB.Route, ERO: lsp.PSB.ERO}, true
}

// repairedLSP resolves the PLR's backup FILTER_SPEC back to its protected LSP.
// SESSION and LSP_ID stay unchanged; the backup sender is the PLR itself.
func (e *engine) repairedLSP(key lspKey, src netip.Addr) (*LSP, bool) {
	for _, lsp := range e.table.All() {
		var match bool
		lsp.locked(func() {
			match = sameTunnelLSP(lsp.Key, key) && lsp.ProtectionInUse &&
				lsp.RepairSender == key.SenderAddr && lsp.Bypass != nil && e.samePeer(lsp.Bypass.TunnelEndpoint, src)
		})
		if match {
			return lsp, true
		}
	}
	return nil, false
}

func sameTunnelLSP(a, b lspKey) bool {
	return a.TunnelEndpoint == b.TunnelEndpoint && a.TunnelID == b.TunnelID &&
		a.ExtTunnelID == b.ExtTunnelID && a.LSPID == b.LSPID
}

// refreshBackupForwarding updates the inner label learned from the MP without
// restoring the failed normal next hop. No pair of LSP locks is held together.
func (e *engine) refreshBackupForwarding(lsp *LSP, inner, pathMTU uint32) error {
	lsp.mu.Lock()
	key, in := lsp.Bypass, lsp.InLabel
	role, endpoint := lsp.Role, lsp.Key.TunnelEndpoint
	lsp.mu.Unlock()
	if key == nil || inner == 0 || e.fib == nil {
		return errForwardingUnavailable
	}
	bypass, ok := e.table.Get(*key)
	if !ok {
		return errForwardingUnavailable
	}
	bypass.mu.Lock()
	label, hop, state := bypass.OutLabel, bypass.NextHop, bypass.State
	if bypass.RSB == nil {
		pathMTU = 0
	} else {
		pathMTU = min(pathMTU, bypass.RSB.PathMTU)
	}
	bypass.mu.Unlock()
	if state != LSPStateUp || label == 0 || !hop.IsValid() {
		return errForwardingUnavailable
	}
	if role == RoleIngress {
		return e.fib.programPush(netip.PrefixFrom(endpoint, endpoint.BitLen()), imposedLabels(label, inner), hop, 0, pathMTU, uint32(lsp.Key.TunnelID))
	}
	return e.programBackupStack(in, imposedLabels(label, inner), hop, pathMTU)
}

// couldMergeBackupPath reports whether msg carries the shape of a facility-backup
// branch PATH that may merge into an existing protected LSP without allocating a
// new lspTable slot.
func couldMergeBackupPath(src netip.Addr, msg *ParsedMessage) bool {
	if msg.HasFastReroute {
		return false
	}
	if msg.HasSessionAttr {
		if msg.SessionAttr.Flags&SessAttrLocalProtection != 0 {
			return false
		}
	}
	if !msg.HasHop {
		return false
	}
	return msg.Hop.NextHop == src
}

// mergeBackupPath joins a facility-backup sender to the protected downstream
// PATH, retaining independent upstream refresh deadlines and RESV destinations.
// RFC 4090 Section 7.1.1: the final PATH "MUST be that of the protected LSP".
func (e *engine) mergeBackupPath(src netip.Addr, msg *ParsedMessage, rem []eroHop) bool {
	if !e.isLocalAddress(msg.Session.TunnelEndpoint) && msg.Header.TTL <= 1 {
		return false // let the normal transit path enforce its hop limit
	}
	key := keyFromMessage(msg)
	if lsp, ok := e.table.Get(key); ok {
		lsp.locked(func() {
			if lsp.MergedPaths != nil {
				lsp.MergedPaths[msg.SenderTemplate] = mergedPath{PrevHop: src, Hop: msg.Hop, LastRefresh: time.Now(),
					RefreshPeriod: receivedRefreshPeriod(msg), RecordRoute: msg.HasRRO,
					Adspec: bytes.Clone(msg.AdspecRaw), ForwardObjects: ownObjects(msg.ForwardObjects)}
			}
		})
		return false
	}
	if !couldMergeBackupPath(src, msg) {
		return false
	}
	for _, lsp := range e.table.All() {
		var merged, transit bool
		lsp.locked(func() {
			if !sameTunnelLSP(lsp.Key, key) {
				return
			}
			if lsp.PSB == nil {
				return
			}
			if lsp.PSB.Protection == nil {
				return
			}
			if lsp.PSB.SenderTSpec != msg.SenderTSpec {
				return
			}
			if lsp.Role != RoleEgress && !slices.Equal(lsp.PSB.ERO, rem) {
				return
			}
			merged = true
			if lsp.MergedPaths == nil {
				lsp.MergedPaths = map[senderTemplateIPv4]mergedPath{
					lsp.PSB.SenderTemplate: {PrevHop: lsp.PrevHop, Hop: lsp.PSB.Hop, LastRefresh: lsp.PSB.LastRefresh,
						RefreshPeriod: lsp.PSB.RefreshPeriod, RecordRoute: lsp.PSB.RecordRoute,
						Adspec: bytes.Clone(lsp.PSB.ReceivedAdspec), ForwardObjects: ownObjects(lsp.PSB.ForwardObjects)},
				}
			}
			lsp.MergedPaths[msg.SenderTemplate] = mergedPath{PrevHop: src, Hop: msg.Hop, LastRefresh: time.Now(),
				RefreshPeriod: receivedRefreshPeriod(msg), RecordRoute: msg.HasRRO,
				Adspec: bytes.Clone(msg.AdspecRaw), ForwardObjects: ownObjects(msg.ForwardObjects)}
			recomputeMergedAdspecLocked(lsp)
			transit = lsp.Role == RoleTransit
		})
		if !merged {
			continue
		}
		if transit {
			if err := e.sendPath(lsp); err != nil {
				e.log.Warn("rsvp-te: merged PATH refresh failed", "lsp", lsp.Key.String(), "error", err)
			}
		}
		if err := e.sendResv(lsp); err != nil {
			e.log.Warn("rsvp-te: merged RESV refresh failed", "lsp", lsp.Key.String(), "error", err)
		}
		return true
	}
	return false
}

// recomputeMergedAdspecLocked removes a departed branch's MTU restriction while
// retaining the minimum of every live branch. Unknown discovery on any branch
// keeps the merged discovery unknown. lsp.mu must be held.
func recomputeMergedAdspecLocked(lsp *LSP) {
	if lsp.PSB == nil || len(lsp.MergedPaths) == 0 {
		return
	}
	psb := lsp.PSB
	selected, have := lsp.MergedPaths[psb.SenderTemplate]
	mtu := adspecPathMTU(selected.Adspec, psb.SenderTSpec.Service)
	var objects [][]byte
	if have {
		objects = appendObjectUnion(objects, selected.ForwardObjects)
	}
	for sender, branch := range lsp.MergedPaths {
		if sender == psb.SenderTemplate {
			continue
		}
		candidate := adspecPathMTU(branch.Adspec, psb.SenderTSpec.Service)
		if !have || candidate < mtu {
			selected, mtu, have = branch, candidate, true
		}
		objects = appendObjectUnion(objects, branch.ForwardObjects)
	}
	psb.ReceivedAdspec = bytes.Clone(selected.Adspec)
	psb.Adspec = bytes.Clone(selected.Adspec)
	if lsp.Role == RoleTransit && len(psb.Adspec) > 0 {
		if err := updateAdspec(psb.Adspec, psb.Route.MTU); err != nil {
			psb.Adspec = nil
		}
	}
	psb.ForwardObjects = objects
}

// mergedLSP finds the MP state that owns a non-canonical sender's branch.
func (e *engine) mergedLSP(key lspKey) (*LSP, bool) {
	filter := senderTemplateIPv4{SenderAddr: key.SenderAddr, LSPID: key.LSPID}
	for _, lsp := range e.table.All() {
		var match bool
		lsp.locked(func() {
			_, merged := lsp.MergedPaths[filter]
			match = sameTunnelLSP(lsp.Key, key) && merged
		})
		if match {
			return lsp, true
		}
	}
	return nil, false
}

// repairSender chooses a distinct local sender for a head-end acting as PLR.
// RFC 4090 Section 6.1.1: it "MUST choose an IP address different from the one
// used in the SENDER_TEMPLATE of the original LSP tunnel".
func (e *engine) repairSender(original netip.Addr) netip.Addr {
	cfg := e.cfg()
	e.peers.RLock()
	defer e.peers.RUnlock()
	var alternate netip.Addr
	for _, iface := range e.peers.local {
		address := iface.Address
		if !iface.Up || !address.Is4() || !address.IsGlobalUnicast() || address == original {
			continue
		}
		if address == cfg.RouterID {
			return address
		}
		if !alternate.IsValid() {
			alternate = address
		}
	}
	return alternate
}
