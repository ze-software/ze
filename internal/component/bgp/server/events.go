// Design: docs/architecture/core-design.md — BGP event delivery to plugins
// Overview: event_dispatcher.go — EventDispatcher type that calls these functions
//
// Package server provides BGP-specific event delivery for the plugin server.
// These functions implement BGP protocol event dispatch, keeping BGP protocol
// knowledge out of the generic plugin infrastructure.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/diagnostic"

	"github.com/ze-software/ze/internal/component/bgp/format"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
)

// logger is the bgp.server subsystem logger.
var logger = slogutil.LazyLogger("bgp.server")

// eorEventBus holds the EventBus reference for EOR notifications.
// Set by EventDispatcher.SetEventBus(). Package-level to avoid threading
// through the onMessageReceived → onEORReceived call chain.
var eorEventBus ze.EventBus //nolint:gochecknoglobals // EventBus reference set once at startup

// bgpEventIDs caches typed IDs for the BGP namespace so hot-path event
// delivery avoids per-call string-to-ID lookups and mutex acquisition.
// Populated once on first use (after init() has registered all events).
var bgpEventIDs struct { //nolint:gochecknoglobals // cached IDs populated once at first use
	once      sync.Once
	namespace events.NamespaceID
	kinds     [rpc.EventKindCount]events.EventTypeID
}

func initBGPEventIDs() {
	bgpEventIDs.once.Do(func() {
		bgpEventIDs.namespace = events.LookupNamespaceID(bgpevents.Namespace)
		for k := rpc.EventKindUpdate; k < rpc.EventKindCount; k++ {
			bgpEventIDs.kinds[k] = events.LookupEventTypeID(k.String())
		}
	})
}

func bgpNS() events.NamespaceID {
	initBGPEventIDs()
	return bgpEventIDs.namespace
}

func eventKindToID(k rpc.EventKind) events.EventTypeID {
	initBGPEventIDs()
	return bgpEventIDs.kinds[k]
}

func rpcDirToDir(d rpc.MessageDirection) events.Direction {
	switch d {
	case rpc.DirectionSent:
		return events.DirSent
	case rpc.DirectionReceived:
		return events.DirReceived
	case rpc.DirectionUnspecified:
		return events.DirUnspecified
	default:
		panic("BUG: invalid raw message direction")
	}
}

type cacheDeliveryScratch struct {
	ids   []uint64
	names []string
}

var cacheDeliveryScratchPool = sync.Pool{ //nolint:gochecknoglobals // Reusable scratch avoids per-UPDATE slice escapes on interface dispatch.
	New: func() any {
		return &cacheDeliveryScratch{
			ids:   make([]uint64, 0, 64),
			names: make([]string, 0, 8),
		}
	},
}

func getCacheDeliveryScratch() *cacheDeliveryScratch {
	if s, ok := cacheDeliveryScratchPool.Get().(*cacheDeliveryScratch); ok && s != nil {
		s.ids = s.ids[:0]
		s.names = s.names[:0]
		return s
	}
	return &cacheDeliveryScratch{
		ids:   make([]uint64, 0, 64),
		names: make([]string, 0, 8),
	}
}

func putCacheDeliveryScratch(s *cacheDeliveryScratch) {
	if s == nil {
		return
	}
	clear(s.names)
	s.ids = s.ids[:0]
	s.names = s.names[:0]
	cacheDeliveryScratchPool.Put(s)
}

type sameCacheTracker interface {
	SameCacheTracker(other bgptypes.CacheDeliveryTracker) bool
}

// reserveSingleCacheDeliveries reserves every cache consumer in procs for one
// retained UPDATE under a single cache mutex acquisition.
func reserveSingleCacheDeliveries(tracker bgptypes.CacheDeliveryTracker, id uint64, procs []*process.Process) {
	if tracker == nil {
		return
	}
	var first string
	count := 0
	for _, proc := range procs {
		if !proc.IsCacheConsumer() {
			continue
		}
		if count == 0 {
			first = proc.Name()
		}
		count++
	}
	if count == 0 {
		return
	}
	if count == 1 {
		tracker.NoteCacheDelivery(id, first, true)
		return
	}
	scratch := getCacheDeliveryScratch()
	scratch.ids = append(scratch.ids, id)
	for _, proc := range procs {
		if proc.IsCacheConsumer() {
			scratch.names = append(scratch.names, proc.Name())
		}
	}
	tracker.NoteCacheDeliveries(scratch.ids, scratch.names)
	putCacheDeliveryScratch(scratch)
}

// reserveBatchCacheDeliveries reserves every cache consumer in procs for all
// retained UPDATEs in msgs, grouping contiguous messages sharing the same
// CacheDeliveryTracker into one lock acquisition per tracker.
func reserveBatchCacheDeliveries(msgs []bgptypes.RawMessage, procs []*process.Process) {
	var first string
	consumerCount := 0
	for _, proc := range procs {
		if !proc.IsCacheConsumer() {
			continue
		}
		if consumerCount == 0 {
			first = proc.Name()
		}
		consumerCount++
	}
	if consumerCount == 0 {
		return
	}
	var scratch *cacheDeliveryScratch
	i := 0
	for i < len(msgs) {
		tracker := msgs[i].CacheDelivery
		if tracker == nil {
			i++
			continue
		}
		j := i + 1
		if checker, ok := tracker.(sameCacheTracker); ok {
			for j < len(msgs) && msgs[j].CacheDelivery != nil && checker.SameCacheTracker(msgs[j].CacheDelivery) {
				j++
			}
		}
		if j-i == 1 && consumerCount == 1 {
			tracker.NoteCacheDelivery(msgs[i].MessageID, first, true)
			i = j
			continue
		}
		if scratch == nil {
			scratch = getCacheDeliveryScratch()
			for _, proc := range procs {
				if proc.IsCacheConsumer() {
					scratch.names = append(scratch.names, proc.Name())
				}
			}
		}
		scratch.ids = scratch.ids[:0]
		for k := i; k < j; k++ {
			scratch.ids = append(scratch.ids, msgs[k].MessageID)
		}
		tracker.NoteCacheDeliveries(scratch.ids, scratch.names)
		i = j
	}
	putCacheDeliveryScratch(scratch)
}

// monitorFormatKey is the format+encoding cache key for CLI monitors (always json+parsed).
const monitorFormatKey = "parsed+json"

const (
	defaultNetworkInstance  = "default"
	omitInstanceCacheSuffix = "\x00omit-instance"
)

// normalizeEventNetworkInstance maps "" and "default" to "" so default-instance
// events leave StructuredEvent.NetworkInstance zero-valued (reflect.Value.IsZero).
func normalizeEventNetworkInstance(instance string) string {
	if instance == "" {
		return ""
	}
	if instance == defaultNetworkInstance {
		return ""
	}
	return instance
}

// procOmitInstance reports whether events formatted for proc must omit the
// network-instance field (true for VRF-pinned external endpoints receiving
// non-default peer events).
func procOmitInstance(proc *process.Process, peer *plugin.PeerInfo) bool {
	if peer == nil {
		return false
	}
	if normalizeEventNetworkInstance(peer.NetworkInstance) == "" {
		return false
	}
	return proc.NetworkInstance() != ""
}

// instanceFormatCacheKey incorporates omitInstance into the formatCache key.
// Unpinned and default-instance paths return baseKey unchanged with zero allocs.
func instanceFormatCacheKey(baseKey string, omitInstance bool) string {
	if omitInstance {
		return baseKey + omitInstanceCacheSuffix
	}
	return baseKey
}

// peerForFormatting returns peer unchanged when omitInstance is false, or a
// copy with NetworkInstance cleared when formatting for a VRF-pinned endpoint.
func peerForFormatting(peer *plugin.PeerInfo, omitInstance bool) *plugin.PeerInfo {
	if !omitInstance {
		return peer
	}
	omitted := *peer
	omitted.NetworkInstance = ""
	return &omitted
}

// getStructuredEvent returns a StructuredEvent from the pool with peer fields populated.
func getStructuredEvent(peer *plugin.PeerInfo, msg *bgptypes.RawMessage) *rpc.StructuredEvent {
	se := rpc.GetStructuredEvent()
	se.NetworkInstance = normalizeEventNetworkInstance(peer.NetworkInstance)
	se.PeerAddress = peer.AddrStr()
	se.PeerOwner = peer.PeerOwner
	se.ConnectionID = peer.ConnectionID
	se.PeerName = peer.Name
	se.PeerGroup = peer.GroupName
	se.PeerAS = peer.PeerAS
	se.LocalAS = peer.LocalAS
	se.RouterID = peer.RouterID
	se.RemoteRouterID = peer.RemoteRouterID
	se.LocalAddress = peer.LocalAddrStr()
	se.LocalPort = peer.LocalPort
	se.RemotePort = peer.RemotePort
	se.IsIBGP = peer.IsIBGP
	se.RSClient = peer.RSClient
	se.RouteReflectorClient = peer.RouteReflectorClient
	se.EventType = eventKindForMessage(msg)
	se.Direction = msg.Direction
	se.MessageID = msg.MessageID
	se.RawMessage = msg
	se.Meta = msg.Meta
	se.SourcePeerStr = msg.SourcePeerStr
	se.SourceID = msg.SourceID
	se.SourcePolicyEpoch = msg.SourcePolicyEpoch
	se.SourceReceipt = msg.SourceReceipt
	if msg.Type == msgtype.TypeUPDATE {
		if msg.Direction == rpc.DirectionSent {
			se.DestinationSession = peer.DestinationSession
		}
	}
	if msg.Type == msgtype.TypeROUTEREFRESH {
		se.DestinationSession = peer.DestinationSession
		se.SelectedDestination = peer.SelectedDestination
		se.RIBFromDisable = peer.RIBFromDisable
	}
	return se
}

// getStructuredStateEvent returns a StructuredEvent for a peer state change.
func getStructuredStateEvent(peer *plugin.PeerInfo, state rpc.SessionState, reason string, unheldRoles []string) *rpc.StructuredEvent {
	se := rpc.GetStructuredEvent()
	se.NetworkInstance = normalizeEventNetworkInstance(peer.NetworkInstance)
	se.UnheldRoles = unheldRoles
	se.PeerAddress = peer.AddrStr()
	se.PeerOwner = peer.PeerOwner
	se.ConnectionID = peer.ConnectionID
	se.PeerName = peer.Name
	se.PeerGroup = peer.GroupName
	se.PeerAS = peer.PeerAS
	se.LocalAS = peer.LocalAS
	se.RouterID = peer.RouterID
	se.RemoteRouterID = peer.RemoteRouterID
	se.LocalAddress = peer.LocalAddrStr()
	se.LocalPort = peer.LocalPort
	se.RemotePort = peer.RemotePort
	se.IsIBGP = peer.IsIBGP
	se.RSClient = peer.RSClient
	se.RouteReflectorClient = peer.RouteReflectorClient
	se.EventType = rpc.EventKindState
	se.State = state
	se.InitialReplay = peer.InitialReplay
	se.AttachedAfter = peer.AttachedAfter
	se.DestinationSession = peer.DestinationSession
	se.SelectedDestination = peer.SelectedDestination
	se.OrdinaryReplayOwned = peer.OrdinaryReplayOwned
	se.RIBFromDisable = peer.RIBFromDisable
	se.RIBToDisable = peer.RIBToDisable
	se.UpdateSendDenied = peer.UpdateSendDenied
	se.SessionGeneration = peer.SessionGeneration
	se.NegotiatedOnly = peer.NegotiatedOnly
	se.Reason = reason
	se.FSMEvent = peer.CloseFSMEvent
	return se
}

// formatCache is a stack-allocated cache for pre-formatted event outputs.
// Replaces make(map[string]string, 2) to avoid per-event map allocation.
// Eight slots cover format+encoding combinations multiplied by omitInstance
// and selected-destination state variants without heap spilling.
const formatCacheSlots = 8

type formatCache struct {
	keys   [formatCacheSlots]string
	values [formatCacheSlots]string
	n      int
}

// get returns the cached value for key, or empty string and false if not found.
func (c *formatCache) get(key string) (string, bool) {
	for i := range c.n {
		if c.keys[i] == key {
			return c.values[i], true
		}
	}
	return "", false
}

// set stores a key-value pair. If the cache is full, the entry is silently dropped
// (caller falls through to format on the spot -- correctness is preserved).
func (c *formatCache) set(key, value string) {
	if c.n < formatCacheSlots {
		c.keys[c.n] = key
		c.values[c.n] = value
		c.n++
	}
}

// reset clears the cache for reuse across batch iterations.
func (c *formatCache) reset() {
	for i := range c.n {
		c.keys[i] = ""
		c.values[i] = ""
	}
	c.n = 0
}

// onMessageReceived handles raw BGP messages from peers.
// Forwards to the processes this peer feeds: the ones its config attaches with
// a matching receive grant, that also subscribed to the event
// (pluginserver.Server.PeerScopedProcs).
// Returns the count of cache-consumer plugins that successfully received the event.
// Only plugins that declared cache-consumer: true during registration AND where
// delivery succeeded are counted. Non-cache-consumer plugins receive the event
// but are not counted (they don't participate in cache lifecycle tracking).
//
// For received UPDATEs, also checks for EOR markers (RFC 4724 Section 2) and
// fires a separate EventEOR to subscribers if detected.
//
// Delivery is parallel via long-lived per-process goroutines (see rules/goroutine-lifecycle.md).
// Events are enqueued to each process's delivery channel; no per-event goroutines are created.
// Format encoding is pre-computed once per distinct format mode.
func onMessageReceived(s *pluginserver.Server, encoder *format.JSONEncoder, peer *plugin.PeerInfo, msg bgptypes.RawMessage) int {
	if s.Context().Err() != nil {
		return 0 // Server shutting down, skip event delivery
	}

	eventType := eventKindForMessage(&msg)
	if eventType == rpc.EventKindUnspecified {
		logger().Debug("OnMessageReceived: unknown event type", "msgType", msg.Type)
		return 0
	}

	if msg.Direction != rpc.DirectionSent {
		msg.ReplayTransition = ""
		msg.ReplayPriorReceipt = 0
		msg.UndrainedAttrs = nil
	}

	peerAddr := peer.AddrStr()
	eventTypeStr := eventType.String()
	dirStr := msg.Direction.String()
	etID := eventKindToID(eventType)
	dirID := rpcDirToDir(msg.Direction)
	procs := s.PeerScopedProcsInInstance(normalizeEventNetworkInstance(peer.NetworkInstance), bgpNS(), etID, dirID, peerAddr, peer.Name)
	hasMonitors := s.Monitors().HasMonitors()
	if len(procs) == 0 && !hasMonitors {
		return 0
	}
	logger().Debug("OnMessageReceived", "peer", peerAddr, "event", eventTypeStr, "dir", dirStr, "count", len(procs))

	// Pre-format text for text/JSON consumers per distinct format+encoding key.
	// DirectBridge structured consumers skip text formatting entirely.
	// Stack-allocated cache avoids per-event map allocation.
	var fmtCache formatCache
	var envelopeCache updateEnvelopeCache
	for _, proc := range procs {
		if proc.HasStructuredHandler() {
			continue // DirectBridge — no text formatting needed
		}
		omit := procOmitInstance(proc, peer)
		deliveryPeer := peerForFormatting(peer, omit)
		cacheKey := instanceFormatCacheKey(proc.FormatCacheKey(), omit)
		if msg.Type == msgtype.TypeROUTEREFRESH {
			projected := selectedRefreshPeer(deliveryPeer, proc.Name(), msg.Direction)
			deliveryPeer = &projected
			cacheKey = selectedStateFormatKey(cacheKey, projected.SelectedDestination)
		}
		if _, ok := fmtCache.get(cacheKey); !ok {
			fmtCache.set(cacheKey, formatMessageForSubscription(encoder, deliveryPeer, &msg, proc.Format(), proc.Encoding()))
		}
	}

	// Enqueue to long-lived per-process delivery goroutines and collect results.
	// Reserve all cache-consumer recipients in one cache mutex acquisition
	// before any handler can acknowledge; clear only refused deliveries below.
	reserveSingleCacheDeliveries(msg.CacheDelivery, msg.MessageID, procs)
	results := make(chan process.EventResult, len(procs))
	sent := 0

	for _, proc := range procs {
		omit := procOmitInstance(proc, peer)
		deliveryPeer := peerForFormatting(peer, omit)
		if msg.Type == msgtype.TypeROUTEREFRESH {
			projected := selectedRefreshPeer(deliveryPeer, proc.Name(), msg.Direction)
			deliveryPeer = &projected
		}
		tracked := msg.CacheDelivery != nil && proc.IsCacheConsumer()
		var delivery process.EventDelivery
		if proc.HasStructuredHandler() {
			se := getStructuredEvent(deliveryPeer, &msg)
			delivery = process.EventDelivery{Event: se, Result: results}
		} else {
			cacheKey := instanceFormatCacheKey(proc.FormatCacheKey(), omit)
			if msg.Type == msgtype.TypeROUTEREFRESH {
				cacheKey = selectedStateFormatKey(cacheKey, deliveryPeer.SelectedDestination)
			}
			output, cached := fmtCache.get(cacheKey)
			if !cached {
				// The fixed cache can be full when recipient classes differ.
				// Render this exact request rather than delivering an empty event.
				output = formatMessageForSubscription(encoder, deliveryPeer, &msg, proc.Format(), proc.Encoding())
			}
			output, err := envelopeCache.wrap(deliveryPeer, &msg, proc, output)
			if err != nil {
				if tracked {
					msg.CacheDelivery.NoteCacheDelivery(msg.MessageID, proc.Name(), false)
				}
				continue
			}
			delivery = process.EventDelivery{Output: output, Result: results}
		}
		if !proc.Deliver(delivery) {
			if tracked {
				msg.CacheDelivery.NoteCacheDelivery(msg.MessageID, proc.Name(), false)
			}
			continue
		}
		sent++
	}

	// Collect results from all deliveries.
	// StructuredEvent pool return is owned by delivery.go (deliveryLoop),
	// not this caller. See P1-4: double pool return caused aliasing.
	var cacheCount int
	for range sent {
		r := <-results
		if msg.CacheDelivery != nil && r.Err != nil && !r.CacheConsumer {
			msg.CacheDelivery.NoteCacheDelivery(msg.MessageID, r.ProcName, false)
		}
		if r.Err != nil && s.Context().Err() == nil {
			reportProcessWriteFailure(s.Context(), slog.LevelError, "OnMessageReceived", r.ProcName, r.Err)
		} else if r.CacheConsumer {
			cacheCount++
		}
	}

	// RFC 4724 Section 2: detect EOR markers in received UPDATEs.
	// EOR is delivered as a separate event so plugins can subscribe to "eor" independently.
	isUpdate := msg.Type == msgtype.TypeUPDATE
	if isUpdate && msg.Direction == rpc.DirectionReceived && msg.WireUpdate != nil {
		if fam, ok := msg.WireUpdate.IsEOR(); ok {
			onEORReceived(s, peer, fam.String())
		}
	}

	// Deliver to CLI monitors lazily: only format json+parsed when a monitor matches.
	// Reuse the value from fmtCache if a text/JSON plugin already produced it.
	monitorDeliverLazyTyped(s, etID, dirID, peer, func() string {
		if jsonOutput, ok := fmtCache.get(monitorFormatKey); ok {
			return jsonOutput
		}
		return formatMessageForSubscription(encoder, peer, &msg, "parsed", "json")
	})

	return cacheCount
}

// logBatchNotDelivered records, at debug, why onMessageBatchReceived delivered
// a batch to nobody. The level is checked first because the no-subscriber case
// runs once per batch on the receive path, and boxing the attributes would
// allocate even with debug off. msgs MUST NOT be empty.
func logBatchNotDelivered(reason string, peer *plugin.PeerInfo, msgs []bgptypes.RawMessage) {
	log := logger()
	if !log.Enabled(context.Background(), slog.LevelDebug) {
		return
	}
	log.Debug("OnMessageBatchReceived: batch not delivered", "reason", reason,
		"peer", peer.AddrStr(), "type", msgs[0].Type.String(), "dir", msgs[0].Direction, "msgs", len(msgs))
}

// onMessageBatchReceived handles a batch of BGP messages from the same peer.
// Subscription lookup and format-mode map are computed once for the batch.
// Each message gets its own delivery and result collection, preserving per-message
// cacheCount semantics for cache lifecycle tracking.
// Returns a slice of cache-consumer counts, one per message.
func onMessageBatchReceived(s *pluginserver.Server, encoder *format.JSONEncoder, peer *plugin.PeerInfo, msgs []bgptypes.RawMessage) []int {
	counts := make([]int, len(msgs))
	if len(msgs) == 0 {
		return counts // An empty batch carries no message to deliver.
	}
	// Each early return below answers zero consumers for every message, which
	// is the true count for a message nobody received. Zero alone cannot say
	// why, so each one names its case through logBatchNotDelivered first.
	if s.Context().Err() != nil {
		logBatchNotDelivered("server shutting down", peer, msgs)
		return counts
	}

	// All messages in a homogeneous run share one event kind for subscription
	// lookup. When a peer's delivery batch mixes ordinary UPDATEs and
	// update-filtered events, split into contiguous runs so each kind reaches
	// only its own subscribers in strict FIFO order.
	eventType := eventKindForMessage(&msgs[0])
	for i := 1; i < len(msgs); i++ {
		if eventKindForMessage(&msgs[i]) != eventType {
			start := 0
			for start < len(msgs) {
				kind := eventKindForMessage(&msgs[start])
				end := start + 1
				for end < len(msgs) && eventKindForMessage(&msgs[end]) == kind {
					end++
				}
				sub := onMessageBatchReceived(s, encoder, peer, msgs[start:end])
				copy(counts[start:end], sub)
				start = end
			}
			return counts
		}
	}
	if eventType == rpc.EventKindUnspecified {
		logBatchNotDelivered("unknown message type", peer, msgs)
		return counts
	}

	peerAddr := peer.AddrStr()
	eventTypeStr := eventType.String()
	etID := eventKindToID(eventType)
	procs := s.PeerScopedProcsInInstance(normalizeEventNetworkInstance(peer.NetworkInstance), bgpNS(), etID, rpcDirToDir(msgs[0].Direction), peerAddr, peer.Name)
	hasMonitors := s.Monitors().HasMonitors()
	if len(procs) == 0 && !hasMonitors {
		logBatchNotDelivered("no subscriber and no monitor", peer, msgs)
		return counts
	}
	if log := logger(); log.Enabled(context.Background(), slog.LevelDebug) {
		log.Debug("OnMessageBatchReceived", "peer", peerAddr, "event", eventTypeStr, "dir", msgs[0].Direction, "procs", len(procs), "msgs", len(msgs))
	}

	// Fire-and-forget delivery: deliver events to subscriber channels without
	// waiting for results. The cache consumer count is pre-computed from the
	// subscriber list (constant for every message in the batch) instead of
	// collected per-message from result channels. This eliminates the
	// serialization where the delivery goroutine blocks on the slowest
	// subscriber (e.g., adj-rib-in's per-NLRI storage) before delivering the
	// next UPDATE to fast subscribers (e.g., bgp-rs's sub-microsecond dispatch).
	isUpdate := eventType == rpc.EventKindUpdate
	var fmtCache formatCache
	var envelopeCache updateEnvelopeCache

	hasStructured := false
	for _, proc := range procs {
		if proc.HasStructuredHandler() {
			hasStructured = true
			break
		}
	}

	// Reserve all cache-consumer recipients for every retained UPDATE in the
	// batch before delivering any event so handlers cannot race ahead of
	// reservation and the cache mutex is acquired once per tracker instead of
	// once per (message, consumer).
	reserveBatchCacheDeliveries(msgs, procs)

	for i := range msgs {
		msg := &msgs[i]
		if msg.Direction != rpc.DirectionSent {
			msg.ReplayTransition = ""
			msg.ReplayPriorReceipt = 0
			msg.UndrainedAttrs = nil
		}

		// Snapshot in place into the caller-owned batch slice (freshly allocated
		// per batch in peer_run.go) so structured consumers share &msgs[i] with
		// zero per-message RawMessage heap allocation. All writes to msgs[i]
		// complete before proc.Deliver establishes happens-before.
		var structuredMsg *bgptypes.RawMessage
		if hasStructured {
			if msg.WireUpdate != nil {
				snapshotRawMessageInPlace(msg)
				structuredMsg = msg
			} else {
				structuredMsg = &emptyRawMessage
			}
		}

		fmtCache.reset()
		envelopeCache.reset()
		for _, proc := range procs {
			if proc.HasStructuredHandler() {
				continue
			}
			omit := procOmitInstance(proc, peer)
			cacheKey := instanceFormatCacheKey(proc.FormatCacheKey(), omit)
			if _, ok := fmtCache.get(cacheKey); !ok {
				fmtCache.set(cacheKey, formatMessageForSubscription(encoder, peerForFormatting(peer, omit), msg, proc.Format(), proc.Encoding()))
			}
		}

		cacheCount := 0
		for _, proc := range procs {
			consumer := proc.IsCacheConsumer()
			tracked := msg.CacheDelivery != nil && consumer
			omit := procOmitInstance(proc, peer)
			var delivery process.EventDelivery
			if proc.HasStructuredHandler() {
				se := getStructuredEvent(peerForFormatting(peer, omit), structuredMsg)
				delivery = process.EventDelivery{Event: se}
			} else {
				cacheKey := instanceFormatCacheKey(proc.FormatCacheKey(), omit)
				output, cached := fmtCache.get(cacheKey)
				if !cached {
					output = formatMessageForSubscription(encoder, peerForFormatting(peer, omit), msg, proc.Format(), proc.Encoding())
				}
				output, err := envelopeCache.wrap(peer, msg, proc, output)
				if err != nil {
					if tracked {
						msg.CacheDelivery.NoteCacheDelivery(msg.MessageID, proc.Name(), false)
					}
					continue
				}
				delivery = process.EventDelivery{Output: output}
			}
			if proc.Deliver(delivery) {
				if consumer {
					cacheCount++
				}
			} else if tracked {
				msg.CacheDelivery.NoteCacheDelivery(msg.MessageID, proc.Name(), false)
			}
		}

		counts[i] = cacheCount

		// Deliver to CLI monitors lazily: only enter the helper when at least one
		// monitor is active so the closure never escapes fmtCache or peer on the
		// common zero-monitor path.
		if hasMonitors {
			cachedJSON, hasCachedJSON := fmtCache.get(monitorFormatKey)
			deliverBatchItemToMonitors(s, encoder, etID, rpcDirToDir(msg.Direction), peer, msg, cachedJSON, hasCachedJSON)
		}

		// RFC 4724 Section 2: detect EOR markers in received UPDATEs.
		if isUpdate && msg.Direction == rpc.DirectionReceived && msg.WireUpdate != nil {
			if fam, ok := msg.WireUpdate.IsEOR(); ok {
				onEORReceived(s, peer, fam.String())
			}
		}
	}

	return counts
}

// emptyRawMessage is a read-only zero RawMessage delivered to structured
// subscribers when a batch item carries no WireUpdate.
var emptyRawMessage bgptypes.RawMessage //nolint:gochecknoglobals // immutable zero sentinel avoids per-message heap allocation

// deliverBatchItemToMonitors formats and delivers a received batch message to
// matching CLI monitors. Copies peer locally so the monitor closure never
// forces the caller's *plugin.PeerInfo to escape on the zero-monitor hot path.
func deliverBatchItemToMonitors(
	s *pluginserver.Server,
	encoder *format.JSONEncoder,
	etID events.EventTypeID,
	dir events.Direction,
	peer *plugin.PeerInfo,
	msg *bgptypes.RawMessage,
	cachedJSON string,
	hasCachedJSON bool,
) {
	peerCopy := *peer
	monitorDeliverLazyTyped(s, etID, dir, &peerCopy, func() string {
		if hasCachedJSON {
			return cachedJSON
		}
		return formatMessageForSubscription(encoder, &peerCopy, msg, "parsed", "json")
	})
}

// snapshotRawMessageInPlace promotes msg's borrowed WireUpdate to an owned
// snapshot in place so asynchronous consumers never alias a recyclable receive
// buffer. An already-owned WireUpdate is left unchanged.
func snapshotRawMessageInPlace(msg *bgptypes.RawMessage) {
	if msg.WireUpdate.OwnsPayload() {
		return
	}
	msg.WireUpdate = msg.WireUpdate.Snapshot()
	if msg.AttrsWire != nil {
		if attrs, err := msg.WireUpdate.Attrs(); err == nil {
			msg.AttrsWire = attrs
		}
	}
	msg.RawBytes = msg.WireUpdate.Payload()
}

// structuredUpdateSnapshot owns the message for asynchronous consumers. A
// borrowed body may be returned to the receive pool before they finish.
func structuredUpdateSnapshot(msg *bgptypes.RawMessage) bgptypes.RawMessage {
	snapshot := *msg
	snapshotRawMessageInPlace(&snapshot)
	return snapshot
}

// eventKindForMessage selects the EventKind for a RawMessage. A route-server
// client UPDATE denied on ingress rides EventKindUpdateFiltered so only
// subscribers asking for update-filtered receive it (RFC 7947 Section 2.1).
// A destination peer's pre-policy Adj-RIB-Out candidate rides
// EventKindUpdatePrePolicyOut so only BMP pre-policy Adj-RIB-Out receives it
// (RFC 8671 Section 5.2).
func eventKindForMessage(msg *bgptypes.RawMessage) rpc.EventKind {
	if msg.Type == msgtype.TypeUPDATE {
		if msg.Filtered {
			return rpc.EventKindUpdateFiltered
		}
		if msg.PrePolicyOut {
			return rpc.EventKindUpdatePrePolicyOut
		}
	}
	return messageTypeToEventKind(msg.Type)
}

// messageTypeToEventKind converts BGP message type to typed EventKind.
// Returns EventKindUnspecified for unsupported types (caller checks for zero).
func messageTypeToEventKind(msgType msgtype.MessageType) rpc.EventKind {
	switch msgType {
	case msgtype.TypeUPDATE:
		return rpc.EventKindUpdate
	case msgtype.TypeOPEN:
		return rpc.EventKindOpen
	case msgtype.TypeNOTIFICATION:
		return rpc.EventKindNotification
	case msgtype.TypeKEEPALIVE:
		return rpc.EventKindKeepalive
	case msgtype.TypeROUTEREFRESH:
		return rpc.EventKindRefresh
	default:
		// BGP message types are an open wire set; unknown types have no event kind.
		return rpc.EventKindUnspecified
	}
}

// formatMessageForSubscription formats a BGP message for subscription-based delivery.
// Uses the specified encoding and format (from process settings).
// For text encoding, non-UPDATE types use dedicated text formatters instead of JSONEncoder.
func formatMessageForSubscription(encoder *format.JSONEncoder, peer *plugin.PeerInfo, msg *bgptypes.RawMessage, fmtMode, encoding string) string {
	// Stack-local scratch for the non-UPDATE Append path. The single string
	// conversion at each return is this function's one named boundary.
	// Size rationale: typical OPEN (~6 caps) / NOTIFICATION / KEEPALIVE /
	// ROUTE-REFRESH lines fit in 512B. Pathological inputs (many caps,
	// long data hex) spill to heap transparently via `append` growth.
	// The scratch stays stack-local to this caller: never a struct field,
	// never a sync.Pool. See docs/architecture/api/process-protocol.md,
	// "Text Event Formatting: the scratch discipline".
	var scratchArr [512]byte
	if msg.Type == msgtype.TypeUPDATE {
		content := bgptypes.ContentConfig{
			Encoding: encoding,
			Format:   fmtMode,
		}
		var updateScratch [4096]byte
		return string(format.AppendMessage(updateScratch[:0], peer, msg, content))
	}
	if encoding != plugin.EncodingText {
		// One JSON path for the four kinds, which also writes a `full`
		// subscriber the message's bytes (JSONEncoder.Message).
		return encoder.Message(peer, msg, fmtMode)
	}
	switch msg.Type {
	case msgtype.TypeUPDATE:
		panic("BUG: an UPDATE is formatted above")

	case msgtype.TypeOPEN:
		decoded := format.DecodeOpen(msg.RawBytes)
		return string(format.AppendOpen(scratchArr[:0], peer, decoded, msg.Direction, msg.MessageID))

	case msgtype.TypeNOTIFICATION:
		decoded := format.DecodeNotification(msg.RawBytes)
		return string(format.AppendNotification(scratchArr[:0], peer, decoded, msg.Direction, msg.MessageID))

	case msgtype.TypeKEEPALIVE:
		return string(format.AppendKeepalive(scratchArr[:0], peer, msg.Direction, msg.MessageID))

	case msgtype.TypeROUTEREFRESH:
		decoded := format.DecodeRouteRefresh(msg.RawBytes)
		return string(format.AppendRouteRefresh(scratchArr[:0], peer, decoded, msg.Direction, msg.MessageID))

	default:
		// Raw message types are open; unsupported types have no subscription rendering.
		return ""
	}
}

// monitorDeliverLazyTyped delivers an event to matching CLI monitors using
// pre-resolved typed IDs, avoiding string-to-ID lookups and their associated
// global event registry RLock acquisitions. Returns immediately via atomic
// load when no monitors are registered (the common production case).
func monitorDeliverLazyTyped(s *pluginserver.Server, et events.EventTypeID, dir events.Direction, peer *plugin.PeerInfo, build func() string) {
	s.Monitors().DeliverLazyTyped(bgpNS(), et, dir, peer, build)
}

// externalIdentity prefixes the delivery-order identity of a process that runs
// an external program. A space is in no registry name, so a program named
// bgp-gr never shares a node with the registered bgp-gr implementation.
const externalIdentity = "external "

// sortByReverseDependencyTier sorts processes so that plugins with MORE dependencies
// (higher topological tier) come first. A dependent plugin then finishes with a
// state event before the plugins it depends on are handed it (deliverPeerState),
// and is handed an End-of-RIB before them (onEORReceived).
//
// If TopologicalGraphTiers fails (unreachable after Stage 1 cycle refusal,
// guarded defensively here), logs at Error naming the recipients and falls back
// to the compiled-in registry edges alone (which startupSelectedPhases proved
// acyclic), never ascending process name order.
func sortByReverseDependencyTier(procs []*process.Process) {
	if len(procs) <= 1 {
		return
	}

	// Dependencies name implementations, not the operator's process aliases.
	// Resolve each compiled-in process once (whether in-daemon or in a separate
	// process), and deduplicate implementations so two aliases do not count the
	// same node twice. A compiled-in process takes its implementation's registry
	// edges. A foreign external program borrows no edges from a same-named
	// registration: it takes the edges its own Stage 1 declaration carries
	// (plugin.PluginRegistration), under an identity no registry name can take.
	// A program that declared nothing stays at tier 0.
	identity := make(map[*process.Process]string, len(procs))
	declared := make(map[string][3][]string, len(procs))
	// implements maps an implementation name to the external programs that
	// run it (their Stage 1 registration name and endpoint name).
	implements := make(map[string][]string, len(procs))
	for _, p := range procs {
		cfg := p.Config()
		if !cfg.IsCompiled() {
			name := externalIdentity + p.Name()
			reg := p.Registration()
			if reg == nil {
				continue
			}
			if reg.Name != "" {
				implements[reg.Name] = append(implements[reg.Name], name)
			}
			if p.Name() != "" && p.Name() != reg.Name {
				implements[p.Name()] = append(implements[p.Name()], name)
			}
			identity[p] = name
			declared[name] = [3][]string{reg.Dependencies, reg.OptionalDependencies, reg.StartAfter}
			continue
		}
		name := cfg.CompiledIdentity()
		identity[p] = name
		if _, exists := declared[name]; exists {
			continue
		}
		// An unregistered name orders by no edge: it declares none here.
		edges, _ := registry.StartOrderEdges(name)
		declared[name] = edges
	}

	// An edge constrains the order only when its target is also selected,
	// internal under its registry name or forked under its external identity.
	deps := make(map[string][]string, len(declared))
	for name, edges := range declared {
		deps[name] = nil
		for _, list := range edges {
			for _, dep := range list {
				if _, selected := declared[dep]; selected {
					deps[name] = append(deps[name], dep)
				}
				for _, target := range implements[dep] {
					if _, selected := declared[target]; selected && target != name {
						deps[name] = append(deps[name], target)
					}
				}
			}
		}
	}

	tiers, err := registry.TopologicalGraphTiers(deps)
	if err != nil {
		reportStateOrderFailure(procs, err)
		// RFC 4724 Section 4.2
		tiers, err = compiledRegistryTiers(procs)
		if err != nil {
			// Compiled-in graph was proved acyclic at startup; never fall back
			// to ascending process name order even if a test injects a cycle.
			return
		}
	}

	// Map implementation identity to tier; an undeclared program stays at tier 0.
	tierOf := make(map[string]int, len(deps))
	for tierIdx, tier := range tiers {
		for _, name := range tier {
			tierOf[name] = tierIdx
		}
	}

	// Sort: higher tier first (reverse topological order).
	sort.Slice(procs, func(i, j int) bool {
		ti, tj := tierOf[identity[procs[i]]], tierOf[identity[procs[j]]]
		if ti != tj {
			return ti > tj // Higher tier first
		}
		return procs[i].Name() < procs[j].Name() // Deterministic within tier
	})
}

// compiledRegistryTiers computes topological tiers from compiled-in registry
// edges alone, leaving out external programs' declared edges. startupSelectedPhases
// proved the compiled-in graph acyclic before any plugin started.
//
// RFC 4724 Section 4.2: "When the Receiving Speaker detects termination of the TCP session for a BGP session with a peer that has advertised the Graceful Restart Capability, it MUST retain the routes received from the peer for all the address families that were previously received in the Graceful Restart Capability and MUST mark them as stale routing information."
func compiledRegistryTiers(procs []*process.Process) ([][]string, error) {
	declared := make(map[string][3][]string, len(procs))
	for _, p := range procs {
		cfg := p.Config()
		if !cfg.IsCompiled() {
			continue
		}
		name := cfg.CompiledIdentity()
		if _, exists := declared[name]; exists {
			continue
		}
		edges, _ := registry.StartOrderEdges(name)
		declared[name] = edges
	}
	deps := make(map[string][]string, len(declared))
	for name, edges := range declared {
		deps[name] = nil
		for _, list := range edges {
			for _, dep := range list {
				if _, selected := declared[dep]; selected {
					deps[name] = append(deps[name], dep)
				}
			}
		}
	}
	return registry.TopologicalGraphTiers(deps)
}

// reportStateOrderFailure logs at Error and raises a rate-bounded operational
// report when state-event recipients cannot be ordered by their combined
// dependency graph.
func reportStateOrderFailure(procs []*process.Process, err error) {
	names := make([]string, 0, len(procs))
	for _, p := range procs {
		names = append(names, p.Name())
	}
	logger().Error("peer-state delivery order is undefined because declared plugin dependencies form a cycle; using compiled-in registry order without external edges",
		"recipients", names,
		"err", err,
		"code", diagnostic.CodeDoctorInternalDefect,
		"fix", "ze show errors",
	)
	var message textbuf.Buffer
	message.Str("Peer-state delivery order is undefined for recipients ").
		Str(textbuf.Join(names, ", ")).
		Str(" because declared dependencies form a cycle; using compiled-in registry order.")
	report.RaiseErrorFixOnce(reportSourceBGP, diagnostic.CodeDoctorInternalDefect,
		"peer-state-order", report.FitMessage(message.String()), "ze show errors", eventDeliveryReportWindow)
}

// procRequiresPeerUpBarrier reports whether proc runs a compiled-in plugin
// whose registration declares PeerUpBarrier. Keyed on proc.RegistrationName()
// rather than the operator's configured alias proc.Name(), so an aliased
// compiled plugin keeps the barrier and a foreign external program sharing a
// compiled plugin's name does not.
func procRequiresPeerUpBarrier(proc *process.Process) bool {
	regName := proc.RegistrationName()
	return regName != "" && registry.RequiresPeerUpBarrier(regName)
}

// countPeerUpBarrier returns how many of procs declare
// registry.Registration.PeerUpBarrier, i.e. how many acknowledgements the
// peer's initial-sync End-of-RIB must wait for. Always zero for a state other
// than up: the barrier exists only for establishment.
//
// Counted over the delivery set rather than over the registry, because the
// expected count must equal the number of acknowledgements that can actually
// arrive. A plugin that declares the barrier but is not subscribed to state
// events never takes delivery, and counting it would delay every peer's
// End-of-RIB to the barrier timeout.
func countPeerUpBarrier(procs []*process.Process, state rpc.SessionState) int {
	if state != rpc.SessionStateUp {
		return 0
	}
	n := 0
	for _, proc := range procs {
		if procRequiresPeerUpBarrier(proc) {
			n++
		}
	}
	return n
}

// onPeerStateChange handles peer state transitions.
// Called by reactor when peer state changes (not a BGP message).
// reason is the close reason (empty for "up"): one of the rpc.Reason*
// constants, such as rpc.ReasonNotification or rpc.ReasonTCPFailure.
// State events are delivered sequentially in reverse dependency order so that
// plugins with dependencies (e.g., bgp-gr) process before their dependencies (e.g., bgp-rib).
func onPeerStateChange(s *pluginserver.Server, peer *plugin.PeerInfo, state rpc.SessionState, reason string) {
	procs, unheldRoles := peerStateRecipients(s, peer, state, reason)
	onPeerStateChangeTo(s, peer, state, reason, procs, unheldRoles)
}

// peerStateRecipients captures actual process identities and their role
// permissions from the immutable compiled DeliveryGraph before a removal
// releases its lock. Every recipient, including OPEN validators observing
// peer removal, is admitted through PeerScopedProcs (AC-39, S32).
func peerStateRecipients(s *pluginserver.Server, peer *plugin.PeerInfo, _ rpc.SessionState, _ string) ([]*process.Process, []string) {
	graph := s.DeliveryGraph()
	stateETID := events.LookupEventTypeID(bgpevents.EventState)
	procs := s.PeerScopedProcsInInstance(normalizeEventNetworkInstance(peer.NetworkInstance), bgpNS(), stateETID, events.DirUnspecified, peer.AddrStr(), peer.Name)
	return procs, peerStateUnheldRoles(s, peer, procs, graph)
}

// onPeerStateChangeTo delivers a previously captured state recipient set.
// It MUST be called outside reactor locks; process acknowledgement may block.
func onPeerStateChangeTo(s *pluginserver.Server, peer *plugin.PeerInfo, state rpc.SessionState, reason string, procs []*process.Process, unheldRoles []string) {
	if s.Context().Err() != nil {
		return // Server shutting down, skip event delivery.
	}
	stateETID := events.LookupEventTypeID(bgpevents.EventState)
	hasMonitors := s.Monitors().HasMonitors()
	if len(procs) == 0 && !hasMonitors {
		return
	}

	var fmtCache formatCache
	var scratchArr [512]byte
	deliverPeerState(s, peer, procs, unheldRoles, state, reason, true, &fmtCache, &scratchArr)

	// CLI monitors still observe delivery time, not one process's grant.
	monitorDeliverLazyTyped(s, stateETID, events.DirUnspecified, peer, func() string {
		if jsonOutput, ok := fmtCache.get("json"); ok {
			return jsonOutput
		}
		return string(format.AppendStateChange(scratchArr[:0], peer, state, reason, unheldRoles, "json"))
	})
}

// peerStateUnheldRoles judges the peer-fed set against the compiled delivery
// graph and each claimant's registered ClaimSessionScope (S13, AC-19).
func peerStateUnheldRoles(s *pluginserver.Server, peer *plugin.PeerInfo, fed []*process.Process, graph *busgraph.DeliveryGraph) []string {
	return s.UnheldRoles(fed, func(role string, proc *process.Process) bool {
		// A replay claimant must be permitted to send bgp:update to this peer
		// AND this peer must satisfy the claimant's registered session scope
		// (e.g. rs-client for bgp-rs, ibgp for bgp-rr).
		if role != "bgp-peer-up-replay" {
			return true
		}
		if !graph.MaySendInInstance(normalizeEventNetworkInstance(peer.NetworkInstance), peer.AddrStr(), proc.Name(), bgpevents.SendUpdate) {
			return false
		}
		regName := proc.RegistrationName()
		return peerMatchesClaimScope(peer, registry.ClaimSessionScopeFor(regName))
	})
}

func peerMatchesClaimScope(peer *plugin.PeerInfo, scope []rpc.FilterSessionFact) bool {
	if len(scope) == 0 {
		return true
	}
	for _, fact := range scope {
		val, known := peerSessionFactValue(peer, fact.Fact)
		if !known {
			return false
		}
		if len(fact.Values) > 0 && !slices.Contains(fact.Values, val) {
			return false
		}
	}
	return true
}

func peerSessionFactValue(peer *plugin.PeerInfo, fact string) (string, bool) {
	if peer == nil {
		return "", false
	}
	switch fact {
	case "rs-client":
		return strconv.FormatBool(peer.RSClient), true
	case "session-type":
		if peer.IsIBGP {
			return "ibgp", true
		}
		return "ebgp", true
	case "route-reflector-client":
		return strconv.FormatBool(peer.RouteReflectorClient), true
	case "ibgp":
		return strconv.FormatBool(peer.IsIBGP), true
	default:
		return "", false
	}
}

// peerUpProcessTracker is an optional extension of plugin.PeerInfo.PeerUpReceipt.
// It tracks which process's peer-up handler is actively running inside
// deliverPeerState (so an origin offer made synchronously from inside that
// handler does not wait on a later process in the same sequential loop) and
// records when each process finishes handling this session's UP state, whether
// or not it declared PeerUpBarrier. ForgetProcessPeerUp drops that record for a
// process that ended.
type peerUpProcessTracker interface {
	BeginPeerUpDelivery(process string)
	EndPeerUpDelivery(process string)
	AcknowledgeProcessPeerUp(process string)
	ForgetProcessPeerUp(process string)
}

// deliverPeerState delivers one peer state event to procs, sequentially and in
// reverse dependency order, and arms the peer-up barrier for the ones that
// declare it. It fills fmtCache with the text rendering of each encoding it
// formatted, which the caller reuses for the CLI monitors.
//
// It serves three callers: onPeerStateChange, which delivers to every process
// the delivery graph feeds this peer; onPeerUnbound, which delivers to named
// processes the graph no longer feeds; and onPeerBound, which delivers to named
// processes the graph does not feed yet.
//
// unheldRoles was judged over every process the peer feeds, not merely a
// targeted recipient subset. Capturing it before a removal releases its lock
// keeps a subsequent graph or claim publication from changing this lifetime.
// armBarrier says whether an up starts a session's initial routing update;
// targeted up events start nothing and MUST NOT arm the barrier.
func deliverPeerState(s *pluginserver.Server, peer *plugin.PeerInfo, procs []*process.Process, unheldRoles []string, state rpc.SessionState, reason string, armBarrier bool, fmtCache *formatCache, scratch *[512]byte) {
	peerAddr := peer.AddrStr()
	// RFC 4724 Section 4.2: "When the Receiving Speaker detects termination of the TCP session for a BGP session with a peer that has advertised the Graceful Restart Capability, it MUST retain the routes received from the peer for all the address families that were previously received in the Graceful Restart Capability and MUST mark them as stale routing information."
	// Sort by reverse dependency tier: dependents first, dependencies last.
	sortByReverseDependencyTier(procs)

	logger().Debug("OnPeerStateChange", "peer", peerAddr, "state", state, "reason", reason, "count", len(procs))

	// Arm the peer-up barrier before the first delivery. Its expected count is
	// the barrier-declaring plugins among the ones this event is ACTUALLY being
	// delivered to: counting a declared-but-unsubscribed plugin would make every
	// peer wait out the barrier timeout for a signal that can never come.
	//
	// A nil reactor holds no peers and so has no End-of-RIB to gate, but a
	// barrier plugin whose registration cannot be tracked is worth saying out
	// loud rather than dropping in silence (ai/rules/evidence.md).
	barrier := 0
	if armBarrier {
		barrier = countPeerUpBarrier(procs, state)
	}
	reactor := s.Reactor()
	if reactor == nil {
		if barrier > 0 {
			report.RaiseErrorFixOnce("bgp", diagnostic.CodeDoctorInternalDefect, "peer-up registration", report.FitMessage("No BGP reactor is available to track plugin registration for "+peerAddr+"."), "ze show errors", time.Minute)
			logger().Warn("no reactor to hold the peer-up barrier", "code", diagnostic.CodeDoctorInternalDefect, "fix", "ze show errors",
				"peer", peerAddr, "plugins", barrier)
		}
		barrier = 0
	}
	// Only armed when there is something to wait for. With no barrier plugin the
	// peer's barrier stays at the zero ResetPeerUpBarrier left it in, which
	// waitPeerUpBarrier returns from immediately, so the common case costs a
	// count over an already-materialized slice and nothing else.
	if barrier > 0 {
		if peer.PeerUpReceipt != nil {
			for _, proc := range procs {
				if procRequiresPeerUpBarrier(proc) {
					peer.PeerUpReceipt.ExpectPeerUp(proc.Name())
				}
			}
		}
		setPeerUpBarrierInInstance(reactor, peer.NetworkInstance, peerAddr, barrier)
	}

	// Pre-format once per distinct encoding (text consumers only).
	// DirectBridge structured consumers get StructuredEvent with State/Reason fields.
	// Stack-local scratch; single string(scratch) conversion at the cache edge.
	// Size rationale: a typical state-change line (peer, ASN, state, reason,
	// optional group/local) fits well under 512B. Long peer/group names
	// spill transparently. See docs/architecture/api/process-protocol.md,
	// "Text Event Formatting: the scratch discipline".
	for _, proc := range procs {
		if proc.HasStructuredHandler() {
			continue // DirectBridge — no text formatting needed
		}
		enc := proc.Encoding()
		projected := processStatePeer(peer, proc, state, reason)
		omit := procOmitInstance(proc, &projected)
		if omit {
			projected.NetworkInstance = ""
		}
		if projected.UpdateSendDenied {
			continue // Denied variants are formatted per delivery below.
		}
		key := instanceFormatCacheKey(selectedStateFormatKey(enc, projected.SelectedDestination), omit)
		if _, ok := fmtCache.get(key); !ok {
			scratch := format.AppendStateChange(scratch[:0], &projected, state, reason, unheldRoles, enc)
			fmtCache.set(key, string(scratch))
		}
	}

	// Deliver sequentially in dependency order — each process must complete
	// before the next starts, enabling inter-plugin coordination.
	// Structured consumers get StructuredEvent; text consumers get formatted text.
	// StructuredEvent pool return is owned by delivery.go (deliveryLoop).
	var peerUpTracker peerUpProcessTracker
	if state == rpc.SessionStateUp && peer.PeerUpReceipt != nil {
		peerUpTracker, _ = peer.PeerUpReceipt.(peerUpProcessTracker)
	}
	acknowledged := 0
	handled := true // Every process took the event and answered without an error.
	for _, proc := range procs {
		var delivery process.EventDelivery
		results := make(chan process.EventResult, 1)
		projected := processStatePeer(peer, proc, state, reason)
		projected.PeerDownReceipt = nil // The engine's own record, not a plugin's.
		omit := procOmitInstance(proc, &projected)
		if omit {
			projected.NetworkInstance = ""
		}
		if proc.HasStructuredHandler() {
			se := getStructuredStateEvent(&projected, state, reason, unheldRoles)
			delivery = process.EventDelivery{Event: se, Result: results}
		} else {
			key := instanceFormatCacheKey(selectedStateFormatKey(proc.Encoding(), projected.SelectedDestination), omit)
			output, cached := fmtCache.get(key)
			if projected.UpdateSendDenied || !cached {
				// Keep denial out of the owner/observer cache: a sibling
				// claimant with the same encoding may hold its own send grant.
				output = string(format.AppendStateChange(scratch[:0], &projected, state, reason, unheldRoles, proc.Encoding()))
			}
			delivery = process.EventDelivery{Output: output, Result: results}
		}
		if peerUpTracker != nil {
			peerUpTracker.BeginPeerUpDelivery(proc.Name())
		}
		if !proc.Deliver(delivery) {
			handled = false
			if peerUpTracker != nil {
				peerUpTracker.EndPeerUpDelivery(proc.Name())
			}
			// Says so: the only other trace of a refused delivery is the peer's
			// End-of-RIB quietly meaning less than it claims.
			if barrier > 0 && procRequiresPeerUpBarrier(proc) {
				logger().Warn("peer-up event refused by a plugin that registers this peer", "code", CodeDoctorBGPPluginsNotReady, "fix", PluginEventsUndeliveredFix,
					"peer", peerAddr, "proc", proc.Name())
			}
			continue
		}
		r := <-results
		if peerUpTracker != nil {
			peerUpTracker.EndPeerUpDelivery(proc.Name())
			if r.Err == nil {
				peerUpTracker.AcknowledgeProcessPeerUp(proc.Name())
				// A process can end after it answered. Its cleanup drops the
				// acknowledgements it finds, and this one can come after that. The
				// flag is set before the cleanup, so it MUST be read after the
				// acknowledgement: then one of the two drops it.
				if proc.RuntimeCleanupBegan() {
					peerUpTracker.ForgetProcessPeerUp(proc.Name())
				}
			}
		}
		if r.Err != nil {
			handled = false
			if !s.IsStopping() {
				// RFC 4724 Section 4.2
				endFailedStateRecipient(proc, peerAddr, state, reason, r.Err)
			}
		}
		// The result is the plugin's acknowledgement that its handler ran and
		// returned without error: for bgp-rs that is the critical section which
		// sets Up and captures the peer-up cut. A failed delivery is not an
		// acknowledgement, so it is not counted (ai/rules/evidence.md).
		if barrier > 0 && r.Err == nil && procRequiresPeerUpBarrier(proc) {
			if peer.PeerUpReceipt != nil {
				peer.PeerUpReceipt.AcknowledgePeerUp(proc.Name())
			}
			signalPeerUpBarrierInInstance(reactor, peer.NetworkInstance, peerAddr)
			acknowledged++
		}
	}

	// An election uses the routes Ze retains from an ended session only when
	// every process finished with that end, bgp-gr's marks among them.
	if state == rpc.SessionStateDown && handled && peer.PeerDownReceipt != nil {
		peer.PeerDownReceipt.PeerDownHandled()
	}

	// Release valve. When fewer plugins acknowledged than were expected, no
	// further acknowledgement can arrive -- every delivery has already been
	// attempted on this goroutine. Lower the count to what was achieved so the
	// End-of-RIB goes out now instead of waiting out a timeout that cannot
	// change the outcome, and say what the marker no longer proves.
	if barrier > 0 && acknowledged < barrier {
		if peer.PeerUpReceipt != nil {
			peer.PeerUpReceipt.PeerUpRefused()
		}
		logger().Warn("end-of-rib will not imply every plugin registered this peer", "code", CodeDoctorBGPPluginsNotReady, "fix", PluginEventsUndeliveredFix,
			"peer", peerAddr, "acknowledged", acknowledged, "expected", barrier)
		setPeerUpBarrierInInstance(reactor, peer.NetworkInstance, peerAddr, acknowledged)
	}
}

func setPeerUpBarrierInInstance(reactor plugin.ReactorLifecycle, instance, peerAddr string, expected int) {
	if ir, ok := reactor.(plugin.ReactorInstanceStartupCoordinator); ok {
		ir.SetPeerUpBarrierInInstance(instance, peerAddr, expected)
		return
	}
	reactor.SetPeerUpBarrier(peerAddr, expected)
}

func signalPeerUpBarrierInInstance(reactor plugin.ReactorLifecycle, instance, peerAddr string) {
	if ir, ok := reactor.(plugin.ReactorInstanceStartupCoordinator); ok {
		ir.SignalPeerUpBarrierInInstance(instance, peerAddr)
		return
	}
	reactor.SignalPeerUpBarrier(peerAddr)
}

// endFailedStateRecipient stops a plugin generation whose peer-state delivery
// failed while the daemon is running, so the supervisor raises the plugin-crash
// report and applies its declared failure policy before delivery continues to
// remaining recipients.
//
// RFC 4724 Section 4.2: "When the Receiving Speaker detects termination of the TCP session for a BGP session with a peer that has advertised the Graceful Restart Capability, it MUST retain the routes received from the peer for all the address families that were previously received in the Graceful Restart Capability and MUST mark them as stale routing information."
func endFailedStateRecipient(proc *process.Process, peerAddr string, state rpc.SessionState, reason string, err error) {
	name := proc.Name()
	logger().Warn("stopping plugin after peer-state delivery failed; raise ze.plugin.delivery.timeout if a healthy external plugin timed out",
		"plugin", name,
		"peer", peerAddr,
		"event", "peer-state",
		"state", state.String(),
		"reason", reason,
		"timeout-env", "ze.plugin.delivery.timeout",
		"err", err,
		"code", CodeDoctorBGPPluginEventsUndelivered,
		"fix", PluginEventsUndeliveredFix,
	)
	var message textbuf.Buffer
	message.Str("Plugin ").Str(name).Str(" missed peer-state ").Str(state.String()).
		Str(" for peer ").Str(peerAddr).Str(" and was stopped (adjust ze.plugin.delivery.timeout if slow): ").Err(err)
	report.RaiseErrorFixOnce(reportSourceBGP, CodeDoctorBGPPluginEventsUndelivered,
		fitReportSubject("process "+name), report.FitMessage(message.String()), PluginEventsUndeliveredFix, eventDeliveryReportWindow)
	proc.Stop()
}

// onPeerUnbound tells the named processes that a live peer no longer feeds
// them. Delivery is evaluated through PeerScopedProcsNamed against the compiled
// bus filter so no lifecycle delivery bypasses a participant's bus block (AC-39).
func onPeerUnbound(s *pluginserver.Server, peer *plugin.PeerInfo, state rpc.SessionState, reason string, names []string) {
	if s.Context().Err() != nil {
		return
	}
	stateETID := events.LookupEventTypeID(bgpevents.EventState)
	procs := s.PeerScopedProcsUnbindInInstance(normalizeEventNetworkInstance(peer.NetworkInstance), bgpNS(), stateETID, events.DirUnspecified, peer.AddrStr(), peer.Name, names)
	if len(procs) == 0 {
		return
	}
	var fmtCache formatCache
	var scratchArr [512]byte
	deliverPeerState(s, peer, procs, peerStateUnheldRoles(s, peer, procs, s.DeliveryGraph()), state, reason, false, &fmtCache, &scratchArr)
}

// onPeerBound tells the named processes that a live peer, already up, now
// feeds them. Both state and negotiated deliveries pass through
// PeerScopedProcsBind so no lifecycle delivery bypasses the endpoint's compiled
// bus filter (AC-39, S32) while the peer's new send block is staged pre-publish.
func onPeerBound(s *pluginserver.Server, encoder *format.JSONEncoder, peer *plugin.PeerInfo, neg any, stateNames, negotiatedNames []string) {
	if s.Context().Err() != nil {
		return
	}
	peerAddr := peer.AddrStr()
	inst := normalizeEventNetworkInstance(peer.NetworkInstance)
	if len(stateNames) > 0 {
		stateETID := events.LookupEventTypeID(bgpevents.EventState)
		procs := s.PeerScopedProcsBindInInstance(inst, bgpNS(), stateETID, events.DirUnspecified, peerAddr, peer.Name, stateNames)
		if len(procs) > 0 {
			fed := peerBoundFedSet(s.PeerScopedProcsInInstance(inst, bgpNS(), stateETID, events.DirUnspecified, peerAddr, peer.Name), procs)
			var fmtCache formatCache
			var scratchArr [512]byte
			deliverPeerState(s, peer, procs, peerStateUnheldRoles(s, peer, fed, s.DeliveryGraph()), rpc.SessionStateUp, rpc.ReasonAttached, false, &fmtCache, &scratchArr)
		}
	}
	if len(negotiatedNames) == 0 {
		return
	}
	if neg == nil {
		return
	}
	decoded, ok := neg.(format.DecodedNegotiated)
	if !ok {
		report.RaiseErrorFixOnce("bgp", diagnostic.CodeDoctorInternalDefect, "peer binding event",
			"Ze could not deliver the negotiation event for a newly bound peer because it received the wrong capability type.", "ze show errors", time.Minute)
		logger().Warn("OnPeerBound: invalid neg type, negotiated event not delivered",
			"code", diagnostic.CodeDoctorInternalDefect,
			"peer", peerAddr, "type", events.PayloadTypeName(neg), "processes", negotiatedNames)
		return
	}
	negETID := events.LookupEventTypeID(bgpevents.EventNegotiated)
	procs := s.PeerScopedProcsBindInInstance(inst, bgpNS(), negETID, events.DirUnspecified, peerAddr, peer.Name, negotiatedNames)
	if len(procs) == 0 {
		return
	}
	deliverNegotiatedToProcs(s, encoder, peer, decoded, procs, "OnPeerBound")
}

// deliverNegotiatedToProcs formats and delivers a negotiated event, caching
// separately for VRF-aware and VRF-pinned (omitInstance) subscribers.
func deliverNegotiatedToProcs(s *pluginserver.Server, encoder *format.JSONEncoder, peer *plugin.PeerInfo, decoded format.DecodedNegotiated, procs []*process.Process, eventName string) (fullOutput string, hasFull bool) {
	var omittedOutput string
	var hasOmitted bool
	results := make(chan process.EventResult, len(procs))
	sent := 0
	for _, proc := range procs {
		var out string
		if procOmitInstance(proc, peer) {
			if !hasOmitted {
				omittedOutput = encoder.Negotiated(peerForFormatting(peer, true), decoded)
				hasOmitted = true
			}
			out = omittedOutput
		} else {
			if !hasFull {
				fullOutput = encoder.Negotiated(peer, decoded)
				hasFull = true
			}
			out = fullOutput
		}
		if !proc.Deliver(process.EventDelivery{Output: out, Result: results}) {
			continue
		}
		sent++
	}
	for range sent {
		r := <-results
		if r.Err != nil && s.Context().Err() == nil {
			reportProcessWriteFailure(s.Context(), slog.LevelWarn, eventName, r.ProcName, r.Err)
		}
	}
	return fullOutput, hasFull
}

// peerBoundFedSet returns every process a peer feeds state events to once a
// bind lands: the ones the graph already feeds, then the bound ones it does not
// carry yet. A process in both lists appears once.
func peerBoundFedSet(graphFed, bound []*process.Process) []*process.Process {
	fed := make([]*process.Process, 0, len(graphFed)+len(bound))
	fed = append(fed, graphFed...)
	for _, proc := range bound {
		if !slices.Contains(fed, proc) {
			fed = append(fed, proc)
		}
	}
	return fed
}

// onPeerNegotiated handles capability negotiation completion.
// neg is format.DecodedNegotiated passed as any from the generic hook.
// Delivery is parallel via long-lived per-process goroutines (see rules/goroutine-lifecycle.md).
func onPeerNegotiated(s *pluginserver.Server, encoder *format.JSONEncoder, peer *plugin.PeerInfo, neg any) {
	if s.Context().Err() != nil {
		return // Server shutting down, skip event delivery
	}

	decoded, ok := neg.(format.DecodedNegotiated)
	if !ok {
		report.RaiseErrorFixOnce("bgp", diagnostic.CodeDoctorInternalDefect, "negotiation event",
			"Ze could not deliver a peer negotiation event because it received the wrong capability type.", "ze show errors", time.Minute)
		logger().Warn("OnPeerNegotiated: invalid neg type", "code", diagnostic.CodeDoctorInternalDefect, "type", events.PayloadTypeName(neg))
		return
	}

	peerAddr := peer.AddrStr()
	negETID := events.LookupEventTypeID(bgpevents.EventNegotiated)
	procs := s.PeerScopedProcsInInstance(normalizeEventNetworkInstance(peer.NetworkInstance), bgpNS(), negETID, events.DirUnspecified, peerAddr, peer.Name)
	hasMonitors := s.Monitors().HasMonitors()
	if len(procs) == 0 && !hasMonitors {
		return
	}

	// Format once — negotiated output is identical for all plugins (always JSON).
	// FormatNegotiated was a one-line wrapper around encoder.Negotiated; rewire
	// directly now that the wrapper is deleted (spec-fmt-1-text-update AC-3).
	// If there are no text/JSON plugins, defer formatting to lazy monitor delivery.
	var output string
	var formatted bool
	if len(procs) > 0 {
		output, formatted = deliverNegotiatedToProcs(s, encoder, peer, decoded, procs, "OnPeerNegotiated")
	}

	// Deliver to CLI monitors (negotiated is always JSON format) lazily.
	monitorDeliverLazyTyped(s, negETID, events.DirUnspecified, peer, func() string {
		if formatted {
			return output
		}
		return encoder.Negotiated(peer, decoded)
	})
}

// onEORReceived handles End-of-RIB marker detection.
// RFC 4724 Section 2: EOR signals completion of initial routing exchange for a family.
// Called when an incoming UPDATE is detected as an EOR marker.
//
// The event joins the queue of each plugin in reverse dependency order, bgp-gr before
// bgp-rib. Unlike a state event, nobody waits for a plugin to finish with it. The
// caller is the worker that delivers the events of one session, and an election waits
// for the workers of all sessions (drainRecoverySources in the reactor). bgp-gr's purge
// at an End-of-RIB can wait for such an election, so a wait here would close a circle.
//
// The worker ends before the end of its session is announced, so each End-of-RIB is
// in every queue ahead of the end of the session.
func onEORReceived(s *pluginserver.Server, peer *plugin.PeerInfo, family string) {
	if s.Context().Err() != nil {
		return // Server shutting down, skip event delivery
	}

	peerAddr := peer.AddrStr()
	eorETID := events.LookupEventTypeID(bgpevents.EventEOR)
	procs := s.PeerScopedProcsInInstance(normalizeEventNetworkInstance(peer.NetworkInstance), bgpNS(), eorETID, events.DirReceived, peerAddr, peer.Name)
	hasMonitors := s.Monitors().HasMonitors()
	if len(procs) == 0 && !hasMonitors {
		return
	}

	// Sort by reverse dependency tier: dependents first, dependencies last.
	sortByReverseDependencyTier(procs)

	logger().Debug("OnEORReceived", "peer", peerAddr, "family", family, "count", len(procs))

	// Pre-format once per distinct encoding. Stack-local scratch; one
	// string(scratch) conversion at the cache edge, which is the boundary.
	// Size rationale: EOR line is "peer X remote as N eor <family>" or the
	// equivalent JSON envelope; always under 256B.
	// See docs/architecture/api/process-protocol.md,
	// "Text Event Formatting: the scratch discipline".
	var fmtCache formatCache
	var scratchArr [256]byte
	for _, proc := range procs {
		enc := proc.Encoding()
		omit := procOmitInstance(proc, peer)
		key := instanceFormatCacheKey(enc, omit)
		if _, ok := fmtCache.get(key); !ok {
			scratch := format.AppendEOR(scratchArr[:0], peerForFormatting(peer, omit), family, enc)
			fmtCache.set(key, string(scratch))
		}
	}

	// Enqueue in dependency order, without a result channel.
	for _, proc := range procs {
		omit := procOmitInstance(proc, peer)
		key := instanceFormatCacheKey(proc.Encoding(), omit)
		output, cached := fmtCache.get(key)
		if !cached {
			output = string(format.AppendEOR(scratchArr[:0], peerForFormatting(peer, omit), family, proc.Encoding()))
		}
		queueEndOfRIB(s, proc, output)
	}

	// Deliver to CLI monitors lazily.
	monitorDeliverLazyTyped(s, eorETID, events.DirReceived, peer, func() string {
		if jsonOutput, ok := fmtCache.get("json"); ok {
			return jsonOutput
		}
		return string(format.AppendEOR(scratchArr[:0], peer, family, "json"))
	})

	// Cross-component consumers receive (bgp, eor) via the EventBus.
	if eorEventBus != nil {
		payload, err := json.Marshal(map[string]string{
			"peer":   peerAddr,
			"family": family,
		})
		if err == nil {
			if _, err := eorEventBus.Emit(bgpevents.Namespace, bgpevents.EventEOR, string(payload)); err != nil {
				reportEOREmitFailure(peerAddr, family, err)
			}
		}
	}
}

// errEndOfRIBUndelivered is the cause logged for an End-of-RIB that a plugin did not
// take. The queue tells its caller only that the delivery failed, and logs the error
// itself (Process.deliverBatch).
var errEndOfRIBUndelivered = errors.New("the plugin did not take the event; its \"event delivery failed\" log line has the reason")

// queueEndOfRIB puts one formatted End-of-RIB in the queue of proc and returns. A
// delivery that fails later is reported at that moment. A stopping daemon, and a plugin
// that is being removed or stopped, miss the event on purpose: that reports nothing,
// and neither does a queue that is already closed.
func queueEndOfRIB(s *pluginserver.Server, proc *process.Process, output string) {
	proc.Deliver(process.EventDelivery{Output: output, OnFailure: func() {
		if s.IsStopping() {
			return
		}
		select {
		case <-proc.Done():
			return // Process.Stop closes this before it fails what the queue still holds.
		default: // The plugin runs and did not take the event.
		}
		reportProcessWriteFailure(s.Context(), slog.LevelWarn, "End-of-RIB", proc.Name(), errEndOfRIBUndelivered)
	}})
}

const (
	// reportSourceBGP is the report bus source name for BGP-originated issues.
	reportSourceBGP = "bgp"

	// eventDeliveryReportWindow bounds repeated failures for one process or EOR.
	eventDeliveryReportWindow = time.Minute

	// eorEmitFailureMessage explains an EOR EventBus emit failure in operator terms.
	eorEmitFailureMessage = "BGP End-of-RIB event could not be delivered on the event bus; subscribers missed the End-of-RIB transition"
)

// reportProcessWriteFailure records the actual recipient of a failed write.
// A process missing many updates occupies one recent-event slot per window.
func reportProcessWriteFailure(ctx context.Context, level slog.Level, event, process string, err error) {
	logger().Log(ctx, level, event+" write failed", "proc", process, "err", err,
		"code", CodeDoctorBGPPluginEventsUndelivered, "fix", PluginEventsUndeliveredFix)
	var message textbuf.Buffer
	message.Str("BGP process ").Str(process).Str(" missed ").Str(event).Str(" because the event write failed.")
	report.RaiseErrorFixOnce(reportSourceBGP, CodeDoctorBGPPluginEventsUndelivered,
		fitReportSubject("process "+process), report.FitMessage(message.String()), PluginEventsUndeliveredFix, eventDeliveryReportWindow)
}

// reportUpdateEnvelopeFailure identifies the recipient that never received this
// UPDATE. A formatting failure occurs before queue admission or a cache handoff.
func reportUpdateEnvelopeFailure(process string, id uint64, err error) {
	logger().Warn("BGP UPDATE event envelope refused", "proc", process, "message-id", id, "err", err,
		"code", CodeDoctorBGPPluginEventsUndelivered, "fix", PluginEventsUndeliveredFix)
	var msg textbuf.Buffer
	msg.Str("BGP process ").Str(process).Str(" missed UPDATE ").Uint(id).Str(" because its event envelope could not be built: ").Err(err)
	report.RaiseErrorFixOnce(reportSourceBGP, CodeDoctorBGPPluginEventsUndelivered, fitReportSubject("envelope "+process),
		report.FitMessage(msg.String()), PluginEventsUndeliveredFix, time.Minute)
}

// fitReportSubject bounds a report-bus subject to report.SubjectMax on a UTF-8
// rune boundary so an overlong peer/family label is never silently rejected.
func fitReportSubject(subject string) string {
	if len(subject) <= report.SubjectMax {
		return subject
	}
	cut := report.SubjectMax
	for cut > 0 && !utf8.RuneStart(subject[cut]) {
		cut--
	}
	return subject[:cut]
}

// reportEOREmitFailure logs an EOR EventBus delivery failure at Warn under
// CodeDoctorBGPPluginEventsUndelivered and raises a rate-bounded error event on
// the operational report bus so operators see the missed End-of-RIB transition.
func reportEOREmitFailure(peerAddr, family string, err error) {
	logger().Warn(eorEmitFailureMessage,
		"code", CodeDoctorBGPPluginEventsUndelivered,
		"peer", peerAddr,
		"family", family,
		"why", "subscribers missed End-of-RIB",
		"fix", PluginEventsUndeliveredFix,
		"error", err,
	)
	var subject textbuf.Buffer
	subject.Str(peerAddr).Byte('/').Str(family)
	var msg textbuf.Buffer
	msg.Str(eorEmitFailureMessage).Str(" (peer ").Str(peerAddr).
		Str(", family ").Str(family).Str("): ").Err(err)
	report.RaiseErrorFixOnce(
		reportSourceBGP,
		CodeDoctorBGPPluginEventsUndelivered,
		fitReportSubject(subject.String()),
		report.FitMessage(msg.String()),
		PluginEventsUndeliveredFix,
		eventDeliveryReportWindow,
	)
}

const (
	sentScratchInitialCap = 4096
	sentScratchMaxCap     = 64 * 1024
)

var sentScratchPool = sync.Pool{ //nolint:gochecknoglobals // Reusable text-format scratch avoids 4KB heap allocation when only structured procs subscribe.
	New: func() any {
		buf := make([]byte, 0, sentScratchInitialCap)
		return &buf
	},
}

// getSentScratch returns a pooled byte slice for text-formatting sent UPDATEs.
// Callers MUST pair it with putSentScratch before returning.
func getSentScratch() *[]byte {
	if p, ok := sentScratchPool.Get().(*[]byte); ok {
		if p != nil {
			*p = (*p)[:0]
			return p
		}
	}
	buf := make([]byte, 0, sentScratchInitialCap)
	return &buf
}

// putSentScratch returns a sent-message scratch buffer to sentScratchPool,
// dropping buffers that grew past sentScratchMaxCap so large UPDATEs do not pin
// oversized arrays in the pool.
func putSentScratch(p *[]byte) {
	if p == nil {
		return
	}
	if cap(*p) > sentScratchMaxCap {
		return
	}
	*p = (*p)[:0]
	sentScratchPool.Put(p)
}

// onMessageSent handles BGP messages sent to peers.
// Forwards to the processes this peer feeds in the sent direction: a plain
// receive token grants both directions, `update-received` grants only the
// inbound half, and a process granted neither is not fed here.
// Uses the JSONEncoder for non-UPDATE messages (same as onMessageReceived),
// and FormatSentMessage for UPDATEs (which adds the "type":"sent" marker).
//
// Delivery is parallel via long-lived per-process goroutines (see rules/goroutine-lifecycle.md).
// Format encoding is pre-computed once per distinct format mode.
func onMessageSent(s *pluginserver.Server, encoder *format.JSONEncoder, peer *plugin.PeerInfo, msg bgptypes.RawMessage) {
	if s.Context().Err() != nil {
		return // Server shutting down, skip event delivery
	}

	eventType := eventKindForMessage(&msg)
	if eventType == rpc.EventKindUnspecified {
		return
	}

	// Preserve only writer-owned replay transition fields; caller metadata can
	// never supply or overwrite them on either DirectBridge or full JSON delivery.
	if msg.ReplayTransition != bgptypes.ReplayTransitionPolicyWithdrawn &&
		msg.ReplayTransition != bgptypes.ReplayTransitionPolicyRestored {
		msg.ReplayTransition = ""
		msg.ReplayPriorReceipt = 0
	}

	peerAddr := peer.AddrStr()
	sentETID := eventKindToID(eventType)
	publish := true
	if msg.Type == msgtype.TypeUPDATE && peer.SentObservation != nil {
		publish = peer.SentObservation.BeginSentObservation()
		if publish {
			defer peer.SentObservation.EndSentObservation()
		}
	}
	var procs []*process.Process
	if publish {
		procs = s.PeerScopedProcsInInstance(normalizeEventNetworkInstance(peer.NetworkInstance), bgpNS(), sentETID, events.DirSent, peerAddr, peer.Name)
	}
	hasMonitors := s.Monitors().HasMonitors()
	if len(procs) == 0 && !hasMonitors {
		return
	}
	if log := logger(); log.Enabled(context.Background(), slog.LevelDebug) {
		log.Debug("OnMessageSent", "peer", peerAddr, "type", eventType.String(), "count", len(procs))
	}

	isUpdate := msg.Type == msgtype.TypeUPDATE

	// Pre-format: encode once per distinct format+encoding combination.
	// DirectBridge structured consumers skip text formatting entirely.
	// Scratch is acquired lazily from sentScratchPool only when a non-structured
	// process needs text formatting, avoiding a 4KB heap allocation on the
	// all-structured DirectBridge path.
	var fmtCache formatCache
	var sentScratch *[]byte
	defer func() {
		if sentScratch != nil {
			putSentScratch(sentScratch)
		}
	}()
	for _, proc := range procs {
		if proc.HasStructuredHandler() {
			continue // DirectBridge — no text formatting needed
		}
		omit := procOmitInstance(proc, peer)
		cacheKey := instanceFormatCacheKey(proc.FormatCacheKey(), omit)
		if _, ok := fmtCache.get(cacheKey); !ok {
			targetPeer := peerForFormatting(peer, omit)
			if isUpdate {
				if sentScratch == nil {
					sentScratch = getSentScratch()
				}
				content := bgptypes.ContentConfig{Encoding: proc.Encoding(), Format: proc.Format()}
				*sentScratch = format.AppendSentMessage((*sentScratch)[:0], targetPeer, &msg, content)
				fmtCache.set(cacheKey, string(*sentScratch))
			} else {
				fmtCache.set(cacheKey, formatMessageForSubscription(encoder, targetPeer, &msg, proc.Format(), proc.Encoding()))
			}
		}
	}

	// Fire-and-forget delivery without result channels.
	// Unlike received events, sent event delivery MUST NOT block on results.
	// A plugin's event handler may send a route (e.g., RIB refresh replay),
	// which triggers onMessageSent, which delivers the "sent" event back to
	// the same plugin. Blocking here causes a deadlock: the delivery goroutine
	// is processing the original event and can't handle the re-entrant delivery.
	// No result channel = no pooled StructuredEvent return (GC handles cleanup).
	for _, proc := range procs {
		omit := procOmitInstance(proc, peer)
		var delivery process.EventDelivery
		if proc.HasStructuredHandler() {
			se := getStructuredEvent(peerForFormatting(peer, omit), &msg)
			delivery = process.EventDelivery{Event: se}
		} else {
			cacheKey := instanceFormatCacheKey(proc.FormatCacheKey(), omit)
			output, cached := fmtCache.get(cacheKey)
			if !cached {
				targetPeer := peerForFormatting(peer, omit)
				if isUpdate {
					if sentScratch == nil {
						sentScratch = getSentScratch()
					}
					content := bgptypes.ContentConfig{Encoding: proc.Encoding(), Format: proc.Format()}
					*sentScratch = format.AppendSentMessage((*sentScratch)[:0], targetPeer, &msg, content)
					output = string(*sentScratch)
				} else {
					output = formatMessageForSubscription(encoder, targetPeer, &msg, proc.Format(), proc.Encoding())
				}
			}
			delivery = process.EventDelivery{Output: output}
		}
		proc.Deliver(delivery)
	}

	// Deliver to CLI monitors lazily: only enter the helper when at least one
	// monitor is active so the closure never escapes fmtCache on the common
	// zero-monitor path.
	if hasMonitors {
		cachedJSON, hasCachedJSON := fmtCache.get(monitorFormatKey)
		deliverSentToMonitors(s, encoder, sentETID, peer, &msg, cachedJSON, isUpdate, hasCachedJSON, sentScratch)
	}
}

// deliverSentToMonitors formats and delivers a sent BGP message to matching
// CLI monitors. Reuses scratch when already acquired by onMessageSent, or
// acquires a pooled scratch lazily only when a monitor actually matches.
// Copies peer locally so the monitor closure never forces the caller's
// *plugin.PeerInfo to escape on the zero-monitor hot path.
func deliverSentToMonitors(
	s *pluginserver.Server,
	encoder *format.JSONEncoder,
	sentETID events.EventTypeID,
	peer *plugin.PeerInfo,
	msg *bgptypes.RawMessage,
	cachedJSON string,
	isUpdate, hasCachedJSON bool,
	scratch *[]byte,
) {
	peerCopy := *peer
	monitorDeliverLazyTyped(s, sentETID, events.DirSent, &peerCopy, func() string {
		if hasCachedJSON {
			return cachedJSON
		}
		if isUpdate {
			buf := scratch
			if buf == nil {
				buf = getSentScratch()
				defer putSentScratch(buf)
			}
			content := bgptypes.ContentConfig{Encoding: "json", Format: "parsed"}
			*buf = format.AppendSentMessage((*buf)[:0], &peerCopy, msg, content)
			return string(*buf)
		}
		return formatMessageForSubscription(encoder, &peerCopy, msg, "parsed", "json")
	})
}

// onPeerCongestionChange handles forward-path congestion state transitions.
// eventType is bgpevents.EventCongested or bgpevents.EventResumed.
func onPeerCongestionChange(s *pluginserver.Server, peer *plugin.PeerInfo, eventType string) {
	deliverPeerLine(s, peer, eventType, func(buf []byte, target *plugin.PeerInfo, encoding string) []byte {
		return format.AppendCongestion(buf, target, eventType, encoding)
	})
}

// onPeerConnected delivers the `connected` event: the peer's TCP connection
// is established, before any OPEN.
func onPeerConnected(s *pluginserver.Server, peer *plugin.PeerInfo) {
	deliverPeerLine(s, peer, bgpevents.EventConnected, format.AppendConnected)
}

// onPeerFSMChange delivers the `fsm` event: the peer's FSM moved from one
// RFC 4271 Section 8.2.2 state to another.
func onPeerFSMChange(s *pluginserver.Server, peer *plugin.PeerInfo, from, to fsm.State) {
	deliverPeerLine(s, peer, bgpevents.EventFSM, func(buf []byte, target *plugin.PeerInfo, encoding string) []byte {
		return format.AppendFSM(buf, target, from, to, encoding)
	})
}

// onPeerSignal delivers the `signal` event for one peer to the processes that
// subscribed to it (EventDispatcher.OnPeerSignal).
func onPeerSignal(s *pluginserver.Server, peer *plugin.PeerInfo, number int, name string) {
	deliverPeerLine(s, peer, bgpevents.EventSignal, func(buf []byte, target *plugin.PeerInfo, encoding string) []byte {
		return format.AppendSignal(buf, target, number, name, encoding)
	})
}

// deliverPeerLine delivers one per-peer event of eventType to the processes
// subscribed to it for this peer, and to the CLI monitors. render writes the
// event in one encoding into the buffer it is given. Every process takes the
// same line, a structured consumer included, as the congestion events always
// did: none of these events carries a structured form.
//
// Delivery enqueues to each process's long-lived delivery goroutine (see
// rules/goroutine-lifecycle.md) and does not wait for the writes. These events
// are emitted from the FSM callback before the OPEN goes out (connected, fsm)
// and from the hub's signal publish before the stop or reload starts (signal):
// waiting there let one slow `*` subscriber hold the OPEN, or SIGTERM, for the
// delivery timeout once per peer. Each process's queue keeps its events in the
// order they were enqueued, which is the only order a subscriber relies on. A
// failed write is logged by the delivery loop (deliverBatch), as for sent
// events.
func deliverPeerLine(s *pluginserver.Server, peer *plugin.PeerInfo, eventType string, render func(buf []byte, target *plugin.PeerInfo, encoding string) []byte) {
	if s.Context().Err() != nil {
		return // Server shutting down, skip event delivery
	}

	peerAddr := peer.AddrStr()
	typeID := events.LookupEventTypeID(eventType)
	procs := s.PeerScopedProcsInInstance(normalizeEventNetworkInstance(peer.NetworkInstance), bgpNS(), typeID, events.DirUnspecified, peerAddr, peer.Name)
	hasMonitors := s.Monitors().HasMonitors()
	if len(procs) == 0 && !hasMonitors {
		return
	}

	logger().Debug("deliverPeerLine", "peer", peerAddr, "event", eventType, "count", len(procs))

	// Pre-format once per distinct encoding and omitInstance choice.
	// Stack-local scratch; one string(scratch) conversion at the cache edge.
	var fmtCache formatCache
	var scratchArr [256]byte
	for _, proc := range procs {
		enc := proc.Encoding()
		omit := procOmitInstance(proc, peer)
		key := instanceFormatCacheKey(enc, omit)
		if _, ok := fmtCache.get(key); !ok {
			fmtCache.set(key, string(render(scratchArr[:0], peerForFormatting(peer, omit), enc)))
		}
	}

	// Enqueue without a result channel: the caller is the FSM or the signal
	// publish, and neither may wait on a plugin.
	for _, proc := range procs {
		omit := procOmitInstance(proc, peer)
		key := instanceFormatCacheKey(proc.Encoding(), omit)
		output, cached := fmtCache.get(key)
		if !cached {
			output = string(render(scratchArr[:0], peerForFormatting(peer, omit), proc.Encoding()))
		}
		proc.Deliver(process.EventDelivery{Output: output})
	}

	// Deliver to CLI monitors lazily.
	monitorDeliverLazyTyped(s, typeID, events.DirUnspecified, peer, func() string {
		if jsonOutput, ok := fmtCache.get(plugin.EncodingJSON); ok {
			return jsonOutput
		}
		return string(render(scratchArr[:0], peer, plugin.EncodingJSON))
	})
}
