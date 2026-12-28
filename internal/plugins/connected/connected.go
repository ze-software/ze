// Design: docs/architecture/rib/unified-locrib.md -- connected route observation and redistribution
// Related: events/events.go -- typed EventBus handle for route-change

package connected

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routeinstall"
	connectedevents "github.com/ze-software/ze/internal/plugins/connected/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

const pluginName = "connected"

var sourcesOnce sync.Once

func registerConnectedSources() {
	sourcesOnce.Do(func() {
		_ = redistribute.RegisterSource(redistribute.RouteSource{
			Name:           pluginName,
			Protocol:       pluginName,
			Description:    "directly connected interface routes",
			InstanceRoutes: true,
		})
	})
}

type addrPayload struct {
	Name         string `json:"name"`
	Unit         int    `json:"unit"`
	Index        int    `json:"index"`
	Address      string `json:"address"`
	PrefixLength int    `json:"prefix-length"`
	Family       string `json:"family"`
	Managed      bool   `json:"managed"`
	// TableID is the route table of the network instance, in the events of the
	// named instances alone.
	TableID uint32 `json:"table-id"`
}

// prefixSet holds, for each connected prefix of one route table, the addresses
// that cover it.
type prefixSet = map[netip.Prefix]map[connectedAddr]struct{}

type routeObserver struct {
	// publish consumes the batch synchronously. It MUST finish encoding or
	// dispatching before returning: announceID returns the batch to its pool.
	// Nil disables redistribution, as a nil bus does in newRouteObserver.
	publish func(*redistevents.RouteChangeBatch) (int, error)
	// reportReplay reports a complete replay's outcome under emitMu. Nil
	// disables reporting for an observer with no SDK connection.
	reportReplay func(error) error
	// reportRefused reports an address event of a named instance that was
	// refused, under emitMu. Nil disables reporting, as for reportReplay.
	reportRefused func(error) error

	mu sync.Mutex
	// emitMu orders each complete address change, replay and retirement.
	// Retirement drains accepted publications before its withdrawals; later
	// events cannot revive the retired observer. An address set cannot change
	// ahead of an earlier publication for the same prefix either.
	// Address handlers MUST hold it through insertPath/removePath and announce.
	emitMu  sync.RWMutex
	retired bool // guarded by emitMu; set only after all stop withdrawals succeed.
	// prefixes holds, for each connected prefix of the default instance, the
	// addresses that cover it.
	// It is a SET rather than a count of events, because the kernel announces
	// one address more than once: the iface monitor's startup dump can overlap
	// a live RTM_NEWADDR for the same address, and an IPv6 address is
	// re-announced each time its lifetimes change. Counting those would leave a
	// prefix in the Loc-RIB after its last address went.
	prefixes prefixSet
	// members holds the same for each named network instance, by its route table.
	// A table with no prefix left has no entry.
	members map[uint32]prefixSet

	// loc and remote are where a connected prefix is published: the shared
	// Loc-RIB in-process, or the engine over RPC when connected runs forked.
	// See locrib.go.
	loc    *locrib.RIB
	remote routeSink
	// instances opens the store of a named instance, and opened keeps each one
	// opened, by route table. Both are guarded by emitMu once events flow.
	instances   instanceStores
	opened      map[uint32]routeStore
	retiredByTx map[string][]retiredTableSnapshot
}

// connectedAddr names one address on one interface unit, the identity the
// prefix set counts.
type connectedAddr struct {
	name    string
	unit    int
	address netip.Addr
}

func newRouteObserver(bus ze.EventBus) *routeObserver {
	o := &routeObserver{
		prefixes: make(prefixSet),
		members:  make(map[uint32]prefixSet),
		opened:   make(map[uint32]routeStore),
	}
	if bus != nil {
		o.publish = func(batch *redistevents.RouteChangeBatch) (int, error) {
			return connectedevents.RouteChange.Emit(bus, batch)
		}
	}
	return o
}

func (o *routeObserver) handleAddrAdded(payload any) {
	p, ok := o.parsePayload(payload)
	if !ok {
		return
	}
	key, prefix, ok := o.toNetworkPrefix(p)
	if !ok {
		return
	}
	o.emitMu.Lock()
	defer o.emitMu.Unlock()
	if o.retired {
		return
	}
	if first := o.cover(networkinstance.DefaultTableID, prefix, key); first {
		// The prefix becomes visible to route arbitration and to recursive
		// next-hop resolution the first time an address covers it, and stays
		// visible until the last one goes. Redistribution follows that prefix
		// lifetime, independently of changes to its covering devices.
		o.announce(redistevents.ActionAdd, tableRoute{table: networkinstance.DefaultTableID, prefix: prefix})
	}
}

func (o *routeObserver) handleAddrRemoved(payload any) {
	p, ok := o.parsePayload(payload)
	if !ok {
		return
	}
	key, prefix, ok := o.toNetworkPrefix(p)
	if !ok {
		return
	}
	o.emitMu.Lock()
	defer o.emitMu.Unlock()
	if o.retired {
		return
	}
	if last := o.uncover(networkinstance.DefaultTableID, prefix, key); last {
		o.announce(redistevents.ActionRemove, tableRoute{table: networkinstance.DefaultTableID, prefix: prefix})
	}
}

// cover records that the address key covers prefix in table, publishes the path
// when that changes its devices, and reports whether key is the first address of
// the prefix there. The caller MUST hold emitMu.
func (o *routeObserver) cover(table uint32, prefix netip.Prefix, key connectedAddr) bool {
	o.mu.Lock()
	prefixes := o.prefixesOf(table)
	if prefixes == nil {
		prefixes = make(prefixSet)
		o.members[table] = prefixes
	}
	covering := prefixes[prefix]
	if covering == nil {
		covering = make(map[connectedAddr]struct{})
		prefixes[prefix] = covering
	}
	_, known := covering[key]
	if known {
		o.mu.Unlock()
		return false
	}
	newDevice := !coversDevice(covering, key)
	covering[key] = struct{}{}
	first := len(covering) == 1
	o.mu.Unlock()
	if newDevice {
		// One prefix path carries every covering device. Another address on
		// the same device changes neither that path nor redistribution.
		o.insertPath(table, prefix, covering)
	}
	return first
}

// uncover is the reverse of cover: it reports whether key was the last address of
// the prefix in table, whose path it then withdrew. The caller MUST hold emitMu.
func (o *routeObserver) uncover(table uint32, prefix netip.Prefix, key connectedAddr) bool {
	o.mu.Lock()
	prefixes := o.prefixesOf(table)
	covering, held := prefixes[prefix]
	if !held {
		// A removal for a prefix no address covers withdraws nothing: the
		// prefix was never inserted, or its last address already went.
		o.mu.Unlock()
		return false
	}
	_, known := covering[key]
	if !known {
		o.mu.Unlock()
		return false
	}
	delete(covering, key)
	last := len(covering) == 0
	if last {
		delete(prefixes, prefix)
		if len(prefixes) == 0 {
			delete(o.members, table)
		}
	}
	deviceRemoved := !coversDevice(covering, key)
	o.mu.Unlock()
	if last {
		o.removePath(table, prefix)
		return true
	}
	if deviceRemoved {
		o.insertPath(table, prefix, covering)
	}
	return false
}

// coversDevice reports whether an address still covers the named device.
func coversDevice(covering map[connectedAddr]struct{}, key connectedAddr) bool {
	for address := range covering {
		if address.name != key.name {
			continue
		}
		if address.unit == key.unit {
			return true
		}
	}
	return false
}

func (o *routeObserver) parsePayload(payload any) (addrPayload, bool) {
	var p addrPayload
	data, ok := payload.([]byte)
	if !ok {
		s, ok2 := payload.(string)
		if !ok2 {
			return p, false
		}

		data = []byte(s)
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return p, false
	}
	return p, true
}

// toNetworkPrefix answers the address an event names, as the key the prefix
// set counts, and the connected prefix that address covers.
func (o *routeObserver) toNetworkPrefix(p addrPayload) (connectedAddr, netip.Prefix, bool) {
	addr, err := netip.ParseAddr(p.Address)
	if err != nil {
		return connectedAddr{}, netip.Prefix{}, false
	}
	addr = addr.Unmap()
	if p.PrefixLength <= 0 {
		return connectedAddr{}, netip.Prefix{}, false
	}
	prefix, err := addr.Prefix(p.PrefixLength)
	if err != nil {
		return connectedAddr{}, netip.Prefix{}, false
	}
	return connectedAddr{name: p.Name, unit: p.Unit, address: addr}, prefix, true
}

// announce offers one change of route to redistribution, and logs a refusal.
func (o *routeObserver) announce(action redistevents.RouteAction, route tableRoute) {
	if err := o.announceID(action, route, 0); err != nil {
		logger().Warn("connected: route-change emit failed", "error", err)
	}
}

// announceID emits a single-prefix batch tagged with replayID (0 for the normal
// incremental path; nonzero echoes a redistribute ReplayRequest so the
// orchestrator can replay to a newly-established peer or to a destination
// consumer that registered after this producer emitted). The entry states the
// table of route, because a redistribution rule matches the routes of its own
// table alone.
func (o *routeObserver) announceID(action redistevents.RouteAction, route tableRoute, replayID uint64) error {
	if o.publish == nil {
		return nil
	}
	prefix := route.prefix
	// The prefix is in the Loc-RIB whatever its address, because the kernel
	// holds its route; it only never reaches the redistribution feed.
	if !redistributable(prefix) {
		return nil
	}
	var fam family.Family
	if prefix.Addr().Is4() {
		fam = family.IPv4Unicast
	} else {
		fam = family.IPv6Unicast
	}
	b := redistevents.AcquireBatch()
	defer redistevents.ReleaseBatch(b)
	b.Protocol = connectedevents.ProtocolID
	b.AFI = uint16(fam.AFI)
	b.SAFI = uint8(fam.SAFI)
	b.ReplayID = replayID
	b.Entries = append(b.Entries, redistevents.RouteChangeEntry{
		Action:         action,
		Prefix:         prefix,
		Table:          route.table,
		SourceInstance: pathInstance,
	})
	_, err := o.publish(b)
	return err
}

// redistributable reports whether a connected prefix may be offered to the
// redistribute orchestrator. It refuses the set FRR's zebra never hands a
// redistribute client, zebra_check_addr in zebra/zebra_rib.c, which
// zebra_redistribute_add and redistribute_update (zebra/redistribute.c) call
// before they send a route:
//
//	if (IPV4_NET127(addr) || IN_CLASSD(addr) ||
//	    (IPV4_LINKLOCAL(addr) && !IPV4_CLASS_E(addr)))
//		return 0;
//	...
//	if (IN6_IS_ADDR_LOOPBACK(&p->u.prefix6))
//		return 0;
//	if (IN6_IS_ADDR_LINKLOCAL(&p->u.prefix6))
//		return 0;
//
// It also refuses the zero network 0/8, which BIRD's ip4_classify (lib/ip.c)
// answers IADDR_INVALID, so BIRD never learns such an interface address at
// all. A prefix is judged by its network address, as zebra judges rn->p.
func redistributable(prefix netip.Prefix) bool {
	addr := prefix.Addr()
	if addr.IsLoopback() {
		return false
	}
	if addr.IsLinkLocalUnicast() {
		return false
	}
	if addr.IsMulticast() {
		return false
	}
	if addr.Is4() && addr.As4()[0] == 0 {
		return false
	}
	return true
}

// reemitAll re-emits every currently-connected prefix as an add tagged with
// replayID, so the redistribute orchestrator can replay them to a peer that
// establishes after the original emit. Reflects the CURRENT live set (a prefix
// removed before the peer joined is simply absent). A zero replayID is a no-op
// (the orchestrator only allocates nonzero tokens).
func (o *routeObserver) reemitAll(replayID uint64) error {
	if o.publish == nil {
		return nil
	}
	if replayID == 0 {
		return nil
	}
	o.emitMu.Lock()
	defer o.emitMu.Unlock()
	if o.retired {
		return nil
	}
	var replayFailure error
	for _, route := range o.currentRoutes() {
		if err := o.announceID(redistevents.ActionAdd, route, replayID); err != nil {
			logger().Warn("connected: route-change replay failed", "error", err,
				"prefix", route.String(), "code", diagnostic.CodeDoctorPluginPanic, "fix", connectedReplayFix)
			if replayFailure == nil {
				replayFailure = fmt.Errorf("prefix %s: %w", route, err)
			}
		}
	}
	if o.reportReplay != nil {
		return o.reportReplay(replayFailure)
	}
	return replayFailure
}

func runConnectedPlugin(conn net.Conn) int {
	ctx, cancel := sdk.SignalContext()
	defer cancel()
	return runConnectedPluginWithStores(ctx, conn, locrib.Default, locrib.DefaultTables)
}

// runConnectedPluginWithContext runs the connected plugin bound to ctx and loc.
// When loc is nil (forked subprocess), connected prefixes ship to the engine
// over a routeinstall.Sink bound to ctx so stopping the plugin unblocks pending
// RPCs.
func runConnectedPluginWithContext(ctx context.Context, conn net.Conn, loc *locrib.RIB) int {
	return runConnectedPluginWithRIB(ctx, conn, func() *locrib.RIB { return loc })
}

// runConnectedPluginWithRIB runs the connected plugin bound to ctx, resolving
// the target Loc-RIB once on first Stage 2 OnConfigure so Stage 1 aborts never
// allocate locrib.Default() or touch local paths.
func runConnectedPluginWithRIB(ctx context.Context, conn net.Conn, resolveLocRIB func() *locrib.RIB) int {
	return runConnectedPluginWithStores(ctx, conn, resolveLocRIB, nil)
}

// runConnectedPluginWithStores is runConnectedPluginWithRIB with the set that holds
// the Loc-RIB of each named network instance. A nil resolveTables, or one that
// answers nil, leaves an in-process run with the main table alone: it refuses an address
// of a named instance with a warning.
func runConnectedPluginWithStores(ctx context.Context, conn net.Conn, resolveLocRIB func() *locrib.RIB, resolveTables func() *locrib.TableSet) int {
	p := sdk.NewWithConn(pluginName, conn)
	defer func() { _ = p.Close() }()

	obs := newRouteObserver(nil)
	initialized := false
	defer func() {
		if !initialized {
			return
		}
		obs.withdrawLocalPaths()
	}()

	followInterfaceAddresses(ctx, p, obs)

	// The connected container is empty: the plugin keeps WantsConfig so the
	// root autoloads it and counts it as a consumer, and a reload has nothing
	// for it to apply.
	p.DeclareAppliesNothing("its config container holds no leaf")
	p.OnConfigure(func(_ []sdk.ConfigSection) error {
		if initialized {
			return nil
		}
		// Connected prefixes are published into the shared Loc-RIB. In-process
		// that is locrib.Default(); forked, it answers nil and the operations
		// travel to the engine over the route-install RPC, which rebuilds the
		// Path in the engine's own Loc-RIB.
		var loc *locrib.RIB
		if resolveLocRIB != nil {
			loc = resolveLocRIB()
		}
		var remote routeSink
		if loc == nil {
			remote = routeinstall.New(ctx, p)
		}
		obs.setLocRIB(loc, remote)
		if loc == nil {
			obs.setInstanceStores(forkedInstanceStores(ctx, p))
		} else if resolveTables != nil {
			obs.setInstanceStores(localInstanceStores(resolveTables()))
		}
		initialized = true
		return nil
	})

	// The observer answers show rib connected from the prefixes it holds, the
	// same state in-process and forked (show_rib_provider.go).
	p.OnExecuteInstanceCommand(func(instance sdk.CommandInstance, _, name string, _ []string, _ string, pipes []sdk.PipeOperation) (string, any, error) {
		return obs.executeCommand(instance, name, pipes)
	})

	p.OnConfigCommitted(func(txID string) error {
		obs.clearRetired(txID)
		return nil
	})

	p.OnConfigOperationApply(func(input sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) {
		if input.Operation.Type != rpc.OperationSectionRetire {
			return nil, fmt.Errorf("connected: unexpected config operation %q", input.Operation.Type)
		}
		tables, err := retiredConnectedTableIDs(input.Operation.Params.Config)
		if err != nil {
			return nil, fmt.Errorf("connected: decode section-retire payload: %w", err)
		}
		if len(tables) > 0 {
			obs.retireTablesForTx(input.TransactionID, tables)
		}
		return &sdk.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
	})

	p.OnConfigOperationRollback(func(input sdk.ConfigOperationRollbackInput) error {
		if !slices.ContainsFunc(input.Operations, func(op rpc.ConfigOperation) bool {
			return op.Type == rpc.OperationSectionRetire
		}) {
			return nil
		}
		return obs.rollbackRetired(input.TransactionID)
	})

	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig: []string{pluginName},
		Sends:       connectedSends(),
		Receives:    connectedReceives(),
		Commands:    commandDecls(),
		ConfigOperations: []rpc.ConfigOperationDecl{{
			Root:       pluginName,
			Decompose:  false,
			Operations: []rpc.ConfigOperationType{rpc.OperationSectionRetire},
		}},
	}); err != nil {
		logger().Error("connected plugin failed", "error", err)
		return 1
	}
	return 0
}
