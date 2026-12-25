// Design: docs/architecture/forked-route-install.md -- forked route install via Loc-RIB RPC
//
// Package routeinstall provides the RouteSink a FORKED route-installing plugin
// (BGP RIB, OSPF, IS-IS, static, connected, RSVP-TE) uses in place of a direct Loc-RIB
// write. In-process, an installer writes locrib.Default() directly; in a forked
// subprocess locrib.Default() is nil (default.go, guarded on ze.plugin.hub.token),
// so the installer holds one of these sinks instead and each insert/remove is
// shipped to the engine over the ze-plugin-engine:route-install / :route-remove
// RPC. The engine re-resolves the protocol NAME to its own ProtocolID
// (redistevents IDs are per-process) and applies the op to its real Loc-RIB,
// where sysrib programs the kernel.
package routeinstall

import (
	"context"
	"net/netip"
	"sync"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/nexthop"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var logger = slogutil.LazyLoggerWithDesc("routeinstall", "System RIB route installation sink")

// Client is the subset of the plugin SDK the sink needs. *sdk.Plugin satisfies it;
// tests supply a capture/mock. Kept narrow so this package does not depend on the
// whole SDK surface.
type Client interface {
	RouteInstall(ctx context.Context, routes []rpc.RouteInstallEntry) (uint32, error)
	RouteRemove(ctx context.Context, routes []rpc.RouteRemoveEntry) (uint32, error)
	Close() error
}

// Sink ships Loc-RIB install/remove operations to the engine over RPC. It matches
// the method set the OSPF and IS-IS SPF installers expect from their local
// RouteSink interface, so a forked installer can swap a *locrib.RIB for a *Sink.
//
// InsertForward/Remove BUFFER their operations; the installer calls Flush once per
// SPF Apply so a whole route delta travels in one route-install + one route-remove
// RPC instead of one round-trip per next-hop (R-1). The buffers are mutex-guarded:
// in production a single SPF goroutine drives one Sink (and the two IS-IS address
// families share it sequentially), but the lock keeps a future off-thread caller
// race-free.
type Sink struct {
	ctx     context.Context
	client  Client
	tableID uint32 // Table every entry names.

	mu       sync.Mutex
	installs []rpc.RouteInstallEntry
	removes  []rpc.RouteRemoveEntry
}

// maxFlushAttempts bounds the per-batch RPC retries in Flush (transient tolerance).
const maxFlushAttempts = 3

// New builds a Sink that dispatches over client using ctx for every RPC. Every
// entry it sends names the main table.
// The caller MUST pass the plugin's run context (never context.Background())
// so stopping the plugin unblocks any in-flight route-install or route-remove
// RPC. RPC retries are bounded; a persistent failure while ctx is live closes
// the client to force engine-side route withdrawal, whereas cancellation of
// ctx ends the flush quietly without treating orderly shutdown as a failure.
func New(ctx context.Context, client Client) *Sink {
	if ctx == nil {
		panic("BUG: routeinstall.New: nil context")
	}
	return NewForTable(ctx, client, networkinstance.DefaultTableID)
}

// NewForTable is New for a sink whose entries name table, the route table of a
// network instance. The engine refuses an entry whose table no route can name
// (networkinstance.ValidateRouteTable).
func NewForTable(ctx context.Context, client Client, table uint32) *Sink {
	if ctx == nil {
		panic("BUG: routeinstall.NewForTable: nil context")
	}
	return &Sink{ctx: ctx, client: client, tableID: table}
}

// InsertForward buffers one route for the next Flush. The protocol NAME is carried
// (redistevents.ProtocolName(p.Source)); the engine re-resolves it to its own
// ProtocolID.
func (s *Sink) InsertForward(fam family.Family, prefix netip.Prefix, p locrib.Path) {
	entry := rpc.RouteInstallEntry{
		Protocol:           redistevents.ProtocolName(p.Source),
		AFI:                uint16(fam.AFI),
		SAFI:               uint8(fam.SAFI),
		Prefix:             prefix.String(),
		Instance:           p.Instance,
		TableID:            s.tableID,
		NextHopTableID:     p.NextHopTableID,
		NextHop:            addrString(p.NextHop),
		Interface:          p.Interface,
		OnLink:             p.OnLink,
		Weight:             p.Weight,
		RouteType:          uint8(p.RouteType),
		DistanceOverride:   distanceOverride(p),
		Metric:             p.Metric,
		Labels:             p.Labels,
		PathMTU:            p.PathMTU,
		SRv6SID:            addrString(p.SRv6SID),
		IsEBGP:             p.IsEBGP,
		IsBGP:              p.IsBGP,
		AIGP:               p.AIGP,
		AIGPPresent:        p.AIGPPresent,
		MetricRecursive:    p.MetricRecursive,
		LocalAggregate:     p.LocalAggregate,
		ECMP:               wireNextHops(p.ECMP),
		BackupNextHop:      addrString(p.BackupNextHop),
		BackupRepairLabels: p.BackupRepairLabels,
		BackupInterface:    p.BackupInterface,
		BackupOnLink:       p.BackupOnLink,
		Tag:                p.Tag,
		HasTag:             p.HasTag,
		Level:              uint8(p.Level),
		OSPFRouteType:      uint8(p.OSPFRouteType),
	}
	s.mu.Lock()
	s.installs = append(s.installs, entry)
	s.mu.Unlock()
}

// Remove buffers one (Source, Instance) withdrawal for the next Flush.
func (s *Sink) Remove(fam family.Family, prefix netip.Prefix, source redistevents.ProtocolID, instance uint32) {
	entry := rpc.RouteRemoveEntry{
		Protocol: redistevents.ProtocolName(source),
		AFI:      uint16(fam.AFI),
		SAFI:     uint8(fam.SAFI),
		Prefix:   prefix.String(),
		Instance: instance,
		TableID:  s.tableID,
	}
	s.mu.Lock()
	s.removes = append(s.removes, entry)
	s.mu.Unlock()
}

// Flush ships all buffered installs and removes as one route-install and one
// route-remove RPC, then clears the buffers. Called by the installer at the end of
// each SPF Apply (and RemoveAll). Installs are sent before removes so a
// within-delta prefix churn settles on the new paths; because a single SPF
// goroutine drives one Sink, that order holds (the mutex only guards the slice
// swap against a future off-thread caller, not ordering across concurrent flushes).
//
// A transient RPC error is retried up to maxFlushAttempts (engine busy / timeout on
// the local mux). A persistent error while the Sink's run context is still live
// closes the client so the plugin's read loop exits and engine-side disconnect
// cleanup withdraws its routes. An RPC refusal does not itself mean the connection
// is dead; without the explicit close a failed withdrawal could leave a stale route
// indefinitely. When the Sink's own run context has ended, Flush stops quietly
// without retrying or closing the client.
func (s *Sink) Flush() {
	s.mu.Lock()
	installs := s.installs
	removes := s.removes
	s.installs = nil
	s.removes = nil
	s.mu.Unlock()

	if len(installs) > 0 {
		if !s.send("route-install", len(installs), func() error {
			_, err := s.client.RouteInstall(s.ctx, installs)
			return err
		}) {
			return
		}
	}
	if len(removes) > 0 {
		s.send("route-remove", len(removes), func() error {
			_, err := s.client.RouteRemove(s.ctx, removes)
			return err
		})
	}
}

// send runs fn up to maxFlushAttempts times, tolerating a transient error. See
// Flush for the persistent-failure recovery contract. Ending because s.ctx was
// canceled is an orderly plugin stop, never a persistent RPC failure.
func (s *Sink) send(op string, n int, fn func() error) bool {
	if s.ctx.Err() != nil {
		return false
	}
	var err error
	for attempt := 1; attempt <= maxFlushAttempts; attempt++ {
		if err = fn(); err == nil {
			return true
		}
		if s.ctx.Err() != nil {
			return false
		}
	}
	logger().Warn("forked route flush failed after retries", "op", op, "routes", n, "attempts", maxFlushAttempts, "error", err)
	if closeErr := s.client.Close(); closeErr != nil {
		logger().Warn("closing failed route-install connection", "error", closeErr)
	}
	return false
}

// wireNextHops renders a Path's equal-cost set for the wire. Nil stays nil, so a
// single-next-hop route carries no ecmp key at all.
func wireNextHops(set []nexthop.NextHop) []rpc.RouteNextHop {
	if len(set) == 0 {
		return nil
	}
	out := make([]rpc.RouteNextHop, 0, len(set))
	for _, nh := range set {
		out = append(out, rpc.RouteNextHop{
			NextHop:   addrString(nh.Addr),
			Interface: nh.Interface,
			OnLink:    nh.OnLink,
			Weight:    nh.Weight,
		})
	}
	return out
}

// addrString renders a next-hop for the wire; an invalid Addr (zero value, "no
// next-hop"/directly-connected) becomes the empty string, which the entry omits.
func addrString(a netip.Addr) string {
	if !a.IsValid() {
		return ""
	}
	return a.String()
}

// distanceOverride returns the route's own distance for the wire, or nil when
// the route has none and the engine's Loc-RIB ranks it at its protocol's
// declared distance.
func distanceOverride(p locrib.Path) *uint8 {
	if !p.HasDistanceOverride {
		return nil
	}
	d := p.DistanceOverride
	return &d
}
