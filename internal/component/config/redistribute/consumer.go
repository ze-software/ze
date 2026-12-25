// Design: docs/architecture/config/yang-config-design.md -- redistribution consumer registry
// Design: docs/architecture/core-design.md -- redistribution consumer registry

package redistribute

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
)

// ErrConsumerConflict is returned when a consumer name is re-registered in the
// same table.
var ErrConsumerConflict = errors.New("redistribute: consumer already registered")

// ErrConsumerNoTable is returned when a consumer is registered with table 0,
// which names no routing table. The main table is 254.
var ErrConsumerNoTable = errors.New("redistribute: consumer registered with no routing table")

// RedistConsumer is the interface that destination protocols implement to receive
// redistributed routes. Each protocol registers one consumer at startup for each
// routing table it runs in, and that consumer receives the routes of its table.
//
// WithdrawRoute answers nil when the consumer confirmed the removal, held
// nothing for it to remove, or refused it for a reason a retry would meet the
// same way (it logs that refusal itself). Any other answer is the reason it
// could not confirm: the orchestrator then keeps the contribution held at this
// same consumer instance and withdraws it there again on a later trigger, so a
// consumer MUST NOT answer nil for a removal a retry could still complete.
type RedistConsumer interface {
	Name() string
	InjectRoute(ctx context.Context, fam family.Family, entry RouteEntry)
	WithdrawRoute(ctx context.Context, fam family.Family, removal RouteRemoval) error
}

// RouteRemoval identifies the accepted source contribution being removed.
// Zero SourceInstance is the explicit aggregate. Table is the number of the
// routing table of the route, 254 for the main table, and is never zero.
// Prefix-only protocols use Prefix; BGP MUST match all original source fields.
type RouteRemoval struct {
	Prefix         string
	Source         string
	Protocol       redistevents.ProtocolID
	SourceInstance uint32
	Table          uint32
}

// RouteEntry carries the fields needed to inject a redistributed route.
type RouteEntry struct {
	Prefix  string
	NextHop string
	// Source is the originating source name ("connected", "static", "bgp", ...)
	// the orchestrator resolved from the producing protocol. It is informational
	// for consumers that label by source (e.g. the IS-IS consumer's
	// ze_isis_redist_injected_total{source}); the BGP consumer ignores it. Empty
	// when the orchestrator could not resolve a name. Adding it is additive: it
	// does not change the RedistConsumer interface signature.
	Source string
	// Producer facts survive import-policy transforms without becoming wire MED.
	Protocol redistevents.ProtocolID `json:"protocol"`
	// SourceInstance is the producer's contribution to this native prefix;
	// zero is an explicit aggregate rather than a missing instance.
	SourceInstance uint32 `json:"source-instance"`
	// SourceMetric is captured before import transforms; Metric is wire MED.
	SourceMetric uint32 `json:"source-metric"`
	// AdmissionGeneration is the accepting evaluator generation, including zero.
	AdmissionGeneration uint64 `json:"admission-generation"`
	Table               uint32 `json:"table"`
	// HasDistanceOverride preserves a configured distance of zero.
	DistanceOverride    uint8 `json:"distance-override"`
	HasDistanceOverride bool  `json:"has-distance-override"`
	// Peer is the single peer selector for a targeted inject, used by the BGP
	// consumer's replay-on-peer-up path: the orchestrator sets it to the address
	// of the newly-established peer so a replayed route reaches only that peer.
	// Empty means the normal fan-out to all peers ("*"). Consumers that inject
	// into a flooded/synchronized DB (OSPF/ISIS) ignore it. Additive: it does
	// not change the RedistConsumer interface signature.
	Peer string
	// OriginASN, when nonzero, is the origin AS the route carries as a
	// single-ASN AS_PATH. The BGP consumer emits `origin igp origin-as
	// <OriginASN>`; consumers that inject into a link-state DB ignore it.
	// Additive: it does not change the RedistConsumer interface signature.
	OriginASN uint32
	// Community, when non-nil, is the standard BGP community list (each packed
	// asn<<16|value) the route carries. The BGP consumer emits
	// `community [ ... ]`; other consumers ignore it. Additive.
	Community []uint32
	// Tag is the route's own opaque 32-bit tag, forwarded verbatim from
	// redistevents.RouteChangeEntry.Tag. The OSPF consumer writes it into the
	// External Route Tag of the AS-External-LSA it originates (RFC 2328 Appendix
	// A.4.5); the BGP and IS-IS consumers ignore it. Zero means the route carries
	// no tag. Additive: it does not change the RedistConsumer interface signature.
	Tag uint32
	// Metric is the metric the redistribute import chain's `set metric` gave
	// the route, valid only when HasMetric is true. HasMetric false means no
	// filter set one: the route's own metric (Route.Metric) is then a
	// producer's figure, and the BGP consumer sends no MULTI_EXIT_DISC for it.
	// The BGP consumer emits a set metric as MULTI_EXIT_DISC; the link-state
	// consumers judge Route instead.
	Metric    uint32
	HasMetric bool
	// Route is the typed view of this route that the redistribute import chain
	// judged, with that chain's sets applied. A consumer's export chain judges
	// it (`isis filter export`, `ospf filter export`); the BGP consumer ignores it.
	Route ribpolicy.Route
}

var (
	consumerMu sync.RWMutex
	consumers  = map[ConsumerKey]RedistConsumer{}
	// observer is notified after a consumer becomes visible in the registry.
	// One slot, replaced rather than appended. The redistribute orchestrator is
	// the one dispatcher, and an SDK reconnect re-runs its startup, so
	// appending would leave a handler for a dead engine behind.
	observer atomic.Pointer[func(uint32, string)]
)

// ConsumerKey names one registered consumer. Two consumers of one protocol, one
// in each of two routing tables, are two entries: a route of one table is never
// offered to the consumer of the other.
type ConsumerKey struct {
	// Table is the number of the routing table, 254 for the main table.
	Table uint32
	// Name is the destination protocol.
	Name string
}

// SetConsumerObserver installs the function notified after a consumer becomes
// visible in this registry, and replaces any function installed before.
//
// It exists because a consumer that registers after a producer emitted holds
// nothing. The dispatcher reads this registry live at event time, so a batch
// emitted one moment earlier reached every consumer except this one. No stage
// of the chain can tell that from a batch nobody wanted. The observer is what
// lets the dispatcher ask the producers to say it again.
//
// The registry stays protocol-agnostic: it hands out a table and a name, and what
// a replay means is the dispatcher's to decide.
//
// The observer runs on the registering goroutine, AFTER the write and OUTSIDE
// the registry lock, so it MAY call back into LookupConsumer and ConsumerKeys.
// A nil fn clears it.
func SetConsumerObserver(fn func(table uint32, name string)) {
	if fn == nil {
		observer.Store(nil)
		return
	}
	observer.Store(&fn)
}

// announceConsumer runs the observer for a consumer that has just become visible.
// The caller MUST NOT hold consumerMu: the observer reads this registry back.
func announceConsumer(key ConsumerKey) {
	fn := observer.Load()
	if fn == nil {
		return
	}
	(*fn)(key.Table, key.Name)
}

// RegisterConsumer adds the consumer c of the routing table to the registry.
// Re-registration with the same name in the same table is rejected, and so is
// table 0, which names no table.
func RegisterConsumer(table uint32, c RedistConsumer) error {
	key := ConsumerKey{Table: table, Name: c.Name()}
	if key.Table == 0 {
		return fmt.Errorf("%w: %q", ErrConsumerNoTable, key.Name)
	}
	consumerMu.Lock()
	if _, ok := consumers[key]; ok {
		consumerMu.Unlock()
		return fmt.Errorf("%w: %q in table %d", ErrConsumerConflict, key.Name, key.Table)
	}
	consumers[key] = c
	consumerMu.Unlock()

	slog.Debug("redistribute consumer registered", "name", key.Name, "table", key.Table)
	announceConsumer(key)
	return nil
}

// ReregisterConsumer installs c under its name in the routing table, replacing any
// consumer already registered under that name in that table. The caller MUST name
// a table: table 0 names none, and it panics. Unlike RegisterConsumer it never returns
// ErrConsumerConflict: it is the idempotent rewire path for a destination
// protocol whose engine instance is recreated (e.g. an SDK reconnect re-fires
// OnStarted). Without it, the second RegisterConsumer would fail and
// redistribution into that protocol would silently stop for the new instance.
// Returns true when an existing consumer was replaced (informational; callers
// may log the rewire).
func ReregisterConsumer(table uint32, c RedistConsumer) (replaced bool) {
	key := ConsumerKey{Table: table, Name: c.Name()}
	if key.Table == 0 {
		panic("BUG: redistribute: consumer " + key.Name + " registered with no routing table")
	}
	consumerMu.Lock()
	_, replaced = consumers[key]
	consumers[key] = c
	consumerMu.Unlock()

	if replaced {
		slog.Debug("redistribute consumer re-registered", "name", key.Name, "table", key.Table)
	} else {
		slog.Debug("redistribute consumer registered", "name", key.Name, "table", key.Table)
	}
	announceConsumer(key)
	return replaced
}

// UnregisterConsumer removes c from the routing table's consumer registry only
// when c is the exact consumer instance currently registered under (table,
// c.Name()). A closing or stale VRF consumer therefore never drops a newer
// replacement already installed under the same key. Returns true when c was
// removed, and false when c is nil, table is 0, or another consumer (or none)
// is registered under that key.
func UnregisterConsumer(table uint32, c RedistConsumer) bool {
	if c == nil {
		return false
	}
	if table == 0 {
		return false
	}
	key := ConsumerKey{Table: table, Name: c.Name()}
	consumerMu.Lock()
	existing, ok := consumers[key]
	if !ok {
		consumerMu.Unlock()
		return false
	}
	if existing != c {
		consumerMu.Unlock()
		return false
	}
	delete(consumers, key)
	consumerMu.Unlock()

	slog.Debug("redistribute consumer unregistered", "name", key.Name, "table", key.Table)
	return true
}

// LookupConsumer returns the consumer of the given destination protocol name in
// the routing table.
func LookupConsumer(table uint32, name string) (RedistConsumer, bool) {
	consumerMu.RLock()
	defer consumerMu.RUnlock()
	c, ok := consumers[ConsumerKey{Table: table, Name: name}]
	return c, ok
}

// ResetConsumersForTest clears the consumer registry and its observer. Test use
// only. The observer is cleared with the map because a test that installed one
// would otherwise see the next test's registrations.
func ResetConsumersForTest() {
	consumerMu.Lock()
	consumers = map[ConsumerKey]RedistConsumer{}
	consumerMu.Unlock()
	observer.Store(nil)
}

// ConsumerKeys returns the table and the name of every registered consumer,
// sorted by table and then by name.
func ConsumerKeys() []ConsumerKey {
	consumerMu.RLock()
	defer consumerMu.RUnlock()
	keys := make([]ConsumerKey, 0, len(consumers))
	for k := range consumers {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b ConsumerKey) int {
		if c := cmp.Compare(a.Table, b.Table); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return keys
}
