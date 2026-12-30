// Design: docs/architecture/isis/isis-5-adjacency.md -- per-interface IS-IS circuit runtime.
// ISO/IEC 10589 section 8.2 (adjacency), clause 9.5/9.6 (IIH), section 8.2.3
// (hold timer). A circuit is the per-interface runtime object created for each
// interface IS-IS is enabled on. It owns the adjacency table, the periodic Hello
// sender, the received-IIH dispatch into the FSM, and the hold-timer sweep.
//
// RFC: standards/rfc/short/rfc5303.md -- P2P three-way state we report in our TLV 240
// RFC: standards/rfc/short/rfc1195.md -- origination TLVs (1, 129, 132)
//
// The circuit performs I/O ONLY through the injected Sender (the spec-isis-3
// transport in production, a fake in tests) and the injected event/metric/clock
// hooks; the protocol decision lives in the pure adjacency FSM. The circuit
// goroutine is the single writer of the adjacency table.

package circuit

import (
	"net/netip"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/plugins/isis/adjacency"
	"github.com/ze-software/ze/internal/plugins/isis/packet"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
	"github.com/ze-software/ze/internal/plugins/isis/types"
)

// Sender is the transport surface a circuit needs to send IIHs and size the
// Padding TLV. *transport.Transport satisfies it; tests inject a fake. The
// transport adds ONLY 802.3+LLC framing to the final bytes (umbrella "Final PDU
// bytes" contract); the circuit owns padding and (later) signing.
type Sender interface {
	// SendPDU sends a final PDU to the level multicast group on the named circuit.
	SendPDU(name string, level transport.Level, pdu []byte) error
	// SendPDUBothLevels sends to both AllL1ISs and AllL2ISs (an L1L2 circuit).
	SendPDUBothLevels(name string, pdu []byte) error
	// SendISH sends an ISO 9542 IS Hello to AllESs on the named circuit.
	SendISH(name string, pdu []byte) error
	// InterfaceMTU returns the circuit MTU so the engine can size the Padding TLV.
	InterfaceMTU(name string) (int, bool)
}

// EventSink receives adjacency session up/down notifications so the circuit does
// not depend on the event-bus concrete type. The engine wires it to emit on the
// IS-IS events namespace (isis-4 events.go).
type EventSink interface {
	SessionUp(s adjacency.NeighborSnapshot)
	SessionDown(s adjacency.NeighborSnapshot)
}

// nopEventSink drops events; the default until the engine wires a real sink.
type nopEventSink struct{}

func (nopEventSink) SessionUp(adjacency.NeighborSnapshot)   {}
func (nopEventSink) SessionDown(adjacency.NeighborSnapshot) {}

// LevelTimers is the Hello cadence of one routing level: the IIH send period in
// seconds and the multiplier that turns it into the advertised holding time
// (ISO/IEC 10589 clause 8.2: hold time = hello interval * hold multiplier).
//
// The two levels carry their own pair because the Level-1 and the Level-2 LAN
// IIH are separate PDUs sent to separate multicast groups, so a broadcast
// circuit can run one Hello timer for each of them. The engine resolves each
// pair from the per-level YANG overrides, falling back to the circuit-wide
// leaves (levelHelloTimers, internal/plugins/isis/circuits.go).
type LevelTimers struct {
	// HelloInterval is the IIH send period in seconds at this level.
	HelloInterval uint16
	// HoldMult multiplies HelloInterval into the advertised holding time.
	HoldMult uint8
}

// Config is the immutable per-circuit identity and parameters resolved from the
// component config (isis-4) and the transport (own MAC / ifindex / MTU). It is
// passed once to New; a config change rebuilds the circuit.
type Config struct {
	// Name is the interface name (the transport circuit key).
	Name string
	// IfIndex is the kernel interface index (the RX dispatch key).
	IfIndex int
	// SystemID is our own System ID.
	SystemID types.SystemID
	// NET is the configured Network Entity Title advertised in ISO 9542 ISHs.
	NET types.NET
	// SNPA is our own source MAC (the LAN three-way echo target). Zero on P2P.
	SNPA adjacency.SNPA
	// Areas are our configured area addresses (TLV 1 origination + L1 match).
	Areas []types.AreaID
	// IPv4 is our IPv4 interface address (TLV 132 origination + SPF next-hop).
	IPv4 netip.Addr
	// Protocols is the node-wide capability set, identical on every interface.
	Protocols adjacency.Protocols
	// IPv6LinkLocal is our IPv6 link-local interface address (fe80::/10). It is
	// originated in the IIH TLV 232 (RFC 5308 sec 3: a Hello carries ONLY
	// link-local addresses) so a dual-stack neighbor learns the IPv6 next-hop.
	// Invalid (zero) when the circuit has no IPv6 link-local address; the Hello
	// then omits TLV 232.
	IPv6LinkLocal netip.Addr
	// Kind is the circuit medium (broadcast or point-to-point).
	Kind adjacency.CircuitKind
	// Levels enumerates the routing levels this circuit forms adjacencies at.
	Levels []adjacency.Level
	// Level1 and Level2 are the Hello timers this circuit runs at each level. A
	// broadcast circuit runs one Hello timer for each level it forms, so the two
	// pairs can differ. A point-to-point circuit sends one level-agnostic IIH
	// (RFC 1195 sec 5.3.3 names it with no level, beside a LAN IIH named once per
	// level in 5.3.1 and 5.3.2) and so runs one timer, on the pair of its
	// preferred level (p2pPreferredLevel: Level-1 whenever the circuit forms
	// Level-1).
	Level1 LevelTimers
	Level2 LevelTimers
	// Priority is the DIS election priority advertised in a LAN IIH (0..127).
	Priority uint8
	// LocalCircuitID is the 1-octet local circuit ID for the P2P IIH / TLV 240.
	LocalCircuitID uint8
	// LANID is the initial LAN ID (DIS SourceID) advertised in a LAN IIH; zero
	// until DIS election sets the per-level LAN ID via SetLANID.
	LANID types.SourceID
}

// Circuit is the per-interface IS-IS runtime.
type Circuit struct {
	// Immutable identity (set at construction).
	name           string
	ifIndex        int
	systemID       types.SystemID
	net            types.NET
	snpa           adjacency.SNPA
	areas          []types.AreaID
	ipv4           netip.Addr
	protocols      adjacency.Protocols
	ipv6LinkLocal  netip.Addr
	kind           adjacency.CircuitKind
	levels         []adjacency.Level
	localCircuitID uint8

	// Committed circuit parameters, guarded by mu. They are set at construction
	// and replaced in place when a commit changes them on a running circuit
	// (SetLevelTimers, SetPriority): rebuilding the circuit instead would tear
	// down its adjacency table and flap every neighbor on the link.
	timersL1 LevelTimers
	timersL2 LevelTimers
	priority uint8

	// Per-level LAN IDs (elected DIS SystemID + pseudonode octet) advertised in
	// L1 and L2 LAN IIHs (ISO/IEC 10589 clause 9.5/9.6). Guarded by mu.
	lanIDL1 types.SourceID
	lanIDL2 types.SourceID

	sender Sender
	now    func() time.Time
	grace  time.Duration

	mu     sync.Mutex
	table  *adjacency.Table
	sink   EventSink
	onUp   func(level adjacency.Level)
	onDown func(level adjacency.Level)

	// sign, when set, signs a fully-built, padded IIH (inserts the TLV 10
	// authentication value as the first TLV) before it is handed to the transport
	// (spec-isis-10). Signing happens AFTER padding (RFC 5304 sec 2 signs padded
	// Hellos) and BEFORE framing. The level lets the engine pick the per-interface
	// (IIH) chain for that level. nil leaves the Hello unsigned (the default).
	sign func(level adjacency.Level, pdu []byte) []byte
	// authenticationSize reserves the TLV bytes inserted by sign after padding.
	authenticationSize func(level adjacency.Level) int
	// signISH applies the ISO 9542 per-link password, independently of IIH crypto.
	signISH func(pdu []byte) ([]byte, error)

	// dis holds the per-level DIS election state on a broadcast circuit (isis-8).
	// L1 and L2 elect independently (ISO/IEC 10589 clause 8.4.5), so there is one
	// DISState per level keyed by the adjacency.Level. A point-to-point circuit
	// never populates this map (P2P has no DIS and no pseudo-node). Guarded by mu.
	dis map[adjacency.Level]*DISState
}

// New constructs a circuit from cfg, sending via s. now supplies the current
// time (time.Now in production, a fake clock in tests). The circuit starts with
// no adjacencies; Receive feeds it Hellos and Sweep / SendHello drive the timers.
func New(cfg Config, s Sender, now func() time.Time) *Circuit {
	if now == nil {
		now = time.Now
	}
	c := &Circuit{
		name:           cfg.Name,
		ifIndex:        cfg.IfIndex,
		systemID:       cfg.SystemID,
		net:            cfg.NET,
		snpa:           cfg.SNPA,
		areas:          cfg.Areas,
		ipv4:           cfg.IPv4,
		protocols:      cfg.Protocols,
		ipv6LinkLocal:  cfg.IPv6LinkLocal,
		kind:           cfg.Kind,
		levels:         cfg.Levels,
		timersL1:       cfg.Level1,
		timersL2:       cfg.Level2,
		priority:       cfg.Priority,
		localCircuitID: cfg.LocalCircuitID,
		lanIDL1:        cfg.LANID,
		lanIDL2:        cfg.LANID,
		sender:         s,
		now:            now,
		grace:          adjacency.DefaultGracePeriod,
		table:          adjacency.NewTable(),
		sink:           nopEventSink{},
	}
	if len(c.levels) == 0 {
		c.levels = []adjacency.Level{adjacency.Level1}
	}
	// A broadcast circuit holds a per-level DIS election state (isis-8). P2P has no
	// DIS, so the map stays nil there and the election methods are no-ops.
	if c.kind == adjacency.KindBroadcast {
		c.dis = make(map[adjacency.Level]*DISState, len(c.levels))
		for _, l := range c.levels {
			c.dis[l] = &DISState{}
		}
	}
	return c
}

// SetProtocols replaces the node-wide capability set after a configuration
// commit. The caller MUST update every circuit and wake each Hello sender.
// Safe for concurrent use.
func (c *Circuit) SetProtocols(protocols adjacency.Protocols) {
	c.mu.Lock()
	c.protocols = protocols
	c.mu.Unlock()
}

// Protocols returns the node-wide set advertised in ISH and IIH packets.
// Safe for concurrent use.
func (c *Circuit) Protocols() adjacency.Protocols {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.protocols | adjacency.ProtocolIPv4
}

// Name returns the interface name.
func (c *Circuit) Name() string { return c.name }

// timers returns the Hello timers this circuit runs at level. Level-1 answers a
// level the circuit does not know, which no caller reaches: HelloSchedules is
// the only source of a level for the send path, and it lists formed levels only.
// Safe for concurrent use: SetLevelTimers writes the same fields under mu.
func (c *Circuit) timers(level adjacency.Level) LevelTimers {
	c.mu.Lock()
	defer c.mu.Unlock()
	if level == adjacency.Level2 {
		return c.timersL2
	}
	return c.timersL1
}

// SetLevelTimers replaces the Hello timers this circuit runs at each level, so a
// committed hello-interval or hold-multiplier reaches the wire on a circuit that
// is already up. The caller MUST restart the Hello sender at the new period and
// send an IIH at once (launchCircuitGoroutine's reload arm): a neighbor holds the
// adjacency only for the holding time the last IIH told it, so a longer period
// that starts without a fresh IIH expires that neighbor
// (ISO/IEC 10589 clause 8.2). Safe for concurrent use.
func (c *Circuit) SetLevelTimers(level1, level2 LevelTimers) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.timersL1 = level1
	c.timersL2 = level2
}

// SetPriority replaces the DIS election priority this circuit advertises in each
// LAN IIH, so a committed priority reaches the segment without a rebuild. The
// engine resolves the per-level override separately for its own election
// (disPriority); this is the circuit-wide value the wire field carries. Safe for
// concurrent use.
func (c *Circuit) SetPriority(priority uint8) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.priority = priority
}

// helloPriority returns the priority the LAN IIH advertises. Safe for concurrent
// use: SetPriority writes the field under mu.
func (c *Circuit) helloPriority() uint8 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.priority
}

// SetLANID records the elected DIS LAN ID (SystemID + pseudonode octet)
// advertised in LAN IIHs at level (ISO/IEC 10589 clause 8.4.5 / 9.5 / 9.6).
// L1 and L2 elect independently and carry distinct LAN IDs. Safe for concurrent
// use.
func (c *Circuit) SetLANID(level adjacency.Level, id types.SourceID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if level == adjacency.Level2 {
		c.lanIDL2 = id
		return
	}
	c.lanIDL1 = id
}

// LANID returns the LAN ID currently advertised in LAN IIHs at level. Safe for
// concurrent use.
func (c *Circuit) LANID(level adjacency.Level) types.SourceID {
	c.mu.Lock()
	defer c.mu.Unlock()
	if level == adjacency.Level2 {
		return c.lanIDL2
	}
	return c.lanIDL1
}

// holdTime returns the holding time this circuit advertises in an IIH at level
// (ISO/IEC 10589 clause 8.2: the level's hello interval multiplied by its hold
// multiplier, clamped into the 16-bit wire field by HoldTime).
func (c *Circuit) holdTime(level adjacency.Level) uint16 {
	t := c.timers(level)
	return HoldTime(t.HelloInterval, t.HoldMult)
}

// IfIndex returns the kernel interface index (the RX dispatch key). Safe for
// concurrent use.
func (c *Circuit) IfIndex() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ifIndex
}

// SetIfIndex updates the kernel interface index used for RX dispatch after the
// transport rebinds a circuit to a recreated control device. It leaves
// localCircuitID, SNPA, and the adjacency table unchanged so existing neighbors
// see no identity change. Safe for concurrent use.
func (c *Circuit) SetIfIndex(ifindex int) {
	c.mu.Lock()
	c.ifIndex = ifindex
	c.mu.Unlock()
}

// LocalCircuitID returns the 1-octet local circuit ID assigned when the circuit
// was built. Safe for concurrent use.
func (c *Circuit) LocalCircuitID() uint8 { return c.localCircuitID }

// SNPA returns the circuit's local source MAC address captured when the circuit
// was built. Safe for concurrent use.
func (c *Circuit) SNPA() adjacency.SNPA { return c.snpa }

// Table returns the per-circuit neighbor table (for the snapshot API).
func (c *Circuit) Table() *adjacency.Table { return c.table }

// SetEventSink wires the session up/down sink. Called by the engine at start.
func (c *Circuit) SetEventSink(s EventSink) {
	if s == nil {
		return
	}
	c.mu.Lock()
	c.sink = s
	c.mu.Unlock()
}

// SetTransitionHooks wires per-level up/down callbacks the engine uses to drive
// the ze_isis_adjacencies_up gauge. Either may be nil.
func (c *Circuit) SetTransitionHooks(onUp, onDown func(level adjacency.Level)) {
	c.mu.Lock()
	c.onUp = onUp
	c.onDown = onDown
	c.mu.Unlock()
}

// SetSigner installs the per-interface IIH signer and its authentication TLV
// size. The size is reserved before padding; sign receives the final padded IIH.
// A nil answer from sign means the IIH MUST NOT be sent, and SendHello then returns
// ErrHelloNotSigned. A nil size callback reserves no bytes. nil sign disables signing.
func (c *Circuit) SetSigner(sign func(level adjacency.Level, pdu []byte) []byte, size func(level adjacency.Level) int) {
	c.mu.Lock()
	c.sign = sign
	c.authenticationSize = size
	c.mu.Unlock()
}

// SetISHSigner installs the ISO 9542 signer. Signing failure prevents both the
// ISH and the following IIH from being sent. Safe for concurrent use.
func (c *Circuit) SetISHSigner(sign func([]byte) ([]byte, error)) {
	c.mu.Lock()
	c.signISH = sign
	c.mu.Unlock()
}

// signHello signs a padded IIH for level when a signer is installed, else returns
// the bytes unchanged (unauthenticated operation, the default). An error means the
// IIH MUST NOT be sent.
func (c *Circuit) signHello(level adjacency.Level, pdu []byte) ([]byte, error) {
	c.mu.Lock()
	sign := c.sign
	c.mu.Unlock()
	// refuse-by-default: guards sendLANHello -- a circuit with no signer installed runs with no authentication configured
	if sign == nil {
		return pdu, nil
	}
	signed := sign(level, pdu)
	if signed == nil {
		return nil, ErrHelloNotSigned
	}
	return signed, nil
}

// circuitTypeField maps the circuit's levels to the 1-octet IIH circuit-type
// field (ISO/IEC 10589 clause 9.5: low two bits select the levels). A circuit
// configured for both levels advertises CircuitL1L2.
func (c *Circuit) circuitTypeField() packet.CircuitType {
	hasL1, hasL2 := false, false
	for _, l := range c.levels {
		switch l {
		case adjacency.Level1:
			hasL1 = true
		case adjacency.Level2:
			hasL2 = true
		default:
			// Config.Levels is caller-owned; unknown levels add no advertised bit.
		}
	}
	switch {
	case hasL1 && hasL2:
		return packet.CircuitL1L2
	case hasL2:
		return packet.CircuitL2
	default:
		return packet.CircuitL1
	}
}

// heardSNPAs returns the SNPAs of every neighbor this circuit currently has a
// non-Down adjacency to, for the TLV 6 (IS Neighbors) origination on a LAN. A
// neighbor reaches Up once it sees its own SNPA echoed in our TLV 6.
func (c *Circuit) heardSNPAs() []adjacency.SNPA {
	var out []adjacency.SNPA
	c.table.Each(func(a *adjacency.Adjacency) {
		if a.State != adjacency.StateDown && a.SNPA != (adjacency.SNPA{}) {
			out = append(out, a.SNPA)
		}
	})
	return out
}
