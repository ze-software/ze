// Design: docs/architecture/api/process-protocol.md — plugin process management
// Overview: register.go — RPC registration hub
// Related: engine_event.go — engine-side stream pub/sub, parallel registry to SubscriptionManager

package server

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	errMissingPluginName = errors.New("missing plugin name")
	errMissingNamespace  = errors.New("missing namespace")
	errMissingEventType  = errors.New("missing event type")
	errEmptyPeerSelector = errors.New("empty peer selector")
)

// Subscribe/unsubscribe handlers are in component/cmd/subscribe/subscribe.go.

// The leaves of the subscription grammar, as ze-cli-subscribe-cmd declares
// them for both request subscribe and request unsubscribe. The plugin leaf is
// cmdPlugin (handler.go).
const (
	kwPeer        = "peer"
	kwEvent       = "event"
	kwDirection   = "direction"
	leafNamespace = "namespace"
	nsBGP         = "bgp"
)

// subscriptionUsage is the grammar the leaves above state, in typed order.
const subscriptionUsage = "[peer <selector> | plugin <name>] [<namespace>] event <type> [direction received|sent|both]"

// Subscription represents an event subscription.
type Subscription struct {
	Namespace    events.NamespaceID // compact ID assigned at registration time
	EventType    events.EventTypeID // compact ID assigned at registration time
	Direction    events.Direction   // typed enum (DirReceived, DirSent, DirBoth)
	PeerFilter   *PeerFilter        // nil = all peers
	PluginFilter string             // plugin name filter (empty = all)
	// Runtime marks a subscription an operator made against a RUNNING daemon
	// with `request subscribe`, rather than one a plugin declared at ready. It
	// is a live capability addition inside the peer's configured receive grant;
	// it never widens that grant. The next config apply discards it
	// (Server.DiscardRuntimeSubscriptions, which only a config apply calls; a
	// peer joining or leaving republishes the index and leaves this standing).
	// The config is durable truth, so a runtime change must not survive a reload,
	// which would make the config document a lie about what the daemon does.
	Runtime bool
}

// PeerFilter specifies which peers to filter.
type PeerFilter struct {
	Selector string // "*", "10.0.0.1", "!10.0.0.1", "my-peer", "!my-peer"
}

// Matches returns true if the peer matches this filter.
// Matches against both the peer address (IP) and peer name.
func (pf *PeerFilter) Matches(peerAddr, peerName string) bool {
	if pf.Selector == "*" {
		return true
	}
	if pf.Selector != "" && pf.Selector[0] == '!' {
		// Exclusion: reject if either address or name matches the excluded value.
		excluded := pf.Selector[1:]
		return peerAddr != excluded && peerName != excluded
	}
	return peerAddr == pf.Selector || peerName == pf.Selector
}

// Matches returns true if this subscription matches the event.
// peerAddr is the peer's IP address; peerName is the configured peer name (may be empty).
func (s *Subscription) Matches(ns events.NamespaceID, et events.EventTypeID, dir events.Direction, peerAddr, peerName string) bool {
	if !s.matchesEvent(ns, et, dir) {
		return false
	}
	if s.PeerFilter != nil {
		if !s.PeerFilter.Matches(peerAddr, peerName) {
			return false
		}
	}
	return true
}

// matchesEvent reports whether this subscription selects the event type and
// direction, leaving the peer out. A monitor client reads it alone, because
// it narrows peers by its own selector (MonitorClient.wants).
func (s *Subscription) matchesEvent(ns events.NamespaceID, et events.EventTypeID, dir events.Direction) bool {
	if s.Namespace != ns {
		return false
	}
	if s.EventType != et {
		return false
	}
	if dir != events.DirUnspecified && s.Direction != events.DirBoth && s.Direction != dir {
		return false
	}
	return true
}

// Equals returns true if two subscriptions are identical.
func (s *Subscription) Equals(other *Subscription) bool {
	if s.Namespace != other.Namespace || s.EventType != other.EventType || s.Direction != other.Direction {
		return false
	}
	if s.PluginFilter != other.PluginFilter {
		return false
	}
	if (s.PeerFilter == nil) != (other.PeerFilter == nil) {
		return false
	}
	if s.PeerFilter != nil && s.PeerFilter.Selector != other.PeerFilter.Selector {
		return false
	}
	return true
}

// SubscriptionManager tracks subscriptions per process.
type SubscriptionManager struct {
	mu            sync.RWMutex
	subscriptions map[*process.Process][]*Subscription
	// runtime counts the live overrides the map holds, so a config apply can
	// avoid locking and scanning the subscription map when there is nothing
	// temporary to discard.
	runtime atomic.Int64
}

// newSubscriptionManager creates a new subscription manager.
func newSubscriptionManager() *SubscriptionManager {
	return &SubscriptionManager{
		subscriptions: make(map[*process.Process][]*Subscription),
	}
}

// Add adds a subscription for a process.
func (sm *SubscriptionManager) Add(proc *process.Process, sub *Subscription) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.subscriptions[proc] = append(sm.subscriptions[proc], sub)
	if sub.Runtime {
		sm.runtime.Add(1)
	}
}

// Remove removes a subscription for a process.
// Returns true if the subscription was found and removed.
func (sm *SubscriptionManager) Remove(proc *process.Process, sub *Subscription) bool {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	subs := sm.subscriptions[proc]
	for i, s := range subs {
		if s.Equals(sub) {
			// The STORED subscription says whether an override is going, not
			// the one the command parsed: `request unsubscribe` produces the
			// same shape whichever half it removes.
			if s.Runtime {
				sm.runtime.Add(-1)
			}
			sm.subscriptions[proc] = append(subs[:i], subs[i+1:]...)
			return true
		}
	}
	return false
}

// hasRuntimeOverride reports whether any live override exists. One atomic load
// keeps the usual config-apply path out of the subscription map.
func (sm *SubscriptionManager) hasRuntimeOverride() bool {
	return sm.runtime.Load() > 0
}

// clearRuntimeOverrides drops every live override. A config apply rebuilds the
// durable truth, and an override that survived it would make the config
// document a lie about what the daemon delivers.
func (sm *SubscriptionManager) clearRuntimeOverrides() {
	if !sm.hasRuntimeOverride() {
		return
	}
	sm.mu.Lock()
	defer sm.mu.Unlock()
	for proc, subs := range sm.subscriptions {
		kept := subs[:0]
		for _, sub := range subs {
			if !sub.Runtime {
				kept = append(kept, sub)
			}
		}
		sm.subscriptions[proc] = kept
	}
	sm.runtime.Store(0)
}

// processNamed returns the running process registered under one plugin name,
// or nil when no process of that name has subscribed to anything. The name is
// the endpoint name an operator configures under `bus { endpoint <name> { ... } }`.
func (sm *SubscriptionManager) processNamed(name string) *process.Process {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	for proc := range sm.subscriptions {
		if proc.Name() == name {
			return proc
		}
	}
	return nil
}

// declaredDirection reports whether a process declared one event type for one
// peer, and in which direction. Directions union: a plugin declaring the type
// twice gets the wider of the two.
func (sm *SubscriptionManager) declaredDirection(proc *process.Process, ns events.NamespaceID, et events.EventTypeID, peerAddr, peerName string) (bool, events.Direction) {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	found := false
	dir := events.DirUnspecified
	for _, sub := range sm.subscriptions[proc] {
		if sub.Namespace != ns || sub.EventType != et {
			continue
		}
		if sub.PeerFilter != nil && !sub.PeerFilter.Matches(peerAddr, peerName) {
			continue
		}
		if !found {
			found, dir = true, sub.Direction
			continue
		}
		if dir != sub.Direction {
			dir = events.DirBoth
		}
	}
	return found, dir
}

// declaredTypes returns every event type a process declared for one peer.
func (sm *SubscriptionManager) declaredTypes(proc *process.Process, ns events.NamespaceID, peerAddr, peerName string) []events.EventTypeID {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	var out []events.EventTypeID
	for _, sub := range sm.subscriptions[proc] {
		if sub.Namespace != ns {
			continue
		}
		if sub.PeerFilter != nil && !sub.PeerFilter.Matches(peerAddr, peerName) {
			continue
		}
		if !slices.Contains(out, sub.EventType) {
			out = append(out, sub.EventType)
		}
	}
	return out
}

// declaredUnattached returns the names of the processes that declared at least
// one subscription in ns and are not in attached.
//
// It answers the one question the per-edge report cannot: a process no peer
// attaches has NO edge, so every loop over the index skips it and the operator
// is told nothing while the program receives nothing. Sorted, so the report is
// stable for a reader and for a test.
func (sm *SubscriptionManager) declaredUnattached(ns events.NamespaceID, attached map[string]struct{}, only *process.Process) []string {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	var out []string
	for proc, subs := range sm.subscriptions {
		if only != nil && proc != only {
			continue
		}
		if _, ok := attached[proc.Name()]; ok {
			continue
		}
		for _, sub := range subs {
			if sub.Namespace == ns {
				out = append(out, proc.Name())
				break
			}
		}
	}
	slices.Sort(out)
	return out
}

// Count returns the number of subscriptions for a process.
func (sm *SubscriptionManager) Count(proc *process.Process) int {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	return len(sm.subscriptions[proc])
}

// clearProcess removes all subscriptions for a process.
func (sm *SubscriptionManager) clearProcess(proc *process.Process) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	for _, sub := range sm.subscriptions[proc] {
		if sub.Runtime {
			sm.runtime.Add(-1)
		}
	}
	delete(sm.subscriptions, proc)
}

// getMatching returns all processes with subscriptions matching the event.
// peerName is the configured peer name (may be empty for non-BGP events or emit-event RPCs).
func (sm *SubscriptionManager) getMatching(ns events.NamespaceID, et events.EventTypeID, dir events.Direction, peerAddr, peerName string) []*process.Process {
	sm.mu.RLock()
	defer sm.mu.RUnlock()

	var result []*process.Process
	for proc, subs := range sm.subscriptions {
		for _, sub := range subs {
			if sub.Matches(ns, et, dir, peerAddr, peerName) {
				result = append(result, proc)
				break // Only add proc once, even if multiple subs match
			}
		}
	}
	return result
}

// ParseSubscription builds the subscription a subscribe or unsubscribe command
// asks for from the leaves the command model bound (ze-cli-subscribe-cmd):
// [peer <sel> | plugin <name>] [<namespace>] event <type> [direction
// received|sent|both]. The namespace defaults to bgp when peer is given.
//
// It reads those leaves and no other word. The namespace is the one leaf a
// word fills without its keyword, so a second such word cannot be placed and
// is refused here, for a caller that reached the handler without the
// dispatcher's judgment of the words past the declared grammar.
func ParseSubscription(validated command.ValidatedArgs) (*Subscription, error) {
	sub := &Subscription{
		Direction: events.DirBoth,
	}

	peerSelector, peerTyped := validated.Value(kwPeer)
	pluginName, pluginTyped := validated.Value(cmdPlugin)
	if peerTyped {
		if pluginTyped {
			return nil, opererr.New("a subscription takes peer or plugin, not both",
				"peer restricts it to BGP peers and plugin to the events one plugin emits, and one subscription has one source",
				"request subscribe "+subscriptionUsage)
		}
		matched, err := subscriptionPeerSelector(peerSelector)
		if err != nil {
			return nil, err
		}
		sub.PeerFilter = &PeerFilter{Selector: matched}
	}
	if pluginTyped {
		if pluginName == "" {
			return nil, errMissingPluginName
		}
		sub.PluginFilter = pluginName
	}

	ns, namespaceTyped, err := subscriptionNamespace(validated)
	if err != nil {
		return nil, err
	}
	if !namespaceTyped {
		if !peerTyped {
			return nil, errMissingNamespace
		}
		ns = nsBGP
	}
	if !events.IsValidNamespace(ns) {
		return nil, fmt.Errorf("invalid namespace: %s (valid: %s)", ns, events.ValidNamespaceNames())
	}
	sub.Namespace = events.LookupNamespaceID(ns)

	eventType, eventTyped := validated.Value(kwEvent)
	if !eventTyped {
		return nil, errMissingEventType
	}
	if err := validateEventType(ns, eventType); err != nil {
		return nil, err
	}
	sub.EventType = events.LookupEventTypeID(eventType)

	if dir, directionTyped := validated.Value(kwDirection); directionTyped {
		switch dir {
		case events.DirectionReceived, events.DirectionSent, events.DirectionBoth:
			sub.Direction = events.ParseDirection(dir)
		default:
			return nil, fmt.Errorf("invalid direction: %s (valid: received, sent, both)", dir)
		}
	}

	return sub, nil
}

// subscriptionNamespace answers the namespace leaf: typed after its keyword,
// or else the one word no keyword took. typed is false when neither holds one.
// A word beside a keyed namespace, or a second bare word, is a word the
// grammar does not declare, and is refused.
func subscriptionNamespace(validated command.ValidatedArgs) (ns string, typed bool, err error) {
	bare := validated.PositionalTokens()
	ns, typed = validated.Keyed(leafNamespace)
	if !typed && len(bare) > 0 {
		ns, typed, bare = bare[0], true, bare[1:]
	}
	if len(bare) == 0 {
		return ns, typed, nil
	}
	var problem textbuf.Buffer
	problem.Str("unexpected word ").Quoted(bare[0]).Str(" in a subscription")
	return "", false, opererr.New(problem.String(),
		"only the namespace stands without a keyword, and every other value follows its own keyword",
		"request subscribe "+subscriptionUsage)
}

// subscriptionPeerSelector judges the peer selector of a subscription and
// returns the literal PeerFilter.Matches compares. A subscription matches an
// event by its peer's address or name alone, so it takes `*`, one address or
// one peer name, each optionally after `!`. A list, an `as<N>` and a glob
// parse as selectors (selector.Parse) but name peers by what an event's
// address and name cannot answer: kept as a literal, they matched no event
// and the subscription stayed silent, so they are refused with the command
// that does select by them. An address is kept as netip.Addr prints it, the
// form the event carries.
func subscriptionPeerSelector(value string) (string, error) {
	if value == "" {
		return "", errEmptyPeerSelector
	}
	parsed, err := selector.Parse(value)
	if err != nil {
		return "", opererr.Wrap(err, "peer selector "+value+" is not a peer selector",
			"a subscription takes *, one peer address or one peer name, each optionally after !",
			"request subscribe "+subscriptionUsage)
	}
	switch parsed.SelectorKind() {
	case selector.KindAll:
		return "*", nil
	case selector.KindAddr:
		return excludedSelector(parsed.IsExclude(), parsed.IP().String()), nil
	case selector.KindName:
		return excludedSelector(parsed.IsExclude(), parsed.NameValue()), nil
	case selector.KindAddrs, selector.KindASN, selector.KindGlob:
		return "", opererr.New("peer selector "+value+" names peers by a list, an AS or a glob, which a subscription cannot match",
			"a subscription matches each event by its peer's address or name alone, so this selector would match no event and the subscription would stay silent",
			"subscribe once per peer (request subscribe peer <address or name> event <type>), or watch the peers it selects: monitor bgp | limit peer "+value)
	}
	// The selector kinds are open to a later addition; one this function does
	// not name would reach PeerFilter as a literal it never matches.
	return "", opererr.New("peer selector "+value+" is a kind of selector a subscription does not know",
		"a subscription matches each event by its peer's address or name alone",
		"request subscribe "+subscriptionUsage)
}

// excludedSelector returns the PeerFilter literal for one address or name,
// with the exclusion prefix when the selector carried one.
func excludedSelector(exclude bool, peer string) string {
	if exclude {
		return "!" + peer
	}
	return peer
}

// validateEventType validates an event type for a namespace.
// Both namespaces and event types are derived from events.ValidEvents.
func validateEventType(namespace, eventType string) error {
	if !events.IsValidNamespace(namespace) {
		return fmt.Errorf("invalid namespace: %s (valid: %s)", namespace, events.ValidNamespaceNames())
	}
	if !events.IsValidEvent(namespace, eventType) {
		return fmt.Errorf("invalid %s event type: %s (valid: %s)", namespace, eventType, events.ValidEventNames(namespace))
	}
	return nil
}
