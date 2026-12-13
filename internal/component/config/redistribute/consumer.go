// Design: docs/architecture/config/yang-config-design.md -- redistribution consumer registry
// Design: docs/architecture/core-design.md -- redistribution consumer registry

package redistribute

import (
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

// ErrConsumerConflict is returned when a consumer name is re-registered.
var ErrConsumerConflict = errors.New("redistribute: consumer already registered")

// RedistConsumer is the interface that destination protocols implement to receive
// redistributed routes. Each protocol registers one consumer at startup.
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
// Zero SourceInstance and Table are explicit aggregate/native-table values.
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
	consumers  = map[string]RedistConsumer{}
	// observer is notified after a consumer becomes visible in the registry.
	// One slot, replaced rather than appended. The redistribute orchestrator is
	// the one dispatcher, and an SDK reconnect re-runs its startup, so
	// appending would leave a handler for a dead engine behind.
	observer atomic.Pointer[func(string)]
)

// SetConsumerObserver installs the function notified after a consumer becomes
// visible in this registry, and replaces any function installed before.
//
// It exists because a consumer that registers after a producer emitted holds
// nothing. The dispatcher reads this registry live at event time, so a batch
// emitted one moment earlier reached every consumer except this one. No stage
// of the chain can tell that from a batch nobody wanted. The observer is what
// lets the dispatcher ask the producers to say it again.
//
// The registry stays protocol-agnostic: it hands out a name, and what a replay
// means is the dispatcher's to decide.
//
// The observer runs on the registering goroutine, AFTER the write and OUTSIDE
// the registry lock, so it MAY call back into LookupConsumer and ConsumerNames.
// A nil fn clears it.
func SetConsumerObserver(fn func(name string)) {
	if fn == nil {
		observer.Store(nil)
		return
	}
	observer.Store(&fn)
}

// announceConsumer runs the observer for a name that has just become visible.
// The caller MUST NOT hold consumerMu: the observer reads this registry back.
func announceConsumer(name string) {
	fn := observer.Load()
	if fn == nil {
		return
	}
	(*fn)(name)
}

// RegisterConsumer adds a redistribution consumer to the registry.
// Re-registration with the same name is rejected.
func RegisterConsumer(c RedistConsumer) error {
	consumerMu.Lock()
	name := c.Name()
	if _, ok := consumers[name]; ok {
		consumerMu.Unlock()
		return fmt.Errorf("%w: %q", ErrConsumerConflict, name)
	}
	consumers[name] = c
	consumerMu.Unlock()

	slog.Debug("redistribute consumer registered", "name", name)
	announceConsumer(name)
	return nil
}

// ReregisterConsumer installs c under its name, replacing any consumer already
// registered under that name. Unlike RegisterConsumer it never returns
// ErrConsumerConflict: it is the idempotent rewire path for a destination
// protocol whose engine instance is recreated (e.g. an SDK reconnect re-fires
// OnStarted). Without it, the second RegisterConsumer would fail and
// redistribution into that protocol would silently stop for the new instance.
// Returns true when an existing consumer was replaced (informational; callers
// may log the rewire).
func ReregisterConsumer(c RedistConsumer) (replaced bool) {
	consumerMu.Lock()
	name := c.Name()
	_, replaced = consumers[name]
	consumers[name] = c
	consumerMu.Unlock()

	if replaced {
		slog.Debug("redistribute consumer re-registered", "name", name)
	} else {
		slog.Debug("redistribute consumer registered", "name", name)
	}
	announceConsumer(name)
	return replaced
}

// LookupConsumer returns the consumer for the given destination protocol name.
func LookupConsumer(name string) (RedistConsumer, bool) {
	consumerMu.RLock()
	defer consumerMu.RUnlock()
	c, ok := consumers[name]
	return c, ok
}

// ResetConsumersForTest clears the consumer registry and its observer. Test use
// only. The observer is cleared with the map because a test that installed one
// would otherwise see the next test's registrations.
func ResetConsumersForTest() {
	consumerMu.Lock()
	consumers = map[string]RedistConsumer{}
	consumerMu.Unlock()
	observer.Store(nil)
}

// ConsumerNames returns all registered consumer names in sorted order.
func ConsumerNames() []string {
	consumerMu.RLock()
	defer consumerMu.RUnlock()
	names := make([]string, 0, len(consumers))
	for n := range consumers {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}
