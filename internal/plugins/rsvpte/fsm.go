// Design: docs/architecture/rsvpte/mpls-rsvp-te.md -- RSVP-TE per-LSP state machine
// RFC: standards/rfc/short/rfc2205.md
// RFC: standards/rfc/short/rfc3209.md
// RFC: standards/rfc/short/rfc4090.md
// Related: wire.go -- decoded messages drive state transitions
// Related: frr.go -- protectionRequest carried on the PSB (RFC 4090)
//
// RFC 3209 Section 2: RSVP-TE uses soft-state with PATH/RESV refresh.
// PATH flows downstream (ingress to egress), RESV flows upstream.
// Each LSP is identified by (SESSION, SENDER_TEMPLATE).
package rsvpte

import (
	"net/netip"
	"strconv"
	"sync"
	"time"
)

// lspState represents the current state of an LSP.
type lspState uint8

const (
	LSPStateDown lspState = iota
	LSPStatePathSent
	LSPStatePathReceived
	LSPStateResvSent
	LSPStateResvReceived
	LSPStateUp
)

func (s lspState) String() string {
	switch s {
	case LSPStateDown:
		return "down"
	case LSPStatePathSent:
		return "path-sent"
	case LSPStatePathReceived:
		return "path-received"
	case LSPStateResvSent:
		return "resv-sent"
	case LSPStateResvReceived:
		return "resv-received"
	case LSPStateUp:
		return "up"
	default:
		panic("BUG: rsvpte: invalid LSP state")
	}
}

// lspRole identifies this node's role for a given LSP.
//
// The zero value is RoleUnspecified: the LSP exists in the table but no handler
// has yet written the role it installed state for. An LSP is created before its
// role is known (a received PATH is classified egress or transit only after the
// table holds it), so a zero that read as a real role would make a teardown
// remove state the LSP never installed.
type lspRole uint8

const (
	RoleUnspecified lspRole = iota
	RoleIngress
	RoleTransit
	RoleEgress
)

func (r lspRole) String() string {
	switch r {
	case RoleUnspecified:
		return "unspecified"
	case RoleIngress:
		return "ingress"
	case RoleTransit:
		return "transit"
	case RoleEgress:
		return "egress"
	default:
		panic("BUG: rsvpte: invalid LSP role")
	}
}

// lspKey uniquely identifies an LSP.
type lspKey struct {
	TunnelEndpoint netip.Addr
	TunnelID       uint16
	ExtTunnelID    uint32
	SenderAddr     netip.Addr
	LSPID          uint16
}

// tunnelLSPKey identifies a tunnel LSP across merge-branch senders (RFC 4090 Section 7.1.1).
type tunnelLSPKey struct {
	TunnelEndpoint netip.Addr
	TunnelID       uint16
	ExtTunnelID    uint32
	LSPID          uint16
}

func tunnelLSPKeyOf(k lspKey) tunnelLSPKey {
	return tunnelLSPKey{
		TunnelEndpoint: k.TunnelEndpoint,
		TunnelID:       k.TunnelID,
		ExtTunnelID:    k.ExtTunnelID,
		LSPID:          k.LSPID,
	}
}

func (k lspKey) String() string {
	var buf []byte
	buf = append(buf, k.TunnelEndpoint.String()...)
	buf = append(buf, '/')
	buf = strconv.AppendUint(buf, uint64(k.TunnelID), 10)
	buf = append(buf, '/')
	buf = strconv.AppendUint(buf, uint64(k.ExtTunnelID), 10)
	buf = append(buf, '/')
	buf = append(buf, k.SenderAddr.String()...)
	buf = append(buf, '/')
	buf = strconv.AppendUint(buf, uint64(k.LSPID), 10)
	return string(buf)
}

// pathStateBlock (PSB) stores PATH state for an LSP (RFC 2205 Section 2.1).
type pathStateBlock struct {
	Session        sessionIPv4
	SenderTemplate senderTemplateIPv4
	Hop            rsvpHop
	ERO            []eroHop
	// ReceivedERO is the received ERO after the subobjects naming this node, as
	// a transit node accepted it, before resolution rewrote it into ERO. It is
	// what an upstream refresh of a repaired LSP must repeat exactly to keep the
	// pre-failure selection (repairedPathSelection).
	ReceivedERO []eroHop
	// RRO holds the PATH route including this node, ready for relay. RecordRoute
	// distinguishes a request whose RRO overflowed from a PATH with no request.
	RRO           []rroEntry
	RecordRoute   bool
	RecordLabels  bool
	SenderTSpec   FlowSpec
	LabelRequest  labelRequest
	RefreshPeriod time.Duration
	LastRefresh   time.Time
	// Protection, when set, requests RFC 4090 local protection for this LSP: PATH
	// then carries SESSION_ATTRIBUTE (protection-desired flags) and FAST_REROUTE.
	// A transit node fills it from the received PATH (protectionFromPath).
	Protection *protectionRequest
	// SessionAttr is the SESSION_ATTRIBUTE object exactly as a transit node
	// received it, header included, and nil when the PATH carried none. At the
	// head-end it is nil for a tunnel (Protection encodes the object instead)
	// and holds the bypass's own object for a bypass LSP (register.go,
	// bypassSessionAttr). RFC 3209 Section 4.7.4: "All RSVP routers, whether they
	// support the SESSION_ATTRIBUTE object or not, SHALL forward the object
	// unmodified", so the relay copies these bytes rather than rebuilding the
	// object from the decoded fields (which would drop a C-Type 1 peer's
	// resource affinities and rewrite its flags).
	SessionAttr    []byte
	Route          RouteInfo
	Adspec         []byte
	ReceivedAdspec []byte
	SenderTSpecRaw []byte
	ForwardObjects [][]byte
	// pendingWirePath is true when an ingress LSP was recorded while no
	// signaling engine was attached (eng == nil), so the initial PATH has not
	// yet been sent on the wire.
	pendingWirePath bool
}

// resvStateBlock (RSB) stores RESV state for an LSP (RFC 2205 Section 2.1).
type resvStateBlock struct {
	Session  sessionIPv4
	FlowSpec FlowSpec
	Label    labelObject
	Style    uint32
	Hop      rsvpHop
	RRO      []rroEntry
	// ResvConfirm is forwarded once for the received request, never refreshed.
	ResvConfirm netip.Addr
	// RRODropped suppresses later RESV recording after a local route overflow.
	// A PATH that withdraws route recording also clears the cached RRO.
	RRODropped     bool
	PathMTU        uint32
	FlowSpecRaw    []byte
	ForwardObjects [][]byte
	RefreshPeriod  time.Duration
	Blockade       FlowSpec
	BlockadeUntil  time.Time

	LastRefresh time.Time
}

// mergedPath retains one incoming branch of a sender-template-specific merge.
// Each branch expires independently; the protected PSB remains the downstream
// identity while any branch is alive (RFC 4090 Section 7.1.1).
type mergedPath struct {
	PrevHop        netip.Addr
	LastRefresh    time.Time
	RefreshPeriod  time.Duration
	RecordRoute    bool
	Hop            rsvpHop
	Adspec         []byte
	ForwardObjects [][]byte
}

// LSP tracks the full state of one LSP at this node.
//
// mu guards every mutable field below. The signaling engine, the refresh and
// cleanup loops, and the show commands all run on different goroutines and
// touch the same LSP, so each holds mu around its reads/writes. Hold mu only
// for field access; never across a transport send or event emit.
type LSP struct {
	mu sync.Mutex

	Key   lspKey
	State lspState
	Role  lspRole

	PSB *pathStateBlock
	RSB *resvStateBlock

	InLabel  uint32
	OutLabel uint32
	NextHop  netip.Addr
	PrevHop  netip.Addr

	Bandwidth float64

	SetupPriority uint8
	HoldPriority  uint8

	// Replaces, when set on a make-before-break LSP, names the older LSP this
	// one supersedes. RFC 3209 Section 6.1: the old LSP is torn down only once
	// the replacement is up, so traffic is never dropped during a reroute.
	Replaces *lspKey

	// Reserved records whether admission control has already committed this
	// LSP's bandwidth, so PATH refreshes (RFC 2205 soft-state) do not reserve
	// it again on every refresh interval.
	Reserved bool

	// AdmissionIface is the interface this LSP's bandwidth was reserved against,
	// resolved once at reserve time so release charges the same link (empty when
	// admission was skipped because no interface could be resolved).
	AdmissionIface string

	// RFC 4090 Fast Reroute. On a transit PLR, Bypass names the bypass LSP armed
	// to protect this LSP (nil = no backup); ProtectionInUse is set once a local
	// repair has redirected traffic onto that bypass. IsBypass marks an LSP that
	// is itself a configured facility-backup bypass (PLR-sourced), so it is not
	// treated as a protected tunnel. BackupLabel is the inner label the PLR pushes
	// under the bypass label on local repair: the merge point's label for the
	// protected LSP (the next hop's swapped label for link protection, or the
	// next-next hop's recorded label for node protection, RFC 4090 Section 6.4.2).
	Bypass          *lspKey
	ProtectionInUse bool
	IsBypass        bool
	BackupLabel     uint32
	RepairSender    netip.Addr // alternate local address when the head-end is the PLR
	RepairPathMTU   uint32
	// MergedPaths is populated at an MP when backup senders join the protected
	// PATH. It includes the original sender until that branch tears or expires.
	MergedPaths map[senderTemplateIPv4]mergedPath

	CreatedAt   time.Time
	LastChanged time.Time
}

// firstDynamicLabel is the lowest label handed out; 0-15 are reserved
// (RFC 3032) and 16-999 are left for static/other allocators.
const firstDynamicLabel = 1000

// labelImplicitNull is the reserved label value 3 (RFC 3032 Section 2.1 item
// iv): a downstream LSR distributes it to ask for the stack to be popped.
const labelImplicitNull = 3

// lspTable manages all LSPs at this node. Thread-safe.
type lspTable struct {
	mu       sync.RWMutex
	lsps     map[lspKey]*LSP
	byTunnel map[tunnelLSPKey]int

	nextLabel uint32
	freed     []uint32 // labels returned by ReleaseLabel, reused before nextLabel
}

// newLSPTable creates an empty LSP table.
func newLSPTable() *lspTable {
	return &lspTable{
		lsps:      make(map[lspKey]*LSP),
		byTunnel:  make(map[tunnelLSPKey]int),
		nextLabel: firstDynamicLabel,
	}
}

// AllocateLabel returns a local label, preferring labels returned to the free
// list so wraparound cannot collide with a label that is still in use.
func (t *lspTable) AllocateLabel() uint32 {
	t.mu.Lock()
	defer t.mu.Unlock()
	if n := len(t.freed); n > 0 {
		label := t.freed[n-1]
		t.freed = t.freed[:n-1]
		return label
	}
	label := t.nextLabel
	t.nextLabel++
	if t.nextLabel > MaxLabel {
		t.nextLabel = firstDynamicLabel
	}
	return label
}

// releaseLabel returns a label to the free list for reuse. A zero label (never
// allocated) is ignored.
func (t *lspTable) releaseLabel(label uint32) {
	if label == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.freed = append(t.freed, label)
}

// receivedLSPsMax bounds the table for LSPs that a received PATH creates. Nothing
// authenticates a PATH, its source can be forged, and the refresh period in it can
// keep its state for two days. Ze's own LSPs are not bounded by it.
const receivedLSPsMax = 10_000

// hasRoom reports whether a received PATH for key can be stored: its LSP is known,
// or the table has fewer than receivedLSPsMax.
func (t *lspTable) hasRoom(key lspKey) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if _, known := t.lsps[key]; known {
		return true
	}
	return len(t.lsps) < receivedLSPsMax
}

// hasTunnel reports whether the table holds any LSP sharing key's tunnel and LSP ID.
func (t *lspTable) hasTunnel(key lspKey) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.byTunnel[tunnelLSPKeyOf(key)] > 0
}

// GetOrCreate returns the LSP for the given key, creating it if absent.
func (t *lspTable) GetOrCreate(key lspKey) (*LSP, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	lsp, exists := t.lsps[key]
	if !exists {
		now := time.Now()
		lsp = &LSP{
			Key:         key,
			State:       LSPStateDown,
			CreatedAt:   now,
			LastChanged: now,
		}
		t.lsps[key] = lsp
		if t.byTunnel == nil {
			t.byTunnel = make(map[tunnelLSPKey]int)
		}
		t.byTunnel[tunnelLSPKeyOf(key)]++
	}
	return lsp, exists
}

// Get returns the LSP for the given key.
func (t *lspTable) Get(key lspKey) (*LSP, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	lsp, ok := t.lsps[key]
	return lsp, ok
}

// Remove deletes an LSP.
func (t *lspTable) Remove(key lspKey) *LSP {
	t.mu.Lock()
	defer t.mu.Unlock()
	lsp, ok := t.lsps[key]
	if ok {
		delete(t.lsps, key)
		tk := tunnelLSPKeyOf(key)
		t.byTunnel[tk]--
		if t.byTunnel[tk] <= 0 {
			delete(t.byTunnel, tk)
		}
	}
	return lsp
}

// All returns a snapshot of all LSPs.
func (t *lspTable) All() []*LSP {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := make([]*LSP, 0, len(t.lsps))
	for _, lsp := range t.lsps {
		out = append(out, lsp)
	}
	return out
}

// Len returns the number of LSPs.
func (t *lspTable) Len() int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return len(t.lsps)
}

// expiredPSBs returns LSP keys whose PATH state has expired.
func (t *lspTable) expiredPSBs(now time.Time, factor int) []lspKey {
	t.mu.RLock()
	defer t.mu.RUnlock()
	var expired []lspKey
	for key, lsp := range t.lsps {
		lsp.mu.Lock()
		if lsp.PSB == nil {
			lsp.mu.Unlock()
			continue
		}
		deadline := lsp.PSB.LastRefresh.Add(lsp.PSB.RefreshPeriod * time.Duration(factor))
		if lsp.MergedPaths != nil {
			deadline = time.Time{}
			changed := false
			for sender, branch := range lsp.MergedPaths {
				expires := branch.LastRefresh.Add(branch.RefreshPeriod * time.Duration(factor))
				if now.After(expires) {
					delete(lsp.MergedPaths, sender)
					changed = true
				} else if expires.After(deadline) {
					deadline = expires
				}
			}
			if changed {
				recomputeMergedAdspecLocked(lsp)
			}
		}
		lsp.mu.Unlock()
		if now.After(deadline) {
			expired = append(expired, key)
		}
	}
	return expired
}

// expiredRSBs returns the LSPs whose received RESV state has expired: an ingress
// or transit RSB that no RESV refreshed within the sender's period times factor.
// An egress RSB is this node's own reservation, rebuilt by every PATH, so it
// expires with the PSB through expiredPSBs.
func (t *lspTable) expiredRSBs(now time.Time, factor int) []*LSP {
	t.mu.RLock()
	defer t.mu.RUnlock()
	var expired []*LSP
	for _, lsp := range t.lsps {
		lsp.mu.Lock()
		if receivedRSBExpired(lsp, now, factor) {
			expired = append(expired, lsp)
		}
		lsp.mu.Unlock()
	}
	return expired
}

// receivedRSBExpired reports whether lsp holds RESV state received from
// downstream whose cleanup timeout has passed. The caller must hold lsp.mu.
func receivedRSBExpired(lsp *LSP, now time.Time, factor int) bool {
	if lsp.Role == RoleEgress {
		return false
	}
	if lsp.RSB == nil {
		return false
	}
	// RFC 2205 Section 2.3: "The state is deleted if no matching refresh
	// messages arrive before the expiration of a "cleanup timeout" interval."
	return now.After(lsp.RSB.LastRefresh.Add(lsp.RSB.RefreshPeriod * time.Duration(factor)))
}

// locked runs body with lsp.mu held and releases the lock by defer, so a panic
// in body cannot leave lsp.mu held. The signaling task contains a panic and
// keeps running (panic_guard.go); a lock left held would then stop cleanupTick
// in expiredPSBs while it holds engine.control, and with it every RSVP session
// on the node. Every engine hold of lsp.mu that calls into code that can fail
// (a builder, a decoder's output, a lookup) runs through locked; a hold that
// only copies fields, or stamps setState, stays inline. body runs on the
// caller's goroutine and MUST NOT take lsp.mu itself.
func (lsp *LSP) locked(body func()) {
	lsp.mu.Lock()
	defer lsp.mu.Unlock()

	body()
}

// setState updates the LSP state with a timestamp. The caller must hold lsp.mu.
func (lsp *LSP) setState(s lspState) {
	lsp.State = s
	lsp.LastChanged = time.Now()
}

// keyFromMessage extracts an LSPKey from a parsed RSVP message.
func keyFromMessage(msg *ParsedMessage) lspKey {
	return lspKey{
		TunnelEndpoint: msg.Session.TunnelEndpoint,
		TunnelID:       msg.Session.TunnelID,
		ExtTunnelID:    msg.Session.ExtTunnelID,
		SenderAddr:     msg.SenderTemplate.SenderAddr,
		LSPID:          msg.SenderTemplate.LSPID,
	}
}
