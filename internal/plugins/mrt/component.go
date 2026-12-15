// Design: docs/architecture/mrt.md — daemon component lifecycle

package mrt

import (
	"log/slog"
	"net/netip"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/policygroup"
	mrtfmt "github.com/ze-software/ze/internal/mrt"
	"github.com/ze-software/ze/pkg/ze"
)

// Component writes MRT dump files by subscribing to BGP events.
// Three independent streams: updates-only, all-messages, and periodic RIB snapshots.
// Implements reactor.MessageObserver for raw wire byte delivery.
type Component struct {
	config             Config
	logger             *slog.Logger
	peerFilterSet      bool           // true when peer-filter is configured, independent of prefix count
	peerFilterPrefixes []netip.Prefix // resolved canonical prefixes for peer containment
	filterDir          int8           // -1=received only, 1=sent only, 0=both

	updates   *asyncWriter   // BGP4MP update stream (async, non-blocking)
	allMsgs   *asyncWriter   // BGP4MP all messages + state changes (async)
	routes    *mrtfmt.Writer // TABLE_DUMP_V2 periodic RIB snapshots (sync, own goroutine)
	ribDumper registry.RIBDumpCallback
	dumpMu    sync.Mutex // serializes DumpRIB: the dump command and ribDumpLoop

	stopCh chan struct{}
	wg     sync.WaitGroup
	unsubs []func()
}

// New creates an MRT component with the given config.
func New(cfg Config, logger *slog.Logger) *Component {
	if logger == nil {
		logger = slog.Default()
	}
	c := &Component{
		config: cfg,
		logger: logger,
		stopCh: make(chan struct{}),
		// The BGP RIB plugin registers the snapshot provider from its own
		// init(); nil when no RIB is linked, and DumpRIB then writes nothing.
		ribDumper: registry.GetRIBDumpCallback(),
	}
	switch {
	case cfg.PeerFilterSet:
		c.peerFilterSet = true
		c.peerFilterPrefixes = slices.Clone(cfg.PeerFilterPrefixes)
	case len(cfg.PeerFilterPrefixes) > 0:
		c.peerFilterSet = true
		c.peerFilterPrefixes = slices.Clone(cfg.PeerFilterPrefixes)
	case len(cfg.PeerFilter) > 0:
		c.peerFilterSet = true
		res, err := policygroup.ResolveStatic(peerFilterLeafPath, cfg.PeerFilter, policygroup.Lookup{})
		if err != nil {
			c.logger.Error("mrt: invalid peer-filter; failing closed to record no peer messages",
				"code", diagnostic.CodeConfigPluginVerify, "error", err)
		} else {
			c.peerFilterPrefixes = resolvedPeerFilterPrefixes(res)
		}
	}
	switch cfg.Direction {
	case "received":
		c.filterDir = -1
	case "sent":
		c.filterDir = 1
	}
	return c
}

// Start opens writers and subscribes to BGP state change events on the bus.
// Raw BGP messages arrive via OnBGPMessage (reactor.MessageObserver), not the bus.
func (c *Component) Start(bus ze.EventBus) {
	if c.config.IsEmpty() {
		c.logger.Debug("mrt: no dump streams configured, idle")
		return
	}

	if c.config.hasUpdates() {
		w := mrtfmt.NewWriter(c.config.UpdatesPath,
			mrtfmt.WithInterval(c.config.UpdatesInterval))
		c.updates = newAsyncWriter(w, c.logger)
	}
	if c.config.hasAll() {
		w := mrtfmt.NewWriter(c.config.AllPath,
			mrtfmt.WithInterval(c.config.AllInterval))
		c.allMsgs = newAsyncWriter(w, c.logger)
	}
	if c.config.hasRoutes() {
		c.routes = mrtfmt.NewWriter(c.config.RoutesPath)
	}

	if c.config.hasRoutes() {
		c.wg.Add(1)
		go c.ribDumpLoop()
	}

	c.logger.Info("mrt: started",
		"updates", c.config.hasUpdates(),
		"all", c.config.hasAll(),
		"routes", c.config.hasRoutes())
}

// OnBGPMessage implements reactor.MessageObserver.
// Called synchronously with the complete original BGP header and body.
// The caller MUST supply its direction-specific MessageContextID and MUST keep
// rawBytes valid until return; the recorder copies it into its own pooled record.
func (c *Component) OnBGPMessage(peer *plugin.PeerInfo, msgType msgtype.MessageType, sent bool, rawBytes []byte) {
	if c.updates == nil && c.allMsgs == nil {
		return
	}
	if !c.shouldRecord(peer, sent) {
		return
	}
	if len(rawBytes) > maxBGPMessageLen {
		c.logger.Warn("mrt: BGP message exceeds maximum message length", "size", len(rawBytes))
		return
	}
	if len(rawBytes) < 19 {
		c.logger.Warn("mrt: incomplete BGP message", "size", len(rawBytes))
		return
	}

	isUpdate := msgType == msgtype.TypeUPDATE

	pb := getBuf()
	defer bufPool.Put(pb)

	now := time.Now()
	addPath := false
	if isUpdate {
		addPath = updateAddPath(rawBytes[19:], peer.MessageContextID)
	}
	as4 := messageAS4(peer.MessageContextID)
	typ, subtype := c.bgp4mpTypeSubtypeFor(addPath, as4)
	if sent {
		subtype = localSubtype(subtype)
	}

	var ipBuf [32]byte
	var hdr mrtfmt.BGP4MPHeader
	peerInfoToHeader(peer, ipBuf[:], &hdr)
	if !as4 {
		// RFC 6793 Section 4.1: a 4-byte ASN cannot be written into a 2-byte
		// BGP4MP_MESSAGE header field; map >65535 to AS_TRANS (23456).
		if hdr.PeerAS > 0xFFFF {
			hdr.PeerAS = 23456
		}
		if hdr.LocalAS > 0xFFFF {
			hdr.LocalAS = 23456
		}
	}
	off := c.headerSize()
	// RFC 6396 Section 4.4.2: "Only one BGP message SHALL be encoded in the
	// BGP4MP_MESSAGE Subtype." Never reconstruct or split the observed packet.
	msgLen := mrtfmt.WriteBGP4MPMessage(pb.b, off, &hdr, as4, rawBytes)
	total := off + msgLen
	if total > len(pb.b) {
		// Defense in depth: pb.b is sized to the maximum possible record
		// (maxRecordLen), so this cannot happen today. Guard anyway so a future
		// header change can never turn OnBGPMessage into a panic on a peer's
		// oversized message (the reslice below would be out of range).
		c.logger.Warn("mrt: record exceeds buffer, dropping",
			"size", total, "cap", len(pb.b))
		return
	}
	record := pb.b[:total]
	writeHeader(record, c.config.ExtendedTimestamp, now, typ, subtype, msgLen)

	if c.updates != nil && isUpdate {
		c.updates.Write(record)
	}
	if c.allMsgs != nil {
		c.allMsgs.Write(record)
	}
}

// onBGPMessageAny is the any-typed bridge from the coordinator callback.
func (c *Component) onBGPMessageAny(peer any, msgType uint8, sent bool, rawBytes []byte) {
	pi, ok := peer.(*plugin.PeerInfo)
	if !ok || pi == nil {
		return
	}
	c.OnBGPMessage(pi, msgtype.MessageType(msgType), sent, rawBytes)
}

// onPeerEstablished records a BGP4MP_STATE_CHANGE_AS4 (Idle -> Established).
func (c *Component) onPeerEstablished(peer any) {
	pi, ok := peer.(*plugin.PeerInfo)
	if !ok {
		c.logger.Warn("mrt: BGP state change not recorded: the peer arrived as an unexpected type",
			"event", "established", "type", reflect.TypeOf(peer))
		return
	}
	if pi == nil {
		c.logger.Warn("mrt: BGP state change not recorded: the peer is nil", "event", "established")
		return
	}
	c.writeStateChange(pi, mrtfmt.FSMIdle, mrtfmt.FSMEstablished)
}

// onPeerClosed records a BGP4MP_STATE_CHANGE_AS4 (Established -> Idle).
func (c *Component) onPeerClosed(peer any) {
	pi, ok := peer.(*plugin.PeerInfo)
	if !ok {
		c.logger.Warn("mrt: BGP state change not recorded: the peer arrived as an unexpected type",
			"event", "closed", "type", reflect.TypeOf(peer))
		return
	}
	if pi == nil {
		c.logger.Warn("mrt: BGP state change not recorded: the peer is nil", "event", "closed")
		return
	}
	c.writeStateChange(pi, mrtfmt.FSMEstablished, mrtfmt.FSMIdle)
}

func (c *Component) shouldRecord(peer *plugin.PeerInfo, sent bool) bool {
	if c.filterDir == -1 && sent {
		return false
	}
	if c.filterDir == 1 && !sent {
		return false
	}
	if !c.peerFilterSet {
		return true
	}
	addr := peer.Address.WithZone("").Unmap()
	if !addr.IsValid() {
		return false
	}
	for _, p := range c.peerFilterPrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

func (c *Component) writeStateChange(peer *plugin.PeerInfo, oldState, newState uint16) {
	if c.allMsgs == nil {
		return
	}

	pb := getBuf()
	defer bufPool.Put(pb)

	typ := mrtfmt.TypeBGP4MP
	if c.config.ExtendedTimestamp {
		typ = mrtfmt.TypeBGP4MPET
	}

	var ipBuf [32]byte
	var hdr mrtfmt.BGP4MPHeader
	peerInfoToHeader(peer, ipBuf[:], &hdr)
	off := c.headerSize()
	now := time.Now()
	msgLen := mrtfmt.WriteBGP4MPStateChange(pb.b, off, &hdr, true, oldState, newState)
	writeHeader(pb.b, c.config.ExtendedTimestamp, now, typ, mrtfmt.BGP4MPStateChangeAS4, msgLen)

	c.allMsgs.Write(pb.b[:off+msgLen])
}

// Stop unsubscribes from events, stops the RIB dump loop, and closes all writers.
func (c *Component) Stop() {
	for _, unsub := range c.unsubs {
		unsub()
	}
	c.unsubs = nil

	close(c.stopCh)
	c.wg.Wait()

	c.closeWriters()
	c.logger.Info("mrt: stopped")
}

func (c *Component) closeWriters() {
	if c.updates != nil {
		if err := c.updates.Close(); err != nil {
			c.logger.Warn("mrt: close updates writer", "error", err)
		}
	}
	if c.allMsgs != nil {
		if err := c.allMsgs.Close(); err != nil {
			c.logger.Warn("mrt: close all writer", "error", err)
		}
	}
	if c.routes != nil {
		if err := c.routes.Close(); err != nil {
			c.logger.Warn("mrt: close routes writer", "error", err)
		}
	}
}

func (c *Component) ribDumpLoop() {
	defer c.wg.Done()
	ticker := time.NewTicker(c.config.RoutesInterval)
	defer ticker.Stop()

	for {
		select {
		case <-c.stopCh:
			return
		case <-ticker.C:
			c.DumpRIB()
		}
	}
}
