// Design: docs/architecture/isis/isis-5-adjacency.md -- circuit RX dispatch, Hello send, sweep.
// ISO/IEC 10589 section 8.2 (adjacency), section 8.2.3 (hold-timer timeout),
// clause 9.5/9.6 (IIH decode).
//
// RFC: standards/rfc/short/rfc5303.md -- P2P three-way state derived for our TLV 240
// RFC: standards/rfc/short/rfc1195.md -- TLV 132/232 stored as the SPF next-hop source
//
// This file is the circuit's runtime glue: it decodes a received IIH with the
// spec-isis-2 codec, builds the FSM input, drives the pure FSM, emits session
// events on a transition, builds and sends the periodic padded Hello, and runs
// the hold-timer sweep that times adjacencies out. All table mutation runs from
// the circuit goroutine (the single writer).

package circuit

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/plugins/isis/adjacency"
	"github.com/ze-software/ze/internal/plugins/isis/packet"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
	"github.com/ze-software/ze/internal/plugins/isis/types"
)

// ErrHelloNotSigned reports a Hello that was built and not sent, because the key
// chain configured for it could not sign it.
var ErrHelloNotSigned = errors.New("the configured key chain has no key that can sign the hello, so it was not sent")

// Receive handles the IS-IS IIH and ISO 9542 ISH paths on this circuit. The engine
// dispatcher selects the circuit by ifindex and passes the frame's source SNPA.
// ISHs are accepted only on point-to-point circuits. Malformed PDUs are rejected;
// other IS-IS PDU types are ignored. The result describes any adjacency transition.
func (c *Circuit) Receive(srcSNPA adjacency.SNPA, pdu []byte) adjacency.Transition {
	if len(pdu) > 0 {
		if pdu[0] == packet.ESISProtocolDiscriminator {
			return c.receiveISH(srcSNPA, pdu)
		}
	}
	p, err := packet.DecodePDU(pdu)
	if err != nil {
		return adjacency.Transition{Rejected: true, RejectReason: "decode"}
	}
	switch {
	case p.LANHello != nil:
		defer packet.ReleaseTLVs(p.LANHello.TLVs)
		return c.handleLANHello(srcSNPA, p.LANHello)
	case p.P2PHello != nil:
		defer packet.ReleaseTLVs(p.P2PHello.TLVs)
		return c.handleP2PHello(srcSNPA, p.P2PHello)
	default:
		return adjacency.Transition{}
	}
}

// handleLANHello drives the FSM from a LAN IIH at the PDU's level.
func (c *Circuit) handleLANHello(srcSNPA adjacency.SNPA, h *packet.LANHello) adjacency.Transition {
	lvl, ok := h.PDUType.Level()
	if !ok {
		return adjacency.Transition{}
	}
	level := adjacency.Level(lvl)
	if !c.formsLevel(level) {
		return adjacency.Transition{Rejected: true, RejectReason: "level-not-enabled"}
	}
	in := c.helloInput(h.SystemID, srcSNPA, level, h.HoldingTime.Seconds(), h.TLVs, false)
	// ISO/IEC 10589 clause 8.4.5: a LAN IIH carries the sender's DIS priority in
	// its fixed header; record it so the circuit's per-level election (isis-8) can
	// compare candidates. A P2P IIH has no priority field (handleP2PHello leaves
	// it 0).
	in.Priority = h.Priority
	// ISO/IEC 10589 clause 8.4.1: carry the sender's Maximum Area Addresses so the
	// FSM rejects an IIH whose TLV-1 advertises more areas than the sender claims
	// to support (0 means the default 3).
	in.MaxAreaAddresses = h.MaxAreaAddresses
	return c.applyHello(in)
}

// handleP2PHello drives the FSM from a P2P IIH. The level is taken from the
// IIH's circuit-type field intersected with the circuit's configured levels;
// when both support L1 we use L1, else L2 (a P2P adjacency is a single record).
func (c *Circuit) handleP2PHello(srcSNPA adjacency.SNPA, h *packet.P2PHello) adjacency.Transition {
	// RFC 5303 Section 3.2: "If the option is present and contains invalid
	// Adjacency Three-Way State, the PDU SHALL be discarded and no further
	// action is taken." Check every TLV 240 before applyHello can create a
	// neighbor, including an invalid option followed by a valid duplicate.
	// The decoded IIH length bounds this TLV scan.
	for _, tlv := range h.TLVs {
		if tlv.Type != packet.TLVP2PThreeWay {
			continue
		}
		if len(tlv.Value) == 0 {
			continue
		}
		switch packet.AdjThreeWayState(tlv.Value[0]) {
		case packet.AdjThreeWayDown, packet.AdjThreeWayInitializing, packet.AdjThreeWayUp:
			// Named wire states continue through the normal Hello admission.
		default:
			// The state octet is an open wire value.
			return adjacency.Transition{Rejected: true, RejectReason: "invalid-three-way-state"}
		}
	}

	level := c.p2pLevel(h.CircuitType)
	if level == 0 {
		return adjacency.Transition{Rejected: true, RejectReason: "level-mismatch"}
	}
	in := c.helloInput(h.SystemID, srcSNPA, level, h.HoldingTime.Seconds(), h.TLVs, true)
	// ISO/IEC 10589 clause 8.4.1: a P2P IIH also carries Maximum Area Addresses in
	// its common header; carry it so the FSM applies the same TLV-1 area-count cap.
	in.MaxAreaAddresses = h.MaxAreaAddresses
	return c.applyHello(in)
}

// p2pLevel chooses the adjacency level for a P2P Hello from the neighbor's
// circuit-type field and our configured levels. Returns 0 when there is no
// common level.
func (c *Circuit) p2pLevel(ct packet.CircuitType) adjacency.Level {
	neighL1 := ct == packet.CircuitL1 || ct == packet.CircuitL1L2
	neighL2 := ct == packet.CircuitL2 || ct == packet.CircuitL1L2
	if neighL1 && c.formsLevel(adjacency.Level1) {
		return adjacency.Level1
	}
	if neighL2 && c.formsLevel(adjacency.Level2) {
		return adjacency.Level2
	}
	return 0
}

// formsLevel reports whether this circuit forms adjacencies at level.
func (c *Circuit) formsLevel(level adjacency.Level) bool {
	return slices.Contains(c.levels, level)
}

// helloInput parses the FSM-relevant TLVs out of a decoded IIH into a
// HelloInput. It extracts TLV 1 (areas), TLV 6 (neighbor SNPAs, LAN), TLV 132 /
// 232 (IPv4/IPv6 next-hop source), and TLV 240 (P2P three-way). isP2P selects
// whether TLV 240 / TLV 6 are relevant.
func (c *Circuit) helloInput(sys types.SystemID, srcSNPA adjacency.SNPA, level adjacency.Level, holdTime uint16, tlvs []packet.TLV, isP2P bool) adjacency.HelloInput {
	in := adjacency.HelloInput{
		SystemID:  sys,
		SNPA:      srcSNPA,
		Level:     level,
		HoldTime:  holdTime,
		Protocols: receivedProtocols(tlvs),
	}
	for _, t := range tlvs {
		switch t.Type {
		case packet.TLVAreaAddresses:
			if a, err := packet.DecodeAreaAddressesTLV(t.Value); err == nil {
				in.Areas = a.Areas
			}
		case packet.TLVISNeighbors:
			if !isP2P {
				if n, err := packet.DecodeISNeighborsTLV(t.Value); err == nil {
					in.NeighborSNPAs = make([]adjacency.SNPA, len(n.SNPAs))
					for i, s := range n.SNPAs {
						in.NeighborSNPAs[i] = adjacency.SNPA(s)
					}
				}
			}
		case packet.TLVIPInterfaceAddress:
			if a, err := packet.DecodeIPv4InterfaceAddrTLV(t.Value); err == nil && len(a.Addresses) > 0 {
				in.IPv4 = a.Addresses[0]
			}
		case packet.TLVIPv6InterfaceAddress:
			if addr, ok := firstIPv6(t.Value); ok {
				in.IPv6 = addr
			}
		case packet.TLVP2PThreeWay:
			if isP2P {
				if tw, err := packet.DecodeP2PThreeWayTLV(t.Value); err == nil {
					in.HasThreeWay = true
					in.ThreeWay = tw
				}
			}
		}
	}
	return in
}

// firstIPv6 reads the first 16-octet IPv6 address from a TLV 232 value (RFC 5308
// sec 3: a flat list of 16-octet addresses). Returns ok=false when the value is
// too short. The full TLV 232 codec lives in isis-12; this reads only the first
// entry the adjacency next-hop needs.
func firstIPv6(value []byte) (netip.Addr, bool) {
	const ipv6Len = 16
	if len(value) < ipv6Len {
		return netip.Addr{}, false
	}
	var a16 [ipv6Len]byte
	copy(a16[:], value[:ipv6Len])
	return netip.AddrFrom16(a16), true
}

// applyHello looks up (or creates) the adjacency for the input, drives the FSM
// under the table write lock (so it never races the timer sweep), and emits the
// session event AFTER releasing the lock. It enforces MaxNeighbors: a Hello from
// a new neighbor on a full table is dropped.
func (c *Circuit) applyHello(in adjacency.HelloInput) adjacency.Transition {
	local := c.local()
	now := c.now()
	var (
		tr   adjacency.Transition
		snap adjacency.NeighborSnapshot
	)
	ok := c.table.Update(in.SystemID, in.Level, func(adj *adjacency.Adjacency, _ bool) {
		tr = adjacency.ReceiveHello(adj, local, in, now)
		snap = adj.Snapshot()
	})
	if !ok {
		return adjacency.Transition{Rejected: true, RejectReason: "table-full"}
	}
	c.fireEvents(tr, snap)
	return tr
}

// local builds the immutable Local identity the FSM matches against.
func (c *Circuit) local() adjacency.Local {
	return adjacency.Local{
		SystemID: c.systemID,
		SNPA:     c.snpa,
		Areas:    c.areas,
		Kind:     c.kind,
	}
}

// fireEvents emits the session up/down event and runs the metric transition
// hooks for a Transition, using the pre-rendered snapshot row. It MUST be called
// AFTER releasing the table lock: the metric hook (publishAdjMetrics) re-reads
// the table via Snapshot, which would deadlock if fireEvents ran while the lock
// was held. The snapshot is captured under the lock by the caller so the event
// payload reflects the record at the moment of transition.
func (c *Circuit) fireEvents(tr adjacency.Transition, snap adjacency.NeighborSnapshot) {
	c.mu.Lock()
	sink := c.sink
	onUp := c.onUp
	onDown := c.onDown
	c.mu.Unlock()

	level := adjacency.Level1
	if snap.Level == adjacency.Level2.String() {
		level = adjacency.Level2
	}

	switch {
	case tr.SessionUp:
		if onUp != nil {
			onUp(level)
		}
		sink.SessionUp(snap)
	case tr.SessionDown:
		if onDown != nil {
			onDown(level)
		}
		sink.SessionDown(snap)
	case tr.ForwardingChanged:
		if onUp != nil {
			onUp(level)
		}
	}
}

// HelloSchedule is one periodic Hello sender the engine runs for this circuit:
// the level whose IIH it sends and the period it sends at.
type HelloSchedule struct {
	// Level is the routing level the sender passes to SendHello.
	Level adjacency.Level
	// Period is the Hello send period for that level.
	Period time.Duration
}

// HelloSchedules returns the periodic Hello senders this circuit needs, and it
// never returns an empty slice (New gives a circuit with no configured level
// Level-1).
//
// A broadcast circuit gets one schedule for each level it forms: the Level-1 and
// the Level-2 LAN IIH are separate PDUs to separate multicast groups, so each
// level runs its own Hello timer at its own period. A point-to-point circuit
// gets exactly one, because its single IIH is level-agnostic on the wire (RFC
// 1195 sec 5.3 names the LAN IIH once per level, 5.3.1 and 5.3.2, and the
// point-to-point IIH once with no level in its name, 5.3.3), and it runs at the
// period of the circuit's PREFERRED level
// (p2pPreferredLevel: Level-1 whenever the circuit forms Level-1). The same
// level supplies the holding time that IIH advertises, so the holding time
// matches the period the IIH really goes out at. That is deliberately NOT the
// negotiated adjacency level, which selects the signing chain instead
// (sendP2PHello) and can differ once a neighbor is heard.
func (c *Circuit) HelloSchedules() []HelloSchedule {
	if c.kind == adjacency.KindP2P {
		level := c.p2pPreferredLevel()
		return []HelloSchedule{{Level: level, Period: c.helloPeriod(level)}}
	}
	out := make([]HelloSchedule, 0, len(c.levels))
	for _, level := range c.levels {
		out = append(out, HelloSchedule{Level: level, Period: c.helloPeriod(level)})
	}
	return out
}

// helloPeriod is the Hello send period at level, and it is never zero.
// ze-isis-conf.yang bounds hello-interval to 1..65535 seconds and the engine
// applies the schema default before it builds a Config, so a zero arrives only
// from a Go caller that resolved no timer for the level. time.NewTicker panics
// on a non-positive period, so the floor is applied here rather than left to the
// engine that starts the ticker.
func (c *Circuit) helloPeriod(level adjacency.Level) time.Duration {
	return max(time.Duration(c.timers(level).HelloInterval)*time.Second, time.Second)
}

// SendHello builds and sends one periodic Hello for this circuit at level. On a
// LAN it sends that level's IIH (the level selects the PDU type) to that level's
// multicast group, carrying the heard-SNPA list in TLV 6. On a P2P link it sends
// the single IIH to both multicast groups carrying TLV 240 with our three-way
// state; level then only names the schedule that fired, and a P2P circuit runs
// exactly one (HelloSchedules). The full IIH is built (origination TLVs + TLV 8
// padding to the MTU) BEFORE any authentication; the transport frames the final
// bytes without padding.
//
// A level the circuit does not form is an error rather than a silent no-op: the
// caller reached a schedule this circuit never published, and sending that IIH
// would put a level on the wire the operator did not configure.
func (c *Circuit) SendHello(level adjacency.Level) error {
	if !c.formsLevel(level) {
		return fmt.Errorf("isis: circuit %s forms no %s adjacency, so it sends no %s hello", c.name, level, level)
	}
	ifMTU, ok := c.sender.InterfaceMTU(c.name)
	if !ok {
		ifMTU = 0 // no MTU known: send unpadded (still valid)
	}
	// The interface MTU bounds the 802.3 frame PAYLOAD (LLC header + IS-IS PDU),
	// not the IS-IS PDU alone (ISO/IEC 10589 clause 8.2.3 / mtu.go: a frame filling
	// a link is FrameHeaderLen + (MTU - LLCHeaderLen)). The Padding TLV is sized on
	// the PDU, so the pad target is MTU - LLCHeaderLen; padding to the full MTU
	// makes the framed Hello (LLC + PDU) exceed the link MTU and the kernel rejects
	// the send (EMSGSIZE), which silently kills every Hello on a real socket while
	// the smaller LSP/CSNP frames still flow -- the interop adjacency never forms.
	mtu := padMTU(ifMTU)
	if c.kind == adjacency.KindP2P {
		return c.sendP2PHello(mtu)
	}
	return c.sendLANHello(level, mtu)
}

// padMTU converts the interface (L2 frame-payload) MTU into the maximum IS-IS PDU
// length that fits in one frame: MTU minus the LLC header the transport prepends.
// A zero or sub-LLC MTU yields 0 so padHello leaves the PDU unpadded (still a
// valid, shorter Hello). Keeping the subtraction here -- where the transport
// framing overhead is known -- lets padHello stay a pure "pad to N bytes" helper.
func padMTU(ifMTU int) int {
	if ifMTU <= transport.LLCHeaderLen {
		return 0
	}
	if ifMTU > transport.MaxEthernetPayload {
		ifMTU = transport.MaxEthernetPayload
	}
	return ifMTU - transport.LLCHeaderLen
}

// helloPaddingTarget leaves room for authentication inserted after padding.
func (c *Circuit) helloPaddingTarget(level adjacency.Level, mtu int) int {
	c.mu.Lock()
	size := c.authenticationSize
	c.mu.Unlock()
	if size == nil {
		return mtu
	}
	return max(0, mtu-size(level))
}

// sendLANHello sends one padded LAN IIH for level to that level's multicast
// group. Each level has its own Hello timer, so one call sends one PDU.
func (c *Circuit) sendLANHello(level adjacency.Level, mtu int) error {
	mtu = c.helloPaddingTarget(level, mtu)
	pdu := c.buildLANHello(level, c.heardSNPAs(), mtu)
	pdu = padHello(pdu, mtu)
	// Sign AFTER padding, BEFORE framing (RFC 5304 sec 2 signs padded Hellos;
	// spec-isis-10). Unsigned when no IIH chain is configured.
	pdu, err := c.signHello(level, pdu)
	if err != nil {
		return err
	}
	tl := transport.Level1
	if level == adjacency.Level2 {
		tl = transport.Level2
	}
	return c.sender.SendPDU(c.name, tl, pdu)
}

// sendP2PHello sends one padded P2P IIH to both level groups. Our three-way
// state, the neighbor echo, and the signing level are derived from the single
// P2P adjacency (if any). The IIH is signed before the ISH goes out, so a circuit
// whose key chain cannot sign the IIH sends neither.
func (c *Circuit) sendP2PHello(mtu int) error {
	state, neighbor, haveNeighbor, adjLevel := c.p2pThreeWayState()
	mtu = c.helloPaddingTarget(adjLevel, mtu)
	pdu := c.buildP2PHello(state, neighbor, haveNeighbor, mtu)
	pdu = padHello(pdu, mtu)
	// Sign AFTER padding, BEFORE framing (spec-isis-10). A P2P IIH is
	// level-agnostic on the wire (one PDU type, no level bit: RFC 1195 sec 5.3
	// names the LAN IIH once per level, 5.3.1 and 5.3.2, and the point-to-point
	// IIH once, 5.3.3), so the IIH chain
	// is selected by the NEGOTIATED adjacency level, not the circuit's first
	// configured level. On an L1L2 circuit c.levels[0] is always Level1, which
	// would sign an L2-negotiated P2P session with the L1 key when the two IIH
	// chains differ; signing with adjLevel sends the key the L2 chain expects.
	// Before any neighbor is heard there is no negotiated level, so fall back to
	// the circuit's preferred P2P level (p2pPreferredLevel). Unsigned when none
	// configured.
	pdu, err := c.signHello(adjLevel, pdu)
	if err != nil {
		return err
	}
	// RFC 1195 Section 4.4: "For point-to-point links, IS-IS requires exchange of
	// ISO 9542 ISHs, as the first step in establishing the link between routers."
	if err := c.sendISH(); err != nil {
		return err
	}
	return c.sender.SendPDUBothLevels(c.name, pdu)
}

// p2pPreferredLevel is the level a P2P circuit signs its IIH with before any
// neighbor is heard (no negotiated adjacency level yet). It mirrors the receive
// side's p2pLevel preference: L1 when the circuit forms L1 (the common L1L2 and
// L1-only case), else L2 for an L2-only P2P circuit. This keeps the unsigned-
// neighbor case consistent with the level the eventual adjacency will negotiate.
func (c *Circuit) p2pPreferredLevel() adjacency.Level {
	if c.formsLevel(adjacency.Level1) {
		return adjacency.Level1
	}
	return adjacency.Level2
}

// p2pThreeWayState reports our RFC 5303 three-way state toward the P2P neighbor
// for our outgoing TLV 240: Up when our adjacency is Up, Initializing when we
// have heard the neighbor but not yet completed the handshake, Down when we have
// no adjacency. haveNeighbor is set once we have heard a Hello whose TLV 240
// carried the neighbor's Extended Local Circuit ID: only then are both fields
// the echo needs known, and the echo is the proof the neighbor needs to reach
// Up. A neighbor that sends no TLV 240, or the 1-octet form, gets our state
// with no echo. The returned level is the active adjacency's NEGOTIATED level
// (the IIH signing chain selector); it is the circuit's preferred P2P level
// when there is no active adjacency yet.
func (c *Circuit) p2pThreeWayState() (packet.AdjThreeWayState, p2pNeighbor, bool, adjacency.Level) {
	var (
		state        = packet.AdjThreeWayDown
		neighbor     p2pNeighbor
		haveNeighbor bool
		level        = c.p2pPreferredLevel()
	)
	c.table.Each(func(a *adjacency.Adjacency) {
		if a.State == adjacency.StateDown {
			return
		}
		if a.ISHOnly {
			return
		}
		// RFC 5303 Section 3.2: "If the system ID and Extended Local Circuit ID
		// of the neighboring system are known (in adjacency three-way state
		// Initializing or Up), the neighbor's system ID SHALL be reported".
		neighbor.systemID = a.SystemID
		neighbor.extendedCircuitID, haveNeighbor = a.NeighborExtendedCircuitID()
		// The negotiated level the FSM stored on the active P2P adjacency
		// (adj.Level = in.Level, from p2pLevel) selects the IIH auth chain.
		level = a.Level
		if a.State == adjacency.StateUp {
			state = packet.AdjThreeWayUp
		} else {
			state = packet.AdjThreeWayInitializing
		}
	})
	return state, neighbor, haveNeighbor, level
}

// downEvent pairs a session-down transition with the snapshot captured under the
// table lock, so the event can be fired after the lock is released.
type downEvent struct {
	tr   adjacency.Transition
	snap adjacency.NeighborSnapshot
}

// Sweep runs the hold-timer timeout over every adjacency and reaps records whose
// grace period has elapsed. It is called periodically by the engine. Any Up
// adjacency that has not heard a Hello within its advertised hold time
// transitions to Down (ISO/IEC 10589 section 8.2.3) and a session-down event is
// emitted. Session events are fired AFTER the table lock is released (the metric
// hook re-reads the table). Sweep returns the number of adjacencies that went
// Down on this pass.
func (c *Circuit) Sweep() int {
	now := c.now()
	var events []downEvent
	c.table.Each(func(a *adjacency.Adjacency) {
		tr := adjacency.Expire(a, now, c.grace)
		if tr.SessionDown {
			events = append(events, downEvent{tr: tr, snap: a.Snapshot()})
		}
	})
	c.table.Reap(now)
	for _, e := range events {
		c.fireEvents(e.tr, e.snap)
	}
	return len(events)
}

// Teardown forces every adjacency Down (a circuit-down event) and emits the
// session-down events, then arms the grace period so the records linger briefly.
// Called by the engine when the iface EventBus reports the link down or IS-IS is
// disabled on the interface. Session events fire after the lock is released.
func (c *Circuit) Teardown() {
	c.teardownMatching(func(*adjacency.Adjacency) bool { return true })
}

// TeardownNeighbor forces Down only the adjacencies learned from snpa, the
// neighbor's source MAC, exactly as Teardown does for the whole circuit, and
// answers how many it found. Every other adjacency on the circuit keeps its
// state. The engine calls it when a PDU from that neighbor panicked its receive
// worker, so the neighbor's possibly half-updated adjacency is purged as if its
// holding timer had expired.
func (c *Circuit) TeardownNeighbor(snpa adjacency.SNPA) int {
	return c.teardownMatching(func(a *adjacency.Adjacency) bool { return a.SNPA == snpa })
}

// teardownMatching forces Down every adjacency match selects, emits the
// session-down events after the table lock is released, and answers how many
// adjacencies match selected.
func (c *Circuit) teardownMatching(match func(*adjacency.Adjacency) bool) int {
	now := c.now()
	var events []downEvent
	matched := 0
	c.table.Each(func(a *adjacency.Adjacency) {
		if !match(a) {
			return
		}
		matched++
		tr := adjacency.Down(a, now, c.grace)
		if tr.SessionDown {
			events = append(events, downEvent{tr: tr, snap: a.Snapshot()})
		}
	})
	for _, e := range events {
		c.fireEvents(e.tr, e.snap)
	}
	return matched
}
