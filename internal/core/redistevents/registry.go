// Design: docs/architecture/core-design.md -- ProtocolID registry for redistribute
// Related: events.go -- payload types referenced by the registry
//
// The registry stores VALUE TYPES ONLY -- no handle pointers, no producer-
// allocated pointers of any kind. Producers and consumers each build their
// own typed handles locally via events.Register[*RouteChangeBatch] in their
// own package; the events registry's duplicate-registration guard accepts
// independent Register calls from different packages with the same
// (namespace, eventType, T) tuple because that guard is a CONTRACT check,
// not shared mutable state.
//
// Concurrency: writers serialize through writeMu. Readers (Producers,
// ProtocolName, ProtocolIDOf) take a read lock. Registration happens at
// init() time, which is sequential in Go, but tests reset and re-register;
// the lock keeps that race-free.

package redistevents

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
)

// DrainDispositionKind classifies how a route-producing protocol participates in
// daemon stop drain. Zero is DrainDispositionUnspecified (invalid); every
// production protocol MUST declare either DrainDispositionDrainedBy or
// DrainDispositionNoDrain.
type DrainDispositionKind uint8

const (
	// DrainDispositionUnspecified is the zero value: no drain disposition declared.
	DrainDispositionUnspecified DrainDispositionKind = iota
	// DrainDispositionDrainedBy declares that a named plugin drains this
	// protocol through its Stage 1 OnDrain handler and DrainBudget.
	DrainDispositionDrainedBy
	// DrainDispositionNoDrain declares that this protocol has no routing-protocol
	// drain of its own, with a human-readable reason explaining why.
	DrainDispositionNoDrain
)

// DrainDisposition declares a registered protocol's stop-drain disposition.
// Value type with unexported fields so callers construct it only via DrainedBy
// or NoDrain.
type DrainDisposition struct {
	kind   DrainDispositionKind
	plugin string
	reason string
}

// ProtocolDisposition is a snapshot of one registered protocol and its declared
// stop-drain disposition. Value type; no pointers escape the registry.
type ProtocolDisposition struct {
	ID          ProtocolID
	Name        string
	Disposition DrainDisposition
}

// DrainedBy declares that the plugin named plugin handles stop drain for this
// protocol through its Stage 1 OnDrain handler and DrainBudget.
func DrainedBy(plugin string) DrainDisposition {
	return DrainDisposition{
		kind:   DrainDispositionDrainedBy,
		plugin: plugin,
	}
}

// NoDrain declares that this protocol performs no routing-protocol drain of its
// own, with a non-empty human-readable reason explaining why.
func NoDrain(reason string) DrainDisposition {
	return DrainDisposition{
		kind:   DrainDispositionNoDrain,
		reason: reason,
	}
}

// Kind returns the classification of d.
func (d DrainDisposition) Kind() DrainDispositionKind {
	return d.kind
}

// Plugin returns the draining plugin name when d was constructed by DrainedBy,
// or empty otherwise.
func (d DrainDisposition) Plugin() string {
	return d.plugin
}

// NoDrainReason returns the reason string when d was constructed by NoDrain,
// or empty otherwise.
func (d DrainDisposition) NoDrainReason() string {
	return d.reason
}

// IsDrained reports whether d declares a non-empty drained-by plugin.
func (d DrainDisposition) IsDrained() bool {
	if d.kind != DrainDispositionDrainedBy {
		return false
	}
	return d.plugin != ""
}

// IsValid reports whether d declares either a non-empty drained-by plugin or a
// non-empty no-drain reason.
func (d DrainDisposition) IsValid() bool {
	switch d.kind {
	case DrainDispositionDrainedBy:
		return d.plugin != ""
	case DrainDispositionNoDrain:
		return d.reason != ""
	case DrainDispositionUnspecified:
		return false
	default:
		panic("BUG: redistevents.DrainDisposition.IsValid: unknown kind")
	}
}

// String returns a human-readable form for diagnostics and error messages:
// "drained by <plugin>", "no drain: <reason>", or "unspecified".
func (d DrainDisposition) String() string {
	switch d.kind {
	case DrainDispositionDrainedBy:
		if d.plugin == "" {
			return "drained by <empty>"
		}
		return "drained by " + d.plugin
	case DrainDispositionNoDrain:
		if d.reason == "" {
			return "no drain: <empty>"
		}
		return "no drain: " + d.reason
	case DrainDispositionUnspecified:
		return "unspecified"
	default:
		panic("BUG: redistevents.DrainDisposition.String: unknown kind")
	}
}

// protocolEntry is the value-typed record stored for each registered
// protocol. No pointers escape the registry.
type protocolEntry struct {
	id             ProtocolID
	name           string
	hasProducer    bool
	osInstalled    bool
	ldpDecoratable bool
	disposition    DrainDisposition
}

var (
	mu sync.RWMutex
	// entries[0] is a sentinel so allocated ProtocolIDs start at 1.
	entries = []protocolEntry{{}}
	byName  = map[string]ProtocolID{}
)

// RegisterProtocol declares a route-producing protocol by canonical name and
// returns its allocated ProtocolID. Idempotent on name -- a second call with
// the same name returns the existing ID.
//
// Production callers MUST pass a valid DrainDisposition (DrainedBy or NoDrain).
// Omitting disp leaves the entry's disposition unspecified (preserving any
// already-recorded disposition), which CheckDrainDispositions refuses. Passing
// more than one disposition, an invalid disposition, or a disposition that
// conflicts with an earlier registration for the same name panics with the
// "BUG:" prefix.
//
// Allocates IDs starting at 1; ID 0 is reserved as ProtocolUnspecified.
// Panics with the "BUG:" prefix if name is empty (programmer error: the
// caller must supply a non-empty canonical name at init time).
func RegisterProtocol(name string, disp ...DrainDisposition) ProtocolID {
	if name == "" {
		panic("BUG: redistevents.RegisterProtocol: empty name")
	}
	if len(disp) > 1 {
		panic("BUG: redistevents.RegisterProtocol(" + name + "): at most one DrainDisposition may be supplied")
	}
	hasDisp := len(disp) == 1
	var declared DrainDisposition
	if hasDisp {
		declared = disp[0]
		if !declared.IsValid() {
			panic("BUG: redistevents.RegisterProtocol(" + name + "): invalid DrainDisposition (" + declared.String() + ")")
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if id, ok := byName[name]; ok {
		if !hasDisp {
			return id
		}
		existing := entries[id].disposition
		if existing.IsValid() {
			if existing != declared {
				panic("BUG: redistevents.RegisterProtocol(" + name + "): conflicting DrainDisposition: existing " +
					existing.String() + ", new " + declared.String())
			}
			return id
		}
		entries[id].disposition = declared
		return id
	}
	// Guard against silent uint16 truncation. ProtocolID space is 1..65535;
	// entry 0 is the sentinel slot, so the first 65535 valid IDs come from
	// entries[1..65535]. Reject the 65536th allocation rather than wrap to
	// ProtocolUnspecified.
	if len(entries) >= 1<<16 {
		panic("BUG: redistevents.RegisterProtocol: ProtocolID space exhausted (>65535 protocols)")
	}
	id := ProtocolID(len(entries)) // first allocation: len==1, id=1
	entries = append(entries, protocolEntry{id: id, name: name, disposition: declared})
	byName[name] = id
	return id
}

// VRFLeakProtocolName is the canonical protocol name reserved for routes
// leaked across network instances into a target Loc-RIB. It is registered via
// RegisterVRFLeakProtocol without a producer or operator-importable source so
// operators cannot write `import vrf-leak` while target Loc-RIBs, sysrib, and
// route-install RPCs recognize it cleanly.
const VRFLeakProtocolName = "vrf-leak"

// RegisterVRFLeakProtocol registers or looks up the dedicated non-redistributable
// "vrf-leak" protocol identity with a valid NoDrain disposition. Safe to call
// repeatedly from init() and runtime callers.
func RegisterVRFLeakProtocol() ProtocolID {
	return RegisterProtocol(VRFLeakProtocolName, NoDrain("cross-instance leaked routes carry no routing protocol session of their own"))
}

// RegisterProducer marks the named protocol as having a producer. Called
// from a producer's init() AFTER its events.Register call so consumers know
// to subscribe. Idempotent: calling twice for the same ID is a no-op.
//
// Panics with the "BUG:" prefix if id is unknown (programmer error: the
// caller must register the protocol via RegisterProtocol first, in the
// same init).
func RegisterProducer(id ProtocolID) {
	mu.Lock()
	defer mu.Unlock()
	if int(id) <= 0 || int(id) >= len(entries) {
		panic("BUG: redistevents.RegisterProducer: unknown ProtocolID")
	}
	entries[id].hasProducer = true
}

// RegisterOSInstalled records that the OPERATING SYSTEM creates this protocol's
// forwarding entries, so Ze MUST NOT program one of its own. Called from the
// protocol's own init(), beside RegisterProducer. Idempotent.
//
// The connected protocol is the one that declares it today: the kernel creates a
// route the moment an address is assigned to an interface, and a second entry
// from Ze for the same prefix would be the two-writer collision the shared
// Loc-RIB exists to remove. The protocol still competes for the prefix on its
// administrative distance; what changes is what WINNING means. A winner that
// declares this produces a withdraw of Ze's own entry rather than an install.
//
// It is a property the PROTOCOL declares rather than one a consumer derives.
// Deriving it from an invalid next-hop, from a route type or from the protocol's
// name would each be a guess, and the last of them would put a plugin's name in a
// component (ai/rules/plugins.md).
//
// Panics with the "BUG:" prefix if id is unknown, for RegisterProducer's reason:
// the caller registers the protocol first, in the same init.
func RegisterOSInstalled(id ProtocolID) {
	mu.Lock()
	defer mu.Unlock()
	if int(id) <= 0 || int(id) >= len(entries) {
		panic("BUG: redistevents.RegisterOSInstalled: unknown ProtocolID")
	}
	entries[id].osInstalled = true
}

// OSInstalled reports whether the OS creates this protocol's forwarding entries,
// and whether the protocol is registered at all.
//
// The second return is what stops a false from meaning two things. An
// unregistered id answers (false, false), and a caller MUST NOT read that false
// as "Ze programs this protocol's routes": it is a protocol nobody declared, so
// nothing is known about it. A caller that programs normally on an unknown id is
// failing OPEN on purpose, which is the safe direction here -- reading unknown as
// "do not program" would blackhole every route from a protocol that forgot to
// register -- and it says so at the call site rather than here
// (ai/rules/principles.md).
func OSInstalled(id ProtocolID) (osInstalled, known bool) {
	mu.RLock()
	defer mu.RUnlock()
	if int(id) <= 0 || int(id) >= len(entries) {
		return false, false
	}
	return entries[id].osInstalled, true
}

// RegisterLDPDecoratable records that unlabeled ordinary unicast winners from
// this protocol MAY be decorated by sysrib with a matching peer's LDP label
// binding (RFC 5036 Section 3.5.7). Called from the protocol's own init(),
// beside RegisterProtocol. Idempotent.
//
// It is a property the PROTOCOL declares rather than one sysrib derives from a
// hardcoded plugin name (docs/architecture/core-design.md, "System RIB").
//
// Panics with the "BUG:" prefix if id is unknown: the caller registers the
// protocol first, in the same init.
func RegisterLDPDecoratable(id ProtocolID) {
	mu.Lock()
	defer mu.Unlock()
	if id == ProtocolUnspecified {
		panic("BUG: redistevents.RegisterLDPDecoratable: unknown ProtocolID")
	}
	if int(id) >= len(entries) {
		panic("BUG: redistevents.RegisterLDPDecoratable: unknown ProtocolID")
	}
	entries[id].ldpDecoratable = true
}

// LDPDecoratable reports whether unlabeled unicast winners from this protocol
// are eligible for LDP label decoration in sysrib, and whether the protocol is
// registered at all.
//
// Unregistered or unspecified IDs fail closed with (false, false) so an
// unknown protocol is never silently decorated with an LDP label.
func LDPDecoratable(id ProtocolID) (decoratable, known bool) {
	mu.RLock()
	defer mu.RUnlock()
	if id == ProtocolUnspecified {
		return false, false
	}
	if int(id) >= len(entries) {
		return false, false
	}
	return entries[id].ldpDecoratable, true
}

// Producers returns a fresh slice of ProtocolIDs that have a registered
// producer. Returned slice is independent of the registry; callers may sort
// or modify it without affecting subsequent calls.
//
// Order is sorted by ProtocolID (ascending) for deterministic consumer
// startup behavior.
func Producers() []ProtocolID {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]ProtocolID, 0, len(entries))
	for i := 1; i < len(entries); i++ {
		if entries[i].hasProducer {
			out = append(out, entries[i].id)
		}
	}
	slices.Sort(out)
	return out
}

// ProtocolName returns a copy of the canonical name for id, or the empty
// string if id is unregistered or ProtocolUnspecified. Diagnostic / startup
// path -- not on the per-event hot path.
func ProtocolName(id ProtocolID) string {
	mu.RLock()
	defer mu.RUnlock()
	if int(id) <= 0 || int(id) >= len(entries) {
		return ""
	}
	return entries[id].name
}

// ProtocolNames returns a fresh slice of every registered protocol name,
// sorted alphabetically. The returned slice is independent of the registry, so
// callers may sort or modify it without affecting subsequent calls.
//
// It is the protocol VOCABULARY: the complete list of names an operator can
// write where a config keys on a protocol, and the list a completion offers. A
// hand-written list beside it is a second declaration, and it goes stale on the
// day a protocol registers (ai/rules/principles.md).
//
// The answer is the set registered AT THE MOMENT OF THE CALL. Registration runs
// in init(), so a caller reached later sees every protocol this binary linked,
// and a caller that caches the answer never sees one registered after it.
// Diagnostic / startup path -- not on the per-event hot path.
func ProtocolNames() []string {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]string, 0, len(entries))
	for i := 1; i < len(entries); i++ {
		out = append(out, entries[i].name)
	}
	slices.Sort(out)
	return out
}

// ProtocolIDOf returns the ProtocolID for name, or (ProtocolUnspecified,
// false) if name is unknown. Used by consumers at startup to learn the
// canonical IDs of protocols they care about (e.g. to filter out their own
// protocol via ProtocolIDOf("bgp")).
func ProtocolIDOf(name string) (ProtocolID, bool) {
	mu.RLock()
	defer mu.RUnlock()
	id, ok := byName[name]
	return id, ok
}

// DrainDispositions returns a fresh slice of every registered protocol and its
// declared DrainDisposition, sorted alphabetically by Name. Diagnostic and
// startup path -- not on the per-event hot path.
func DrainDispositions() []ProtocolDisposition {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]ProtocolDisposition, 0, max(len(entries)-1, 0))
	for i := 1; i < len(entries); i++ {
		out = append(out, ProtocolDisposition{
			ID:          entries[i].id,
			Name:        entries[i].name,
			Disposition: entries[i].disposition,
		})
	}
	slices.SortFunc(out, func(a, b ProtocolDisposition) int {
		return cmp.Compare(a.Name, b.Name)
	})
	return out
}

// CheckDrainDispositions verifies that every registered protocol declares a
// valid DrainDisposition (DrainedBy or NoDrain). Returns nil when all are
// valid, or an error naming every registered protocol that lacks one.
func CheckDrainDispositions() error {
	var missing []string
	for _, entry := range DrainDispositions() {
		if !entry.Disposition.IsValid() {
			missing = append(missing, entry.Name)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return errors.New("redistevents protocols with no drain disposition: " + strings.Join(missing, ", "))
}

// WouldLoop reports whether redistributing a route from the source protocol
// into the dest protocol would form a loop. It is the single definition of the
// redistribution loop invariant -- "a protocol's routes must never be
// redistributed back into itself" -- and returns true iff the two canonical
// protocol names are equal. All three guard sites call it: the config
// evaluator's ImportRule.Accept, the egress fan-out's per-consumer skip, and
// the late-join replay's whole-batch drop.
//
// Name-keyed BY DESIGN -- it compares protocol NAMES, not ProtocolIDs. The
// config evaluator must reject origin==importing even for source names that are
// never registered as producers (config-only names), so an ID-keyed predicate
// would fail-open for them. The registry is a bijection (RegisterProtocol
// allocates a fresh ProtocolID per name), so for any registered protocol
// name-equality is exactly the ID-equality the runtime guards previously used;
// both runtime guards already resolve the source name via
// ProtocolName(b.Protocol) before calling this, so name-keying adds no lookup.
// Do NOT "optimize" this to compare ProtocolIDs -- that regresses the config
// evaluator for unregistered names.
func WouldLoop(source, dest string) bool {
	return source == dest
}

// ResetForTest clears the registry. Tests call this to start from a clean
// slate. NOT for production use.
func ResetForTest() {
	mu.Lock()
	defer mu.Unlock()
	entries = []protocolEntry{{}}
	byName = map[string]ProtocolID{}
}

// PreserveForTest returns an idempotent restoration of the entire registry.
// Tests register its result as cleanup before creating registry-owning workers.
// NOT for production use.
func PreserveForTest() func() {
	mu.RLock()
	preservedEntries := slices.Clone(entries)
	preservedNames := maps.Clone(byName)
	mu.RUnlock()
	return sync.OnceFunc(func() {
		mu.Lock()
		defer mu.Unlock()
		entries = preservedEntries
		byName = preservedNames
	})
}
