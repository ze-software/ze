// Design: docs/features/interfaces.md — Interface plugin registration
// Overview: iface.go — shared types and topic constants

package iface

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/config/system"
	tx "github.com/ze-software/ze/internal/component/config/transaction"
	ifaceyang "github.com/ze-software/ze/internal/component/iface/yang"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/dnssource"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/health"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/observation"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/internal/core/textbuf"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
	"github.com/ze-software/ze/pkg/zefs"
)

func ifaceSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: sysctlevents.Namespace + ":" + sysctlevents.EventDefault},
		{Message: sysctlevents.Namespace + ":" + sysctlevents.EventClearSourceDefaults},
		{Message: sysctlevents.Namespace + ":" + sysctlevents.EventClearProfileDefaults},
		{Message: sysctlevents.Namespace + ":" + sysctlevents.EventSet},
		{Message: dnssource.Namespace + ":" + dnssource.SnapshotRequestEventType},
		{Message: dnssource.Namespace + ":" + dnssource.PublicationEventType},
		{Message: ifaceevents.Namespace + ":" + ifaceevents.EventRollback},
		{Message: ifaceevents.Namespace + ":" + ifaceevents.EventCreated},
		{Message: ifaceevents.Namespace + ":" + ifaceevents.EventUp},
		{Message: ifaceevents.Namespace + ":" + ifaceevents.EventDown},
		{Message: ifaceevents.Namespace + ":" + ifaceevents.EventAddrAdded},
		{Message: ifaceevents.Namespace + ":" + ifaceevents.EventAddrRemoved},
		{Message: ifaceevents.Namespace + ":" + ifaceevents.EventInstanceAddrAdded},
		{Message: ifaceevents.Namespace + ":" + ifaceevents.EventInstanceAddrRemoved},
		{Message: ifaceevents.Namespace + ":" + ifaceevents.EventRouterDiscovered},
		{Message: ifaceevents.Namespace + ":" + ifaceevents.EventRouterLost},
		{Message: ifaceevents.Namespace + ":" + ifaceevents.EventNDUserOption},
	}
}

// pppoeClientResolverOrigin is the resolv.conf origin of the servers a PPPoE
// client learns from IPCP (RFC 1877). Rank 300 lists them after the DHCPv4
// (100) and DHCPv6 (200) leases, so adding PPP never reorders the servers a
// DHCP client already supplies.
var pppoeClientResolverOrigin = system.RegisterResolverOrigin("ppp", 300)

// raResolverOrigin is the resolv.conf origin of the servers RDNSS options
// carry in the Router Advertisements a unit with accept-ra accepts (RFC
// 8106). Rank 400 lists them after DHCPv4, DHCPv6 and PPP.
// RFC 8106 Section 5.3.1: "The DNS options from RAs and DHCP SHOULD be
// stored in the DNS Repository and Resolver Repository so that information
// from DHCP appears there first and therefore takes precedence."
var raResolverOrigin = system.RegisterResolverOrigin("ra", 400)

var (
	errInterfaceNoBackendConfiguredAndNo   = diagnostic.HostVerdict(errors.New("interface: no backend configured and no OS default available"))
	errInterfaceConfigApplyNoBackendLoaded = errors.New("interface config apply: no backend loaded")
)

// configRootInterface is the top-level YANG config root that the iface
// plugin owns. Used to select the right ConfigSection and to name the
// subtree walked by the backend feature gate.
const configRootInterface = "interface"

// configRootClassOfService is the root the cos plugin owns. The interface
// component reads it (ConfigReads) to resolve unit profiles against the
// candidate, never against the installed registry.
const configRootClassOfService = "class-of-service"

// configRootPolicy is the top-level policy root. The interface component reads
// it (ConfigReads) to resolve WireGuard allowed-ips group references against
// the candidate without importing internal/component/policy.
const configRootPolicy = "policy"

// bootHoldRootWireguard protects interface/wireguard at daemon start without
// setting HoldsBoot on the whole interface root, so VPP startup pruning of
// kernel-only interface/.../dhcp and interface/tunnel/.../gre/ttl stays intact.
const bootHoldRootWireguard = "interface/wireguard"

// componentNameInterface is what this component calls ITSELF: its registry
// entry, the owner recorded on every config operation it decomposes, and the
// source it stamps on a sysctl default it emits. It spells the same word as
// configRootInterface and answers a different question, so a rename of the
// YANG root would not rename this and the two must not be shared.
const componentNameInterface = "interface"

// backendLeafPath is the YANG path of this component's declared data-plane
// selector leaf.
const backendLeafPath = "/interface/backend"

// vppPlugin is the registration name of the VPP component
// (internal/component/vpp), which the VPP interface backend drives. It is
// pulled only when the backend leaf carries vppBackendName, and that value is
// refused in a build without ze_vpp at validate, commit and boot, before
// LoadBackend would fail at apply.
const vppPlugin = "vpp"

// loggerPtr is the package-level logger, disabled by default.
// Stored as atomic.Pointer to avoid data races when tests start
// multiple in-process plugin instances concurrently.
var loggerPtr atomic.Pointer[slog.Logger]

// eventBusMu guards eventBusRef. An interface cannot be stored in
// atomic.Pointer directly, so a mutex is used instead.
var (
	eventBusMu  sync.Mutex
	eventBusRef ze.EventBus
)

// SetEventBus sets the package-level EventBus reference used by the monitor.
// MUST be called before RunEngine starts the monitor. The engine calls this
// during plugin startup to inject the EventBus dependency.
func SetEventBus(eb ze.EventBus) {
	eventBusMu.Lock()
	defer eventBusMu.Unlock()
	eventBusRef = eb
}

// GetEventBus returns the package-level EventBus reference, or nil if not set.
func GetEventBus() ze.EventBus {
	eventBusMu.Lock()
	defer eventBusMu.Unlock()
	return eventBusRef
}

func init() {
	registerDoctorCodes()
	health.Register("iface", checkHealth)
	statestore.RegisterPluginKeys(componentNameInterface, zefs.KeyIfaceOriginalMAC, zefs.KeyIfaceOriginalMTU, zefs.KeyIfaceOpenWindow)

	// RFC 2545 Section 3: BGP reads another router's Link-Local from this table,
	// and hears when to read it again, through internal/core/network, never by
	// importing this component. The watch needs no interface config, so it runs
	// where this component's monitor does not.
	network.RegisterNeighborTable(readIPv6Neighbors, watchIPv6Neighbors)
	// BGP asks whether an address it cannot bind yet is on its way in the
	// default instance or a named network instance.
	network.RegisterAddressOwedInInstance(addressesOwed.owesInInstance)
	// BGP asks whether a named instance's VRF device persisted across restart
	// before advertising the RFC 4724 Forwarding State F-bit.
	networkinstance.RegisterInstanceForwardingPreserved(InstanceForwardingPreserved)

	// A refusal is a programmer error in the declaration beside it and stops
	// the process rather than leaving `ze doctor` quietly short of a check.
	if err := diagnostic.RegisterDoctorCheck(ownedDeviceDoctorCheck); err != nil {
		panic("BUG: iface owned-device doctor check registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterDoctorCheck(bondDoctorCheck); err != nil {
		panic("BUG: iface bond doctor check registration refused: " + err.Error())
	}
	// The backend close failure is an event of the stop, raised on the report
	// bus, so the recent-events check answers for its code.
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: CodeDoctorIfaceBackendClose}); err != nil {
		panic("BUG: iface backend-close event code registration refused: " + err.Error())
	}
	// A link state the apply could not read is a warning on the report bus,
	// cleared by a later read of that device, so the recent-events check
	// answers for its code (config_apply_held.go).
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorIfaceStateUnread}); err != nil {
		panic("BUG: iface state-unread event code registration refused: " + err.Error())
	}
	// A return to the earlier config that leaves the VRF devices as they are is a warning on
	// the report bus (reportLostInstanceKept), beside the findings of the instance check.
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorInstanceDevice}); err != nil {
		panic("BUG: iface instance-device event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorIfaceNotGivenBack}); err != nil {
		panic("BUG: iface not-given-back event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorIfaceAddressAdd}); err != nil {
		panic("BUG: iface address-add event code registration refused: " + err.Error())
	}
	// A restore that failed after a VPP restart is a warning on the report bus,
	// cleared by the apply that puts the interfaces back (config_apply.go).
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorIfaceVPPRestore}); err != nil {
		panic("BUG: iface vpp-restore event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorIfaceMonitor}); err != nil {
		panic("BUG: iface monitor event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorIfaceSysctlEmit}); err != nil {
		panic("BUG: iface sysctl-emit event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorIfaceRollbackEmit}); err != nil {
		panic("BUG: iface rollback-emit event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorIfaceStaleRouteCleanup}); err != nil {
		panic("BUG: iface stale-route-cleanup event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorIfaceDefaultRoute}); err != nil {
		panic("BUG: iface default-route event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorIfaceSysctlProfile}); err != nil {
		panic("BUG: iface sysctl-profile event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorIfaceUndoStep}); err != nil {
		panic("BUG: iface undo-step event code registration refused: " + err.Error())
	}

	_ = events.RegisterNamespace(ifaceevents.Namespace,
		ifaceevents.EventCreated, ifaceevents.EventUp, ifaceevents.EventDown,
		ifaceevents.EventAddrAdded, ifaceevents.EventAddrRemoved,
		ifaceevents.EventInstanceAddrAdded, ifaceevents.EventInstanceAddrRemoved,
		ifaceevents.EventAddressReplayRequest,
		ifaceevents.EventDHCPAcquired, ifaceevents.EventDHCPRenewed,
		ifaceevents.EventDHCPExpired, ifaceevents.EventDHCPHeld,
		ifaceevents.EventDHCPReplayRequest, ifaceevents.EventRollback,
		ifaceevents.EventRouterDiscovered, ifaceevents.EventRouterLost,
		ifaceevents.EventNDUserOption,
	)

	d := slogutil.DiscardLogger()
	loggerPtr.Store(d)

	reg := registry.Registration{
		Name:                 componentNameInterface,
		Description:          "OS network interface monitoring and management",
		Features:             "yang",
		YANG:                 ifaceyang.ZeIfaceConf,
		ConfigRoots:          []string{configRootInterface},
		ConfigReads:          []string{configRootClassOfService, configRootPolicy, networkinstance.ConfigRoot},
		BootHoldRoots:        []string{bootHoldRootWireguard},
		Dependencies:         []string{"sysctl"},
		OptionalDependencies: []string{vppPlugin},
		ApplyStage:           registry.ApplyStageInterface,
		ConfigNeeds: []registry.ConfigNeed{{
			Path:      []string{configRootInterface, ifaceKeyBackend},
			Value:     vppBackendName,
			Providers: []string{vppPlugin},
		}},
		DataPlaneSelector: &registry.DataPlaneSelector{
			LeafPath:           backendLeafPath,
			Roots:              []string{configRootInterface},
			SelectsDataPlane:   true,
			RegisteredBackends: RegisteredBackends,
		},
		InProcessConfigVerifier: verifyIfaceConfig,
		Commands:                commandDecls(),
		Sends:                   ifaceSends(),
		RunEngine:               runEngine,
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		ConfigureMetrics: func(reg metrics.Registry) {
			bindMetricsRegistry(reg)
			observation.BindMetrics(reg)
		},
		ConfigureEventBus: func(eb ze.EventBus) {
			SetEventBus(eb)
			watchWindowEnd(eb)
		},
		// The engine loads the interface backend, the name resolver and the
		// address registries every other component of the daemon calls.
		RunsInProcessOnly: true,
	}
	// The registration is a compile-time value, so a refusal (a duplicate
	// name, a missing handler) is a Ze defect no config can reach.
	if err := registry.Register(reg); err != nil {
		panic("BUG: interface: registration failed: " + err.Error())
	}
}

func verifyIfaceConfig(sections []sdk.ConfigSection) error {
	if !carriesInterfaceSection(sections) {
		return verifyWithoutInterfaces(sections)
	}
	cfg, err := parseAndVerifyIfaceSections(sections)
	if err != nil {
		return err
	}
	if err := verifyInstancePairs(cfg); err != nil {
		return err
	}
	return cfg.refuseInstanceBackend(nil)
}

// carriesInterfaceSection reports whether sections hold the interface root.
// A delivery of the read root alone (a class-of-service edit in a tree with
// no interface config) has no unit to resolve and nothing to configure, so
// it is not verified as an interface config: on a platform with no default
// backend that verify would refuse a tree that never named one.
func carriesInterfaceSection(sections []sdk.ConfigSection) bool {
	for _, s := range sections {
		if s.Root == configRootInterface {
			return true
		}
	}
	return false
}

func parseAndVerifyIfaceSections(sections []sdk.ConfigSection) (*ifaceConfig, error) {
	cfg, err := parseResolvedIfaceSections(sections)
	if err != nil {
		if _, isOp := errors.AsType[*opererr.Error](err); isOp {
			return nil, err
		}
		return nil, fmt.Errorf("interface config: %w", err)
	}
	if cfg.Backend == "" {
		return nil, errInterfaceNoBackendConfiguredAndNo
	}
	if err := validateUniqueMatchMAC(cfg); err != nil {
		return nil, fmt.Errorf("interface config: %w", err)
	}
	if err := verifyDelegatedPrefixes(cfg); err != nil {
		return nil, fmt.Errorf("interface config: %w", err)
	}
	if err := verifyBonds(cfg); err != nil {
		return nil, err
	}
	if cfg.Backend == kernelBackendName {
		if err := verifyTunnelPMTUDiscovery(cfg); err != nil {
			return nil, err
		}
	}
	if cfg.Backend == vppBackendName {
		if err := validateVPPQoSMaps(cfg); err != nil {
			return nil, err
		}
		if err := verifyCrossConnectVPP(cfg); err != nil {
			return nil, err
		}
	}
	return cfg, nil
}

// setLogger sets the package-level logger.
func setLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

// dhcpUnitKey uniquely identifies a DHCP client by interface + unit. ifaceName
// is the logical name of the device the client runs on: the entry's name, or
// <entry>.<vlan-id> for a VLAN unit. The lease events, the link events of an
// entry with no selector and the shared resolver all use that same name.
type dhcpUnitKey struct {
	ifaceName string
	unit      string
}

// pppoeClientDHCPUnit is the unit label of a pppoe-client's DHCPv6 client and
// of the leases it publishes. A pppoe-client has no units; "0" is the label a
// unit-less interface's addresses carry elsewhere.
const pppoeClientDHCPUnit = "0"

// routerKey identifies an IPv6 default router of an interface.
type routerKey struct {
	ifaceName string
	routerIP  string // bare link-local address, no zone ID
}

// routerEntry tracks a discovered router and the IPv6 default route that Ze installed for it.
type routerEntry struct {
	// metric is the route-priority at install time.
	metric      int
	metricState routeMetricState
	// table is the table the route was written to, that of the network instance of the
	// interface. Zero is the main table.
	table uint32
	// waits says that the route is in no table, because the interface is not in its network
	// instance yet (refreshRouterRoutes), the write failed, or the router does not serve.
	waits bool
	// until is when the lifetime of the router ends, as the kernel last said. Zero says that no
	// lifetime was read. readAt is when followDueRouters reads the routes again, zero for never.
	until, readAt time.Time
	// unseen says that the kernel has no route for the router and that no loss explains it: the
	// link was set down, or moved, or Ze removed the route. The router counts until its lifetime
	// ends.
	unseen bool
	// silent says that the router does not answer or is a host now, and ended that its lifetime
	// is over while the kernel still has its route. Neither has a route of Ze (serves).
	silent, ended bool
}

// nonBlockingNotify sends a coalescing signal on ch without blocking: if a
// signal is already pending (buffer full, no receiver ready), the send is
// dropped since the next worker iteration absorbs it. Shared by the vpp-ready
// and registry-change reconcile triggers below.
func nonBlockingNotify(ch chan<- struct{}) {
	select {
	case ch <- struct{}{}:
	default: // reconcile already pending, next worker iteration absorbs this event
	}
}

// runVPPReconcileWorker drains coalesced VPP-ready reconcile signals until stop
// is closed. It closes done on exit. ch is never closed so an EventBus callback
// already in flight when shutdown unsubscribes can still call nonBlockingNotify
// without panicking on a closed channel.
func runVPPReconcileWorker(ch, stop <-chan struct{}, done chan<- struct{}, work func()) {
	defer close(done)
	for {
		select {
		case <-stop:
			return
		case <-ch:
			select {
			case <-stop:
				return
			default:
			}
			work()
		}
	}
}

// subscribeReconcileOnReady registers the vpp lifecycle handlers that trigger
// iface reconciliation once the vpp backend finishes its handshake. Subscribes
// to EventConnected (first handshake after daemon start), EventReconnected
// (handshake after a vpp crash), and EventAdopted (form 1 adoption of the same
// live VPP process). Connected and adopted reconcile without reloading the
// backend; only a reconnect leaves the backend holding state from a vpp that
// is gone (reconcileOnVPPReady, reconcileOnVPPConnected).
//
// Each trigger is invoked synchronously inside the EventBus Emit goroutine.
// Per pkg/ze/eventbus.go the handler MUST NOT block on I/O, so the production
// caller passes a non-blocking enqueue that hands the actual reconcile off
// to a worker goroutine. Tests may pass a synchronous reconcile for
// deterministic assertions.
//
// The returned unsubscribe funcs are appended by the caller to its shutdown
// cleanup list.
func subscribeReconcileOnReady(bus ze.EventBus, connected, reconnected, adopted func()) []func() {
	return []func(){
		bus.Subscribe(vppevents.Namespace, vppevents.EventConnected, events.AsString(func(_ string) {
			connected()
		})),
		bus.Subscribe(vppevents.Namespace, vppevents.EventReconnected, events.AsString(func(_ string) {
			reconnected()
		})),
		bus.Subscribe(vppevents.Namespace, vppevents.EventAdopted, events.AsString(func(_ string) {
			adopted()
		})),
	}
}

// runEngine is the engine-mode entry point for the interface plugin.
// It uses the SDK 5-stage protocol to receive configuration, starts
// the kernel interface monitor, and blocks until shutdown.
// handleInterfaceCreatedEvent wakes macvlan reconciliation, late-port apply,
// and named-instance membership tracking on an EventCreated bus notification
// without acquiring backendsMu.
func handleInterfaceCreatedEvent(
	data string,
	activeCfg *atomic.Pointer[ifaceConfig],
	registryReconcileCh chan<- struct{},
	vppReconcileCh chan<- struct{},
	members *memberKeeper,
) {
	var ev struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(data), &ev); err != nil {
		return
	}
	if ev.Name == "" {
		return
	}
	if registryReconcileCh != nil && isRegisteredMacvlanParent(ev.Name) {
		nonBlockingNotify(registryReconcileCh)
	}
	if tracker, ok := GetBackend().(AbsentPortTracker); ok && tracker.TakeAppearedPort(ev.Name) {
		if activeCfg != nil {
			if cfg := activeCfg.Load(); cfg != nil && cfg.Backend == vppBackendName {
				oweLatePortApply(cfg)
				if vppReconcileCh != nil {
					nonBlockingNotify(vppReconcileCh)
				}
			}
		}
	}
	if members != nil {
		members.created(ev.Name)
	}
}

func runEngine(conn net.Conn) int {
	log := loggerPtr.Load()
	log.Debug("interface plugin starting")

	p := sdk.NewWithConn(componentNameInterface, conn)
	defer func() { _ = p.Close() }()
	// Install p as the SDK state handle only once the startup handshake ends
	// (OnStarted below). Stage 2 OnConfigure runs before ready, where the
	// engine refuses ze-plugin-engine:state-* RPCs; because interface declares
	// RunsInProcessOnly, device_snapshot.go falls back to statestore directly
	// during OnConfigure and uses p.State* on every subsequent reload.
	defer setIfaceStatePlugin(nil)

	// pendingCfg holds the validated config between verify and apply phases.
	var pendingCfg *ifaceConfig

	// activeCfg tracks the last successfully applied config for rollback
	// and for reconciliation triggered by vpp lifecycle events. Stored as
	// atomic.Pointer because the vppevents.EventConnected handler reads it
	// concurrently with the SDK's OnConfigApply writer.
	// Initialized from OnConfigure so the first reload rollback restores startup state.
	var activeCfg atomic.Pointer[ifaceConfig]
	var activeJournal *sdk.Journal
	operationJournals := make(map[string]*sdk.Journal)
	holds := commitHolds{}
	var linkCommitHold openCommitHold
	var releaseRetry *waitingReleaseRetry
	var operationMu sync.Mutex

	// busSubOnce and vppReadyOnce guard the one-shot EventBus subscriptions
	// inside OnConfigure so a Stage 2 redelivery never double-subscribes.
	var busSubOnce sync.Once
	var vppReadyOnce sync.Once

	// activeDHCP tracks running DHCP clients keyed by interface+unit.
	// Protected by dhcpMu for concurrent access from event handlers.
	activeDHCP := make(map[dhcpUnitKey]dhcpEntry)
	var dhcpMu sync.Mutex

	// activeRA tracks running Router Advertisement senders keyed by
	// interface+unit. Protected by raMu, which config apply and shutdown both
	// take. See reconcile_ra.go.
	activeRA := make(map[raUnitKey]raEntry)
	var raMu sync.Mutex

	// activeRouters tracks the IPv6 routers that the kernel has a default route for.
	// Protected by dhcpMu (shared lock, short critical sections).
	activeRouters := make(map[routerKey]routerEntry)

	// suppressedRA tracks interfaces where ze demoted the kernel's own default route.
	// Used to restore the sysctls on config change or clean shutdown.
	// Protected by dhcpMu.
	suppressedRA := make(map[string]bool)
	// raSeen finds a device of suppressedRA that came back. Protected by dhcpMu.
	var raSeen raDevices

	// raRoutePriority holds the route-priority the operator wrote for each
	// interface ze took the IPv6 default routes of. suppressRAForConfig writes
	// it from the config and handleRouterDiscovered reads it, so suppression
	// and installation cannot disagree about who owns those routes.
	// Protected by dhcpMu.
	raRoutePriority := make(map[string]int)

	// linkQueue carries every carrier and router transition, and the periodic
	// carrier resync, from the event bus to a worker goroutine. Event bus
	// handlers push (no lock, no I/O) and the worker does the netlink calls
	// under dhcpMu. It coalesces per subject rather than dropping, so a burst
	// during a config commit -- when the commit holds dhcpMu across DHCP
	// client stop and start -- costs the intermediate transitions and never
	// the state a subject ended in. See link_queue.go.
	linkQueue := newLinkEventQueue(log)
	// raRDNSSProducer turns the RDNSS options of RAs accepted on a unit with
	// accept-ra into ra records (ra_rdnss.go). Its targets follow every
	// config apply beside the DHCP clients.
	raRDNSSProducer := newRARDNSS(system.ProcessResolvers(), log)
	// vppReconcileCh coalesces vpp-lifecycle reconcile requests into at most
	// one pending work item. The vppReadyWorker goroutine drains it and
	// calls reconcileOnVPPReady so the actual GoVPP I/O runs outside the
	// EventBus Emit caller (the VPPManager goroutine). Honors the
	// pkg/ze/eventbus.go "handler MUST NOT block on I/O" contract. The channel
	// is never closed -- only vppReconcileStop is -- so an EventBus callback
	// already in flight when shutdown unsubscribes can still send without
	// panicking on a closed channel; the worker simply exits.
	vppReconcileCh := make(chan struct{}, 1)
	vppReconcileStop := make(chan struct{})
	vppReconcileDone := make(chan struct{})
	// vppReconnected records that an EventReconnected reached the coalescing
	// channel, so the coalesced work item reloads the backend. vppAdopted
	// records that EventAdopted reached the channel, reconciling without a
	// backend reload. A reconnect coalesced with connect or adoption takes
	// precedence and reloads.
	var vppReconnected atomic.Bool
	var vppAdopted atomic.Bool
	// registryReconcileCh coalesces address_owner.go registry-change
	// notifications into at most one pending work item, the same
	// coalescing shape as vppReconcileCh above. Unlike the vpp trigger
	// (gated to the vpp backend only), this fires for any backend: a
	// plugin's RegisterOwnedAddresses/UnregisterOwnedAddresses call must
	// reach the kernel within the same enable/disable operation regardless
	// of which backend is active (design finding B1). The channel is
	// never closed -- only registryReconcileStop is -- so a registry
	// mutation racing shutdown can still send without panicking on a
	// closed channel; the worker simply may not drain it.
	registryReconcileCh := make(chan struct{}, 1)
	registryReconcileStop := make(chan struct{})
	registryReconcileDone := make(chan struct{})
	// registryWaits says that a registry change came while a reload was open. The end of the
	// reload asks for the pass again. operationMu guards it.
	registryWaits := false
	// unnumberedWaits and vppWaits say the same of a link or address event, and of a first
	// connection to VPP.
	unnumberedWaits, vppWaits := false, false
	// unnumberedCh coalesces link and address events, and every config apply,
	// into one pass that withdraws or restores each unnumbered unit's /32 from
	// its donor's state (unnumbered_donor.go).
	unnumberedCh := make(chan struct{}, 1)
	// settleVPPReconnect puts the interfaces back after a VPP reconnect and
	// then wakes what binds to them. The VPP worker calls it, and so does each
	// step of a commit before it writes: a commit can be what restarted VPP, and
	// it must build on the restored interfaces and not on a closed backend. It
	// reports whether there was a reconnect. The caller MUST hold operationMu.
	settleVPPReconnect := func(commitOpen bool) bool {
		if vppReconnected.Swap(false) {
			vppAdopted.Store(false)
			reconcileOnVPPReady(&activeCfg)
			nonBlockingNotify(unnumberedCh)
			if !commitOpen {
				_ = releaseWaitingLinks(GetBackend(), releaseRetry)
			}
			notifyDataplaneRestored()
			return true
		}
		if vppAdopted.Swap(false) {
			reconcileOnVPPConnectedWith(&activeCfg, releaseRetry)
			nonBlockingNotify(unnumberedCh)
			return true
		}
		return false
	}
	unnumberedStop := make(chan struct{})
	unnumberedDone := make(chan struct{})
	// delegationQueue carries DHCPv6 delegated-prefix lease events to the
	// worker that numbers each LAN unit from its delegation
	// (delegated_consumer.go). Each pass ends with an RA reconcile, so a
	// unit's advertisement follows its address and its remaining lifetimes.
	delegationQ := newDelegationQueue()
	delegationStop := make(chan struct{})
	delegationDone := make(chan struct{})
	// learnedDNS holds the newest system-dns snapshot, whose records fill the
	// RDNSS list of every advertising unit (ra_dns_source.go). Its handler
	// only records the snapshot and wakes rdnssCh; the worker re-runs the
	// RA reconcile outside the EventBus Emit goroutine.
	var learnedDNS dnssource.Follower
	refreshDelegatedRA := func() {
		raMu.Lock()
		reconcileRA(activeCfg.Load(), activeRA, log)
		raMu.Unlock()
	}
	rdnssCh := make(chan struct{}, 1)
	rdnssStop := make(chan struct{})
	rdnssDone := make(chan struct{})
	tracker := newRateTracker()

	// members puts a member of a named network instance in it when its device comes after
	// the commit (instance_owed.go). The registry reconcile worker below runs it, so the two
	// never run at the same time.
	members := &memberKeeper{
		operations: &operationMu,
		running:    &activeCfg,
		wake:       make(chan struct{}, 1),
		kernel:     func() (Backend, error) { return RequireActiveBackend("kernel") },
		now:        time.Now,
		// What a commit does after its apply, for the services of the new device.
		follow: func(cfg *ifaceConfig) {
			nonBlockingNotify(unnumberedCh)
			if eb := GetEventBus(); eb != nil {
				countConfigApply()
				dhcpMu.Lock()
				reconcileDHCP(cfg, eb, activeDHCP, log)
				raSeen.suppressForConfig(cfg, suppressedRA, activeRouters, raRoutePriority, eb, log)
				dhcpMu.Unlock()
			}
			raRDNSSProducer.setTargets(cfg)
			refreshDelegatedRA()
			delegationQ.wake()
		},
	}

	// sessions starts a PPPoE client again whose ended session was not cleaned up at the commit.
	sessions := newPPPoERetry()

	var (
		initMu         sync.Mutex
		initialized    atomic.Bool
		workersStarted atomic.Bool
		backendLoaded  atomic.Bool
		pppoeSet       *pppoeClientSet
		activePPPoE    map[string]*PPPoEClient
		pppoeMu        *sync.Mutex
		collectSubID   int
		// unsubscribers tracks event bus subscriptions for cleanup.
		unsubscribers []func()
	)

	// Teardown runs on both clean return and post-Stage-1 errors, and is a
	// no-op on Stage 1 abort so no goroutine, subscription, global, or backend
	// is touched before Stage 1 succeeds.
	defer func() {
		if !initialized.Load() {
			return
		}

		// Unsubscribe event handlers.
		for _, unsub := range unsubscribers {
			unsub()
		}
		unsubscribers = nil

		if workersStarted.Load() {
			// Stop the carrier resync feed before the worker, so no push outlives the
			// goroutine that drains it.
			UnsubscribeCollectNotify(collectSubID)

			// Stop the link event worker. It applies what is still pending first.
			linkQueue.stop()

			// Stop the RA RDNSS expiry timer; the records stay with the registry.
			raRDNSSProducer.stop()

			// Stop vpp-ready reconcile worker via vppReconcileStop rather than
			// closing vppReconcileCh: an in-flight EventBus callback that passed
			// dispatch's retired check before unsubscribe returned can still
			// call nonBlockingNotify(vppReconcileCh) without panicking.
			close(vppReconcileStop)
			<-vppReconcileDone

			releaseRetry.stopAndWait()

			// Stop the registry reconcile worker. Deliberately does NOT call
			// setAddressOwnerReconcileTrigger(nil) here: addressOwnerTrigger is a
			// single package-level var, and a respawned iface engine instance
			// (ProcessManager.Restart) can call setAddressOwnerReconcileTrigger
			// with its own trigger before this shutdown sequence reaches this
			// point -- clearing it here would then clobber the NEW instance's
			// trigger with nil, silently disabling registry-triggered
			// reconciliation until an unrelated config commit. Leaving a stale
			// trigger installed after shutdown is harmless: registryReconcileCh is
			// never closed (see its declaration), so a send through the dead
			// trigger is a no-op nobody drains, not a panic; a subsequent engine
			// instance's own setAddressOwnerReconcileTrigger call simply replaces
			// it, which is the only way this reaches a consistent final state.
			close(registryReconcileStop)
			<-registryReconcileDone
			close(unnumberedStop)
			<-unnumberedDone
			// The delegation worker stops BEFORE the RA senders: its pass ends in an
			// RA reconcile, which would start a sender the stop below then misses.
			close(delegationStop)
			<-delegationDone
			// The RDNSS worker's pass is an RA reconcile too, so it stops here for
			// the same reason.
			close(rdnssStop)
			<-rdnssDone

			// Join outside the map lock; pending originals stay in this same registry.
			if pppoeMu != nil {
				pppoeMu.Lock()
				stoppingPPPoE := make(map[string]*PPPoEClient, len(activePPPoE))
				maps.Copy(stoppingPPPoE, activePPPoE)
				pppoeMu.Unlock()
				for name, client := range stoppingPPPoE {
					err := client.Stop()
					if err != nil {
						log.Warn("interface: original PPPoE client cleanup failed on shutdown", "name", name, "error", err,
							"code", pppoeCleanupDoctorCode, "fix", pppoeCleanupRecovery(err))
					}
					if errors.Is(err, ErrNativePPPPending) {
						continue
					}
					pppoeMu.Lock()
					if activePPPoE[name] == client {
						delete(activePPPoE, name)
					}
					pppoeMu.Unlock()
				}
			}

			// Stop all Router Advertisement senders on shutdown. Each one sends a
			// final advertisement with Router Lifetime 0 as it stops, so hosts drop
			// Ze from their default router list at once (RFC 4861 Section 6.2.5).
			raMu.Lock()
			stopAllRASenders(activeRA, log)
			raMu.Unlock()

			// Stop all DHCP clients on shutdown.
			dhcpMu.Lock()
			for key := range activeDHCP {
				log.Debug("interface: stopping DHCP client on shutdown", "iface", key.ifaceName, "unit", key.unit)
				activeDHCP[key].client.Stop()
			}

			// Restore the kernel default routes on all demoted interfaces.
			// Collect keys first: restoreKernelDefault deletes from suppressedRA.
			eb := GetEventBus()
			if eb != nil {
				suppNames := make([]string, 0, len(suppressedRA))
				for name := range suppressedRA {
					suppNames = append(suppNames, name)
				}
				for _, name := range suppNames {
					restoreKernelDefault(name, suppressedRA, activeRouters, eb, log)
				}
			}
			dhcpMu.Unlock()

			tracker.Stop()
			globalTracker.CompareAndSwap(tracker, nil)
			raLearned.CompareAndSwap(&learnedDNS, nil)
		}

		if backendLoaded.Load() {
			// The owned devices (owned_bridge_link.go) are deleted here, by this one
			// ordered actor that still holds a live backend: plugins stop together
			// with no order, so an owner's own release would race the close below.
			ownedErr, closeErr := closeBackendAfterOwnedDevices()
			if ownedErr != nil {
				log.Warn("interface stop: owned devices not all deleted", "error", ownedErr,
					"code", CodeDoctorIfaceOwnedDeviceCleanup,
					"fix", "ip -d link show lists what remains with alias ze:owned:<owner>; the next ze start deletes it")
				raiseOwnedStopFailure(ownedErr)
			}
			if closeErr != nil {
				log.Warn("interface backend close failed", "error", closeErr,
					"code", CodeDoctorIfaceBackendClose, "fix", "ze start")
				report.RaiseErrorFix("iface", CodeDoctorIfaceBackendClose, "backend",
					report.FitMessage("interface backend close failed: "+closeErr.Error()), "ze start")
			}
			log.Info("interface backend closed")
		}
	}()

	// ensureInitialized starts all runtime workers, publishes process triggers
	// and rate tracker, and subscribes to collect notifications once after
	// Stage 1 succeeds. Idempotent across Stage 2 redelivery.
	ensureInitialized := func() *pppoeClientSet {
		initMu.Lock()
		defer initMu.Unlock()
		if workersStarted.Load() {
			return pppoeSet
		}

		// Reuse the actual registry across engine restarts. An unresolved original
		// keeps its cleanup owner here until terminal retirement is confirmed.
		set := globalPPPoEClients.Load()
		if set == nil {
			candidate := &pppoeClientSet{mu: new(sync.Mutex), active: make(map[string]*PPPoEClient)}
			if globalPPPoEClients.CompareAndSwap(nil, candidate) {
				set = candidate
			} else {
				set = globalPPPoEClients.Load()
			}
		}
		pppoeSet = set
		activePPPoE, pppoeMu = set.active, set.mu

		releaseRetry = newWaitingReleaseRetry(waitingReleaseRetryInterval, func() error {
			operationMu.Lock()
			defer operationMu.Unlock()
			if members.reloads.any() {
				return nil
			}
			return releaseWaitingLinks(GetBackend(), nil)
		}, nil)

		go runVPPReconcileWorker(vppReconcileCh, vppReconcileStop, vppReconcileDone, func() {
			operationMu.Lock()
			defer operationMu.Unlock()
			if settleVPPReconnect(members.reloads.any()) {
				return
			}
			if members.reloads.any() {
				vppWaits = true
				return
			}
			reconcileOnVPPConnectedWith(&activeCfg, releaseRetry)
		})

		// activeCfg is the config that goes until a reload applied the next one, so a pass between
		// two operations of a reload would write the old addresses and devices back.
		reconcileRegistry := func() {
			operationMu.Lock()
			defer operationMu.Unlock()
			if members.reloads.any() {
				registryWaits = true
				return
			}
			reconcileOnRegistryChange(&activeCfg)
		}
		reconcileBorrowed := func() {
			operationMu.Lock()
			defer operationMu.Unlock()
			if members.reloads.any() {
				unnumberedWaits = true
				return
			}
			reconcileUnnumberedActive(&activeCfg)
		}

		go func() {
			defer close(registryReconcileDone)
			for {
				select {
				case <-registryReconcileCh:
					reconcileRegistry()
				case <-members.wake:
					members.place()
				case <-sessions.wake:
					if !members.hold() {
						continue // A reload runs. The retry asks again after its wait.
					}
					if running := activeCfg.Load(); running != nil {
						reconcilePPPoEClients(running, activePPPoE, pppoeMu, log, raRDNSSProducer.withdrawPPPoESession)
					}
					operationMu.Unlock()
				case <-windowEnds:
					dropEndedWindow()
				case <-routesForLease.wake:
					routesForLease.retry(GetBackend())
				case <-registryReconcileStop:
					// select does not prefer registryReconcileCh over
					// registryReconcileStop when both are ready, so a signal
					// that raced the stop could otherwise be silently
					// dropped. Drain it once, non-blocking, before exiting.
					select {
					case <-registryReconcileCh:
						reconcileRegistry()
					default: // nothing pending to drain
					}
					return
				}
			}
		}()
		setAddressOwnerReconcileTrigger(func() { nonBlockingNotify(registryReconcileCh) })

		go runUnnumberedWorker(unnumberedCh, unnumberedStop, unnumberedDone, reconcileBorrowed)
		setRALearned(&learnedDNS)
		numberDelegated := func(pass func()) bool {
			operationMu.Lock()
			defer operationMu.Unlock()
			if members.reloads.any() {
				return false // The end of the reload asks for a pass.
			}
			pass()
			return true
		}
		go runDelegationWorker(delegationQ, delegationStop, delegationDone, &activeCfg, numberDelegated, refreshDelegatedRA, log)
		go runRDNSSWorker(rdnssCh, rdnssStop, rdnssDone, refreshDelegatedRA)

		// The owned-device registry (device_owner.go) shares the SAME reconcile
		// channel and worker: reconcileOnReadyWithJournal reconciles BOTH
		// registries from snapshots on every pass, so one worker serves both and a
		// second channel would add interleaving without adding freshness.
		setDeviceOwnerReconcileTrigger(func() { nonBlockingNotify(registryReconcileCh) })

		linkQueue.start(func(key linkEventKey, value linkEventValue) {
			// The next sample retries if a config transaction is still writing
			// the dataplane. It takes operationMu before dhcpMu, as config apply does.
			if key.class == linkEventResync {
				members.tick(value.interfaces)
				sessions.tick(activePPPoE, pppoeMu)
			}
			// TryLock first, purely to observe. A failure means the worker is about
			// to WAIT for a config commit, which holds dhcpMu across DHCP client
			// stop and start, and that wait is the pressure that used to drop link
			// events outright. Counting it makes "a commit is delaying link event
			// handling" readable instead of inferrable from a route metric sampled
			// at the right instant.
			if !dhcpMu.TryLock() {
				countBlocked(key, linkWorkerWaited)
				// Open the window an arriving event is counted against, and close
				// it the moment the lock is ours. What it reports is the WAIT, not
				// the work: an event queued while this is open met a held lock,
				// which is the fact the block counter above cannot give, because
				// only the first entry of a contiguous hold ever blocks.
				linkQueue.setWorkerBlocked(true)
				dhcpMu.Lock()
				linkQueue.setWorkerBlocked(false)
			}
			defer dhcpMu.Unlock()
			if key.class == linkEventResync {
				raSeen.suppressReturned(value.interfaces, suppressedRA, activeRouters, raRoutePriority, GetEventBus(), log)
			}
			applyLinkEvent(key, value, activeDHCP, activeRouters, raRoutePriority, log)
		})

		// The rate tracker already dumps the interface list every second, so the
		// resync reads live carrier state at no extra netlink call cost. The callback
		// runs on the tracker's ticker goroutine and MUST NOT take dhcpMu there: a
		// config commit holds that lock for as long as it takes to stop and start
		// DHCP clients, and blocking the ticker would stall rate collection for
		// the whole commit. It pushes instead, and the worker does the comparison.
		collectSubID = SubscribeCollectNotify(func(ifs []InterfaceInfo) {
			linkQueue.pushResync(ifs)
		})

		globalTracker.Store(tracker)
		tracker.Start()

		workersStarted.Store(true)
		initialized.Store(true)
		return pppoeSet
	}

	p.OnDoctorCheck(func(name string) ([]rpc.DoctorCheckDiagnostic, error) {
		if set := globalPPPoEClients.Load(); set != nil {
			return set.cleanupDoctor(name)
		}
		if name != pppoeCleanupDoctorName {
			return nil, opererr.New("The interface plugin has no doctor check named "+strconv.Quote(name),
				"This name cannot inspect original PPPoE cleanup.", "ze show doctor")
		}
		return nil, nil
	})

	p.OnStarted(func(startCtx context.Context) error {
		setIfaceStatePlugin(p)
		set := ensureInitialized()
		// Existing clients can retain a failure from configuration or an earlier
		// engine. Publish it only after the current SDK connection is ready.
		set.mu.Lock()
		set.cleanupReporter = p
		clients := set.cleanupClientsLocked()
		set.mu.Unlock()
		work, stopWork := context.WithTimeout(startCtx, pppoeCleanupReportBudget)
		defer stopWork()
		for _, client := range clients {
			if work.Err() != nil {
				break
			}
			client.mu.Lock()
			cause := client.cleanupErr
			client.mu.Unlock()
			client.reportCleanupFailure(work, cause)
		}
		return nil
	})

	p.OnAllPluginsReady(func() error {
		addressesOwed.startEnded()
		return nil
	})

	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		operationMu.Lock()
		defer operationMu.Unlock()
		startDaemonMetrics()
		cfg, err := parseResolvedIfaceSections(sections)
		if err != nil {
			if _, isOp := errors.AsType[*opererr.Error](err); isOp {
				return err
			}
			return fmt.Errorf("interface config: %w", err)
		}

		if cfg.Backend == "" {
			if nothingToConfigure(sections, cfg) {
				log.Debug("interface config: no interface section and no named network instance, nothing to apply")
				settleMetricObjects(cfg)
				return nil
			}
			return errInterfaceNoBackendConfiguredAndNo
		}

		if err := LoadBackend(cfg.Backend); err != nil {
			return fmt.Errorf("interface backend %q: %w", cfg.Backend, err)
		}
		backendLoaded.Store(true)
		initialized.Store(true)
		log.Info("interface backend loaded", "backend", cfg.Backend)

		ensureInitialized()

		b := GetBackend()

		if activeCfg.Load() == nil {
			instanceStartupDevices.reset()
		}
		if errs := applyAtStart(cfg, activeCfg.Load(), b); len(errs) > 0 {
			return joinApplyErrors("interface config", errs)
		}
		activeCfg.Store(cfg)
		settleMetricObjects(cfg) // No reload is open at a start.
		nonBlockingNotify(unnumberedCh)
		// A deferred apply logged its own line (applyConfig), so "applied"
		// is said only of an apply that reached the dataplane.
		if !applyIsOwed() {
			log.Info("interface config applied")
			if hasWaitingLinks(b) {
				notifyDataplaneRestored()
			}
		}

		eb := GetEventBus()
		if eb == nil {
			log.Warn("interface plugin: no event bus configured, monitor will not start")
			return nil
		}

		// Bind the shared resolver to the event bus so monitor link events
		// invalidate its cache and drive iface.Subscribe consumers. Idempotent.
		bindResolverEvents(eb)

		if err := b.StartMonitor(eb); err != nil {
			if !errors.Is(err, ErrBackendNotReady) {
				return fmt.Errorf("interface monitor start: %w", err)
			}

			log.Debug("iface monitor deferred, backend not ready")
			// The vppevents.EventConnected handler retries StartMonitor.
		} else {
			clearMonitorFailure()
			log.Info("interface monitor started")
		}

		// Reconcile PPPoE clients.
		parsedPPPoE := len(cfg.PPPoEClient)
		reconcilePPPoEClients(cfg, activePPPoE, pppoeMu, log, raRDNSSProducer.withdrawPPPoESession)
		pppoeMu.Lock()
		runningPPPoE := len(activePPPoE)
		pppoeMu.Unlock()
		observePPPoEStartup(parsedPPPoE, runningPPPoE)

		// Start DHCP clients for units that have DHCP enabled, and demote
		// the kernel's own default route on interfaces whose config writes a route-priority and accept-ra 2,
		// so ze manages their IPv6 default routes instead of the kernel. The
		// demotion runs BEFORE the router-discovered subscription below: it
		// publishes raRoutePriority, which is what tells that handler ze owns
		// those routes.
		// The startup apply counts too. It reaches the same reconcile and takes
		// the same lock, so leaving it out made the counter answer 0 for a boot
		// config and contradicted its own help string.
		countConfigApply()
		dhcpMu.Lock()
		reconcileDHCP(cfg, eb, activeDHCP, log)
		raSeen.suppressForConfig(cfg, suppressedRA, activeRouters, raRoutePriority, eb, log)
		dhcpMu.Unlock()
		raRDNSSProducer.setTargets(cfg)

		// Start Router Advertisement senders for units that advertise.
		raMu.Lock()
		reconcileRA(cfg, activeRA, log)
		raMu.Unlock()
		// A unit the apply added may number from a delegation already held.
		delegationQ.wake()

		// Subscribe once to EventBus handlers so Stage 2 redelivery never
		// attaches duplicate subscriptions.
		busSubOnce.Do(func() {
			unsubscribers = append(unsubscribers, subscribeUnnumberedEvents(eb, unnumberedCh)...)
			// Subscribe to DHCP lease events to track gateways for link failover.
			// Handlers only update the map (no I/O), so mutex is sufficient.
			unsubscribers = append(unsubscribers,
				eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventDHCPAcquired, events.AsString(func(data string) {
					dhcpMu.Lock()
					handleDHCPLeaseEvent(data, activeDHCP, log)
					dhcpMu.Unlock()
				})),
				eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventDHCPRenewed, events.AsString(func(data string) {
					dhcpMu.Lock()
					handleDHCPLeaseEvent(data, activeDHCP, log)
					dhcpMu.Unlock()
				})),
				// A delegated prefix numbers the LAN units that name its source.
				// The handlers only record the event; the delegation worker does
				// the address and advertisement work.
				eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventDHCPAcquired, events.AsString(func(data string) {
					delegationQ.pushLease(data, log)
				})),
				// A route that somebody else made can need the address of the lease.
				eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventDHCPAcquired, func(any) {
					nonBlockingNotify(routesForLease.wake)
				}),
				eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventDHCPRenewed, events.AsString(func(data string) {
					delegationQ.pushLease(data, log)
				})),
				eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventDHCPExpired, events.AsString(func(data string) {
					delegationQ.pushLease(data, log)
				})),
				// A registered owned-macvlan parent APPEARING (first RTM_NEWLINK)
				// re-triggers a reconcile pass so the device is created once its
				// parent exists (holo bug 12: fire-and-forget create replaced by an
				// event-driven retry). No I/O in the handler -- it only signals.
				eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventCreated, events.AsString(func(data string) {
					handleInterfaceCreatedEvent(data, &activeCfg, registryReconcileCh, vppReconcileCh, members)
				})),
			)

			// The carrier and router subscribers, which do no work of their own:
			// each pushes onto linkQueue and the worker does every route call.
			unsubscribers = append(unsubscribers, subscribeLinkEvents(eb, linkQueue, func(name string) {
				// A registered owned-macvlan parent coming up re-triggers a
				// reconcile pass so a device whose earlier create failed (parent
				// was absent) is retried with no plugin calls.
				if isRegisteredMacvlanParent(name) {
					nonBlockingNotify(registryReconcileCh)
				}
			})...)

			// RDNSS options the netlink monitor hands up from accepted RAs.
			unsubscribers = append(unsubscribers,
				eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventNDUserOption,
					events.AsString(raRDNSSProducer.handle)),
				// The learned resolvers fill each unit's RDNSS list. The request
				// after the subscription brings the state the registry already
				// holds, which a snapshot sent before it never delivered here.
				dnssource.SnapshotEvent.Subscribe(eb, func(snapshot *dnssource.Snapshot) {
					if learnedDNS.AcceptSnapshot(snapshot) {
						nonBlockingNotify(rdnssCh)
					}
				}),
			)
		})
		if _, err := dnssource.SnapshotRequest.Emit(eb); err != nil {
			log.Warn("interface: system-dns snapshot not requested; RDNSS follows the first change instead", "err", err)
		}

		// Subscribe once to vpp lifecycle events so reconciliation that was
		// deferred during initial apply (vpp handshake still in flight) runs
		// as soon as GoVPP is connected. EventReconnected also triggers it,
		// marked so the worker reloads the backend for post-crash recovery.
		// The handler itself does not touch the VPP backend -- it signals
		// vppReconcileCh and vppReadyWorker does the GoVPP RPCs outside the
		// Emit goroutine.
		vppReadyOnce.Do(func() {
			connected := func() { nonBlockingNotify(vppReconcileCh) }
			reconnected := func() {
				vppReconnected.Store(true)
				nonBlockingNotify(vppReconcileCh)
			}
			adopted := func() {
				vppAdopted.Store(true)
				nonBlockingNotify(vppReconcileCh)
			}
			unsubscribers = append(unsubscribers, subscribeReconcileOnReady(eb, connected, reconnected, adopted)...)
			unsubscribers = append(unsubscribers, addRestoringEngine())
		})
		// The handshake can complete between the apply above and this
		// subscription, and EventConnected fires once per connection. An
		// apply the backend deferred as not ready is therefore handed to the
		// worker now, which performs it if the connection is up and leaves
		// it owed for EventConnected otherwise.
		if applyIsOwed() {
			nonBlockingNotify(vppReconcileCh)
		}

		return nil
	})

	p.OnConfigVerifyWithContext(func(sections []sdk.ConfigSection, origin *rpc.VerifyOrigin) ([]rpc.VerifyWarning, error) {
		pendingCfg = nil
		running := activeCfg.Load()
		concerned, err := concernsInterfaces(sections, running)
		if err != nil {
			return nil, err
		}
		if !concerned {
			log.Debug("interface config verify: no interface section and no named network instance delivered, nothing to apply")
			return nil, nil
		}
		cfg, err := parseAndVerifyIfaceSections(sections)
		if err != nil {
			return nil, err
		}
		cfg.keepUndeliveredInstances(sections, running)
		if err := verifyInstancePairs(cfg); err != nil {
			return nil, err
		}
		if err := cfg.refuseInstanceBackend(nil); err != nil {
			return nil, err // readHeld judges the backend of running.
		}
		if err := cfg.readHeld(running); err != nil {
			return nil, err
		}
		pendingCfg = cfg
		log.Debug("interface config verified", "backend", cfg.Backend)
		return checkIfaceRiskWarnings(running, cfg, origin), nil
	})

	// releaseDeparted releases what next drops, while its device is still there
	// and its selector still resolves (releaseDepartedState). It ends each PPPoE
	// session that next has in another network instance. While the device of one
	// can still be there, pending answers whether that is an error.
	releaseDeparted := func(next *ifaceConfig, pending func(name string, cause error) error) error {
		stopErr := stopMovedPPPoEClients(next, activePPPoE, pppoeMu, log, pending)
		dhcpMu.Lock()
		defer dhcpMu.Unlock()
		releaseDepartedState(next, activeDHCP, suppressedRA, activeRouters, raRoutePriority, GetEventBus(), log)
		return stopErr
	}
	// startReleased starts the clients again that releaseDeparted stopped for a
	// config that does not run. running is the one that does.
	startReleased := func(running *ifaceConfig) {
		reconcilePPPoEClients(running, activePPPoE, pppoeMu, log, raRDNSSProducer.withdrawPPPoESession)
		eb := GetEventBus()
		if eb == nil {
			return
		}
		countConfigApply()
		dhcpMu.Lock()
		defer dhcpMu.Unlock()
		reconcileDHCP(running, eb, activeDHCP, log)
		raSeen.suppressForConfig(running, suppressedRA, activeRouters, raRoutePriority, eb, log)
	}
	// clientsReleased is true from place-interfaces to the end of its reload:
	// one that fails before configure-interfaces starts no client again.
	clientsReleased := false

	// applied is the undo of the config that the reload in progress applied, or nil. A rollback
	// calls its begin before it settles a VPP restart, so that VPP never gets that config again.
	var applied *configUndo

	// applyPendingConfig applies the config the verify phase accepted and
	// returns the journal that undoes it. Two callers apply that config, and
	// they differ only in where the journal goes: the section apply, which is
	// this participant's whole config as one event, and the configure
	// operation, which is the same work placed in the operation graph after
	// every operation that moves an address (operation.go,
	// ifaceConfigureOperation). A reload takes one of the two, never both.
	//
	// An apply with no pending config returns an EMPTY journal rather than a
	// nil one. The caller stores what it gets where its own rollback looks,
	// and an empty journal undoes nothing, which is what this apply did.
	//
	// others are the other operations of the same transaction. The undo of this
	// apply undoes the placement among them, and forgets the rest (configUndo). hold is the
	// commit of the pending config, or nil when there is none.
	applyPendingConfig := func(others otherOperations, hold *commitHold) (*sdk.Journal, error) {
		cfg := pendingCfg
		pendingCfg = nil
		applied = nil
		if cfg == nil {
			log.Debug("interface config apply: no pending config (the verify carried no interface section, or refused it)")
			return sdk.NewJournal(), nil
		}

		previousCfg := activeCfg.Load()

		// Detect backend change and switch transactionally.
		b, switched, err := backendFor(cfg, previousCfg)
		if switched {
			backendLoaded.Store(true)
			initialized.Store(true)
			if members.reloads.any() {
				linkCommitHold.begin(b)
			}
			was := ""
			if previousCfg != nil {
				was = previousCfg.Backend
			}
			log.Info("interface backend switched", "from", was, "to", cfg.Backend)
		}
		if err != nil {
			return nil, err
		}
		ensureInitialized()

		undo, err := newConfigUndo(cfg, previousCfg, b)
		if err != nil {
			return nil, leaveBackend(cfg, previousCfg, others, fmt.Errorf("interface reload: %w", err))
		}
		if err := releaseDeparted(cfg, hold.onPendingSession(log)); err != nil {
			err = leaveBackend(cfg, previousCfg, others, err)
			if previousCfg != nil {
				startReleased(previousCfg)
			}
			return nil, fmt.Errorf("interface reload: %w", err)
		}

		j := sdk.NewJournal()
		var takeBack func()
		err = j.Record(
			func() error {
				// A reload used to apply without republishing, which left every
				// iface.Resolve consumer and every by-name dispatch op on the
				// mapping the daemon booted with: an operator who re-pointed a
				// selector saw it take effect only after a restart.
				var errs []error
				if takeBack, errs = applyFor(hold, b); len(errs) > 0 {
					return joinApplyErrors("interface reload", errs)
				}
				return nil
			},
			func() error {
				takeBack()
				// Rollback: re-apply previous config. If no previous config,
				// apply an empty config to undo all interface changes. The
				// "previous" passed to applyConfig here is cfg (the failed
				// reload's state) so any tunnels we created get rebuilt
				// with the previous spec, not skipped as unchanged.
				rollbackCfg := undo.previous
				if rollbackCfg == nil {
					rollbackCfg = &ifaceConfig{Backend: defaultBackendName}
				}
				if err := releaseDeparted(rollbackCfg, refusePendingSession); err != nil {
					// The device of that session is down. Every other interface goes back.
					log.Warn("pppoe-client: a session is not gone in the rollback", "error", err,
						"code", pppoeCleanupDoctorCode, "fix", pppoeCleanupFix)
				}
				undo.backend = liveBackend(undo.backend)
				undoErr := undo.run(others, rollbackCfg)
				if undoErr != nil && !undo.owed {
					return undoErr
				}
				// An owed config already is the running one, so the clients follow it now.
				activeCfg.Store(rollbackCfg)
				nonBlockingNotify(unnumberedCh)
				reconcilePPPoEClients(rollbackCfg, activePPPoE, pppoeMu, log, raRDNSSProducer.withdrawPPPoESession)
				if eb := GetEventBus(); eb != nil {
					// A rollback re-applies the previous config through the
					// same reconcile and holds dhcpMu just as long, so it is
					// counted before the lock like the reload below.
					countConfigApply()
					dhcpMu.Lock()
					reconcileDHCP(rollbackCfg, eb, activeDHCP, log)
					raSeen.suppressForConfig(rollbackCfg, suppressedRA, activeRouters, raRoutePriority, eb, log)
					dhcpMu.Unlock()
				}
				raRDNSSProducer.setTargets(rollbackCfg)
				raMu.Lock()
				reconcileRA(rollbackCfg, activeRA, log)
				raMu.Unlock()
				// A unit the apply added may number from a delegation already held.
				delegationQ.wake()
				if undoErr != nil {
					return undoErr
				}
				// Emit rollback event so downstream plugins react.
				emitInterfaceRollback(GetEventBus(), log)
				return undo.raise()
			},
		)
		if err != nil {
			j.Rollback()
			// The failed apply undid its own device changes, and recorded no
			// undo here. The previous config still runs, and applyOrRepublish
			// brought its selectors back, so the clients released above come
			// back too.
			err = leaveBackend(cfg, previousCfg, others, err)
			if previousCfg != nil {
				startReleased(previousCfg)
			}
			return nil, err
		}

		activeCfg.Store(cfg)
		// Before the clients start, which write to their objects.
		extendMetricObjects(cfg)
		applied = undo
		nonBlockingNotify(unnumberedCh)
		if !applyIsOwed() {
			log.Info("interface config reloaded via transaction")
		}

		// Reconcile PPPoE clients on reload.
		reconcilePPPoEClients(cfg, activePPPoE, pppoeMu, log, raRDNSSProducer.withdrawPPPoESession)

		// Reconcile DHCP clients and IPv6 RA suppression after successful reload.
		eb := GetEventBus()
		if eb != nil {
			// Count BEFORE taking the lock, not after releasing it. The
			// reconcile holds dhcpMu for as long as stopping every DHCP client
			// takes, measured at 1.1 to 3.3 s for forty of them, and a counter
			// incremented on the far side of that is invisible for the whole
			// window it exists to report. An observer asking "is a commit
			// holding the lock right now" reads a flat counter and concludes
			// the apply never happened. Incremented here it answers the
			// question it is named for, which is whether the reload REACHED
			// the reconcile; every earlier return still leaves it flat.
			countConfigApply()
			dhcpMu.Lock()
			reconcileDHCP(cfg, eb, activeDHCP, log)
			raSeen.suppressForConfig(cfg, suppressedRA, activeRouters, raRoutePriority, eb, log)
			dhcpMu.Unlock()
		}
		raRDNSSProducer.setTargets(cfg)

		// Reconcile Router Advertisement senders after a successful reload.
		// This is the send side, independent of the accept_ra suppression
		// above, which is the receive side.
		raMu.Lock()
		reconcileRA(cfg, activeRA, log)
		raMu.Unlock()
		// A unit the apply added may number from a delegation already held.
		delegationQ.wake()

		return j, nil
	}

	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		operationMu.Lock()
		defer operationMu.Unlock()
		if members.reloads.open(sectionReload) {
			linkCommitHold.begin(GetBackend())
		}
		settleVPPReconnect(true)
		activeJournal = nil          // A rollback of this apply must not replay the one before it.
		delete(holds, sectionReload) // Nothing tells the end of a section apply that another one follows.
		if err := settleOwedUndo(pendingCfg, GetBackend()); err != nil {
			return err
		}
		hold := holds.open(sectionReload, tx.ReloadOrigin{Cause: originUnknown}, pendingCfg, activeCfg.Load())
		j, err := applyPendingConfig(otherOperations{}, hold)
		if err != nil {
			return err
		}
		// Stored whatever it holds. This transaction's journal is what a
		// rollback of THIS transaction owes, and keeping the one before it
		// would replay the inverse of a change that committed.
		activeJournal = j
		return nil
	})

	p.OnConfigRollback(func(_ string) error {
		operationMu.Lock()
		defer operationMu.Unlock()
		pendingCfg = nil
		if activeJournal != nil && applied != nil {
			applied.begin(&activeCfg)
		}
		applied = nil
		settleVPPReconnect(members.reloads.any())
		j := activeJournal
		activeJournal = nil
		if j == nil {
			return nil
		}
		if errs := j.Rollback(); len(errs) > 0 {
			return fmt.Errorf("interface rollback: %d errors", len(errs))
		}
		log.Info("interface config rolled back")
		return nil
	})

	p.OnConfigOperationVerify(func(input sdk.ConfigOperationVerifyInput) error {
		operationMu.Lock()
		defer operationMu.Unlock()
		return verifyPendingOperation(&input.Operation, pendingCfg, activeCfg.Load())
	})

	p.OnConfigOperationApply(func(input sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) {
		operationMu.Lock()
		defer operationMu.Unlock()
		// The lock is free between two operations, so the lock alone does not
		// keep the members and the lost addresses out of the change.
		if members.reloads.open(input.TransactionID) {
			linkCommitHold.begin(GetBackend())
		}
		settleVPPReconnect(true)
		b := GetBackend()
		if b == nil {
			return nil, errInterfaceConfigApplyNoBackendLoaded
		}
		if err := settleOwedUndo(pendingCfg, b); err != nil {
			return nil, err
		}
		origin, err := originOf(&input.Operation)
		if err != nil {
			return nil, err
		}
		hold := holds.open(input.TransactionID, origin, pendingCfg, activeCfg.Load())
		// The configure operation applies the pending config, which is what
		// this root carries every key the four resource operations have no
		// primitive for in. It is one operation among the others, ordered
		// last, and its journal is rolled back the same way theirs is.
		var j *sdk.Journal
		//exhaustive:ignore
		switch input.Operation.Type {
		case operationConfigureIfaces:
			j, err = applyPendingConfig(otherOperations{journals: operationJournals, txID: input.TransactionID}, hold)
		case operationPlaceInterfaces:
			if pendingCfg != nil {
				clientsReleased = true
				if err := releaseDeparted(pendingCfg, hold.onPendingSession(log)); err != nil {
					return nil, err // The end of the reload starts the clients again.
				}
			}
			j, err = applyPlaceInterfaces(origin, pendingCfg, activeCfg.Load(), b)
		default:
			step := openCommitStep(b)
			j, err = applyResourceOperation(&input.Operation, pendingCfg, activeCfg.Load(), step.backend)
			j, err = step.finish("interface operation "+string(input.Operation.Type)+" "+ifaceOperationDevice(&input.Operation), j, err)
			if isUndoUnfinished(err) {
				hold.oweUndo(err)
			}
		}
		if err != nil {
			return nil, err
		}
		operationJournals[operationJournalKey(input.TransactionID, input.Operation.ID)] = j
		return &sdk.ConfigOperationApplyOutput{Status: "ok"}, nil
	})

	p.OnConfigOperationRollback(func(input sdk.ConfigOperationRollbackInput) error {
		operationMu.Lock()
		defer operationMu.Unlock()
		// Before the VPP restart is settled: a new VPP must get the config from before the commit.
		for i := range input.Operations {
			op := &input.Operations[i]
			if op.Type != operationConfigureIfaces {
				continue
			}
			if applied == nil {
				continue
			}
			if operationJournals[operationJournalKey(input.TransactionID, op.ID)] == nil {
				continue
			}
			applied.begin(&activeCfg)
			applied = nil
		}
		settleVPPReconnect(members.reloads.any())
		others := otherOperations{journals: operationJournals, txID: input.TransactionID}
		var result error
		for i := range input.Operations {
			op := &input.Operations[i]
			key := operationJournalKey(input.TransactionID, op.ID)
			j := operationJournals[key]
			delete(operationJournals, key)
			if j == nil {
				continue
			}
			failure := errors.Join(j.Rollback()...)
			unanswered := isMissingAnswer(failure)
			if unanswered {
				failure = holds[input.TransactionID].finishUndo(failure)
			}
			if failure != nil {
				result = errors.Join(result, fmt.Errorf("interface operation rollback %s: %w", op.ID, failure))
			}
			// The config from before the commit is back, or owed. Its apply covers what the
			// other operations did, and each of their undos could wait for VPP again.
			if unanswered && (failure == nil || undoIsOwed()) {
				others.drop()
				break
			}
		}
		return result
	})

	p.OnConfigOperationCommit(func(input sdk.ConfigOperationCommitInput) error {
		operationMu.Lock()
		defer operationMu.Unlock()
		if pendingCfg != nil {
			activeCfg.Store(pendingCfg)
			pendingCfg = nil
			nonBlockingNotify(unnumberedCh)
		}
		log.Info("interface config operation journal committed")
		return nil
	})

	p.OnConfigComplete(func(ctx context.Context, input sdk.ConfigCompleteInput) error {
		operationMu.Lock()
		defer operationMu.Unlock()
		// First, whatever the answer below: an undo that never ran stays in
		// operationJournals, and the reload is over all the same.
		endedLast := members.completed(input.TransactionID, input.Accepted)
		applied = nil
		if !members.reloads.any() {
			// The next reload can apply the same config, and reads the interfaces again.
			for _, cfg := range []*ifaceConfig{pendingCfg, activeCfg.Load()} {
				cfg.forgetRemovals()
			}
			// Each worker waits for operationMu.
			if registryWaits {
				registryWaits = false
				nonBlockingNotify(registryReconcileCh)
			}
			if unnumberedWaits {
				unnumberedWaits = false
				nonBlockingNotify(unnumberedCh)
			}
			// Always: a device that the reload made again has lost its delegated address.
			delegationQ.wake()
			if vppWaits {
				vppWaits = false
				nonBlockingNotify(vppReconcileCh)
			}
		}
		if !input.Accepted {
			// A journal that is still there is an undo that never ran.
			holds.cutOff(otherOperations{journals: operationJournals, txID: input.TransactionID}, activeJournal != nil)
		}
		// The clients start on what this gives back. It can hold operationMu for three seconds,
		// while the kernel looks for a duplicate of the source address of a route.
		holds.end(input.TransactionID, input.Accepted, GetBackend())
		if endedLast {
			b := GetBackend()
			linkCommitHold.end(b)
			_ = releaseWaitingLinks(b, releaseRetry)
			if hasWaitingLinks(b) {
				notifyDataplaneRestored()
			}
			// A refused reload has published the config from before it again, also
			// when its undo failed.
			settleMetricObjects(runningConfig.Load())
		}
		if running := activeCfg.Load(); clientsReleased && !input.Accepted && running != nil {
			startReleased(running)
		}
		clientsReleased = false
		// Every device is where it stays now. One that joined or left an instance lost its
		// routes, in a reload that was undone too, and nothing else writes the learned ones.
		dhcpMu.Lock()
		refreshRouterRoutes(activeRouters, raRoutePriority, log)
		refreshDHCPRoutes(activeDHCP, log)
		dhcpMu.Unlock()
		recheckPPPoEClients(activePPPoE, pppoeMu)
		for key, j := range operationJournals {
			if strings.HasPrefix(key, input.TransactionID+"\x00") {
				if !input.Accepted {
					return fmt.Errorf("interface transaction %s still has unapplied undo", input.TransactionID)
				}
				j.Discard()
				delete(operationJournals, key)
			}
		}
		return ctx.Err()
	})

	// The rates are served from this process, the one that owns the tracker,
	// so a daemon handler reaches them whether the plugin runs internal or
	// external (rate_command.go).
	p.OnExecuteCommand(func(_, command string, args []string, _ string, pipe []sdk.PipeOperation) (string, any, error) {
		return executeCommand(command, args, pipe)
	})

	p.OnDriftCheck(func(_ string) (rpc.DriftCheckOutput, error) {
		return checkIfaceDriftLocked(&operationMu, members.reloads.any, activeCfg.Load), nil
	})

	p.OnDrain(func(ctx context.Context, _ rpc.DrainInput) error {
		cfg := activeCfg.Load()
		if cfg == nil {
			return nil
		}
		if cfg.Backend != vppBackendName {
			return nil
		}
		backend, err := RequireActiveBackend(vppBackendName)
		// refuse-by-default: guards drainActiveBonds -- no active VPP backend means nothing to withdraw
		if err != nil {
			return nil //nolint:nilerr // no active VPP backend means nothing to withdraw
		}
		return drainActiveBonds(ctx, cfg, backend)
	})

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	verifyBudget, applyBudget := commitBudgets()
	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig:      []string{configRootInterface},
		ConfigOperations: ifaceConfigOperationDecls(),
		VerifyBudget:     verifyBudget,
		ApplyBudget:      applyBudget,
		DrainBudget:      5,
		Commands:         commandDecls(),
		Sends:            ifaceSends(),
		DoctorChecks:     []sdk.DoctorCheckDecl{pppoeCleanupDoctorDeclaration()},
		DriftSubsystems:  []string{componentNameInterface},
	}); err != nil {
		log.Error("interface plugin failed", "error", err)
		return 1
	}

	return 0
}

// privilegeWhy is the why of the operator error joinApplyErrors returns for an
// interface apply failure that the kernel refused for want of privilege. Its
// fix is privilege.CapabilityRemedy("CAP_NET_ADMIN"), so the operator reads the
// corrective action that fits how this ze was started, and not just the
// syscall text (ai/rules/user-facing-errors.md).
//
// Interface work is rtnetlink RTM_NEWLINK/RTM_NEWADDR, which the kernel gates on
// CAP_NET_ADMIN. An unprivileged ze therefore fails EVERY interface operation
// and aborts startup, so the operator needs the capability named at the point
// of failure: the generic capability inventory taken at start
// (internal/core/privilege/check_linux.go, CheckPrivileges) is logged at debug
// only and shown in show doctor as information, so this error is the one place
// the interface impact is reported.
const privilegeWhy = "interface configuration needs CAP_NET_ADMIN, which this ze process does not hold, so the kernel refused the change"

// lacksPrivilege reports whether any apply error was the kernel refusing the
// operation for want of privilege. rtnetlink returns EPERM, and some paths EACCES;
// syscall.Errno.Is maps both to os.ErrPermission, so this needs no build tag and
// no errno spelling of its own.
func lacksPrivilege(errs []error) bool {
	for _, e := range errs {
		if errors.Is(e, os.ErrPermission) {
			return true
		}
	}
	return false
}

// joinApplyErrors logs each error at Warn level and returns the error the
// plugin's configure/reload callback reports to the engine.
//
// It WRAPS a cause rather than summarizing one away: this error is what the
// operator sees on stderr when startup aborts, and "N errors (see log for
// details)" pointed at a log the caller may not have (the engine's copy of this
// error crosses an RPC boundary as text). One error is wrapped whole; several
// name the count and wrap the first, which keeps the message bounded while
// still carrying evidence. Every error is logged individually above regardless.
//
// When any error is the kernel refusing for want of privilege (lacksPrivilege),
// the answer is an operator error: the prefix and the missing permission on the
// first line, privilegeWhy followed by the cause on the second, and
// privilege.CapabilityRemedy("CAP_NET_ADMIN") alone on the fix line.
func joinApplyErrors(prefix string, errs []error) error {
	log := loggerPtr.Load()
	for _, e := range errs {
		log.Warn(prefix, "err", e)
	}
	cause := errs[0]
	if len(errs) > 1 {
		cause = fmt.Errorf("%d errors, first: %w", len(errs), errs[0])
	}
	if isMissingAnswer(errs[0]) {
		return missingAnswerError(prefix, withUnfinished(cause, errs), whyUndone)
	}
	if lacksPrivilege(errs) {
		// The remedy depends on how this ze was started: the systemd unit
		// repair under ze.service, a restart holding the capability otherwise.
		return opererr.Wrap(cause, prefix+": Ze has no permission to configure interfaces",
			privilegeWhy, privilege.CapabilityRemedy("CAP_NET_ADMIN"))
	}
	return fmt.Errorf("%s: %w", prefix, cause)
}

// DHCPStopper is the subset of ifacedhcp.DHCPClient needed by the
// interface plugin to stop running clients. Defined as an interface
// so the iface package does not import ifacedhcp directly.
type DHCPStopper interface {
	Stop()
}

// dhcpClientFactory is set by the ifacedhcp package at init time via
// SetDHCPClientFactory. It returns a started DHCP client or an error.
// The interface plugin calls this to create clients without importing
// the ifacedhcp package.
var dhcpClientFactory func(ifaceName string, unit string, eb ze.EventBus, v4, v6 bool, hostname, clientID string, pdRequested bool, pdLength int, duid, duidDevice string, routeMetric int) (DHCPStopper, error)

// SetDHCPClientFactory registers the factory function used to create
// DHCP clients. Called from ifacedhcp's init().
func SetDHCPClientFactory(f func(string, string, ze.EventBus, bool, bool, string, string, bool, int, string, string, int) (DHCPStopper, error)) {
	dhcpClientFactory = f
}

// dhcpParams holds the config parameters for a DHCP client so reconcile
// can detect changes and restart clients when config changes.
type dhcpParams struct {
	v4, v6             bool
	hostname, clientID string
	pdRequested        bool
	pdLength           int
	duid               string
	// duidDevice is the kernel device whose hardware address builds the
	// DUID-LL and the IAIDs, empty for the unit's own device. A
	// pppoe-client names its source interface: the PPP device has none.
	duidDevice string
	// routePriority is the kernel metric of the default route the lease
	// installs: defaultLearnedRouteMetric unless the unit sets route-priority.
	routePriority int
	// routePrioritySet says the operator wrote route-priority on the unit.
	// Only that answers whether ze owns this interface's IPv6 default routes;
	// routePriority alone cannot, because its default is now non-zero.
	routePrioritySet bool
	// instance is the named network instance of a pppoe-client. A session that moves to
	// another one starts again, and its DHCPv6 client with it: the servers of the old lease
	// leave the resolver of the router, or enter it.
	instance string
}

// dhcpEntry tracks a running DHCP client and the params it was created with.
type dhcpEntry struct {
	client      DHCPStopper
	params      dhcpParams
	gateway     string // last known gateway from DHCP lease (for link failover)
	metricState routeMetricState
}

// reconcileDHCP starts DHCP clients for newly enabled units, stops clients
// for units that are no longer DHCP-enabled, and restarts clients whose
// config parameters changed. Called from OnConfigure and OnConfigApply.
func reconcileDHCP(cfg *ifaceConfig, eb ze.EventBus, active map[dhcpUnitKey]dhcpEntry, log *slog.Logger) {
	if dhcpClientFactory == nil {
		return
	}

	desired := configuredDHCP(cfg)

	// Auto-discovery: if dhcp-auto is true and no explicit DHCP is configured,
	// find the first ethernet interface and run DHCPv4 on it.
	//
	// The question is what the config DECLARES, not what ze runs: the leaf
	// promises to stand aside when "any explicit DHCP config exists"
	// (yang/ze-iface-conf.yang, leaf dhcp-auto), and disabling the interface
	// that carries that config tells ze to run no client, never to go and find
	// another NIC. desired can no longer answer it, because desired now
	// subtracts the disabled units.
	if cfg.DHCPAuto && !dhcpDeclared(cfg) {
		if name := discoverPrimaryEthernet(log); name != "" {
			// Bring the interface administratively UP before DHCP.
			// Without this, the kernel cannot send DHCP packets. An
			// interface read as up already gets no write, which would need
			// CAP_NET_ADMIN for a change that changes nothing.
			if b := GetBackend(); b != nil {
				if !adminUpHeld(b, name) {
					if err := b.SetAdminUp(name); err != nil {
						log.Warn("interface: dhcp-auto: failed to bring up", "iface", name, "err", err)
					}
				}
			}
			key := dhcpUnitKey{ifaceName: name, unit: dhcpAutoUnit}
			// dhcp-auto writes no unit, so it takes the same learned-route
			// metric an unset route-priority gives a configured one.
			desired[key] = dhcpParams{v4: true, routePriority: defaultLearnedRouteMetric}
			log.Info("interface: dhcp-auto discovered primary ethernet", "iface", name)
		}
	}

	// Stop clients that are no longer desired or whose params changed.
	for key := range active {
		entry := active[key]
		newParams, stillDesired := desired[key]
		if !stillDesired || newParams != entry.params {
			if stillDesired {
				log.Info("interface: restarting DHCP client (config changed)", "iface", key.ifaceName, "unit", key.unit)
			} else {
				log.Info("interface: stopping DHCP client", "iface", key.ifaceName, "unit", key.unit)
			}
			entry.client.Stop()
			delete(active, key)
		}
	}

	// Start clients that are newly desired (or restarted after param change).
	for key, p := range desired {
		if _, running := active[key]; running {
			continue
		}
		client, err := dhcpClientFactory(key.ifaceName, key.unit, eb, p.v4, p.v6, p.hostname, p.clientID, p.pdRequested, p.pdLength, p.duid, p.duidDevice, p.routePriority)
		if err != nil {
			log.Warn("interface: DHCP client creation failed",
				"iface", key.ifaceName, "unit", key.unit, "err", err)
			continue
		}
		active[key] = dhcpEntry{client: client, params: p}
		log.Info("interface: DHCP client started", "iface", key.ifaceName, "unit", key.unit, "v4", p.v4, "v6", p.v6)
	}
}

// dhcpDeclared says the operator wrote an enabled dhcp or dhcpv6 block on some
// unit, whether or not the interface or the unit carrying it is disabled.
// dhcp-auto is the only caller and the only question this shape answers: every
// other reader wants the units ze must run a client on, which is
// forEachEnabledUnit (config_apply.go).
func dhcpDeclared(cfg *ifaceConfig) bool {
	if cfg == nil {
		return false
	}
	declared := func(units []unitEntry) bool {
		for i := range units {
			u := &units[i]
			if u.IPv4 != nil && u.IPv4.DHCP != nil && u.IPv4.DHCP.Enabled {
				return true
			}
			if u.IPv6 != nil && u.IPv6.DHCPv6 != nil && u.IPv6.DHCPv6.Enabled {
				return true
			}
		}
		return false
	}
	entries := allIfaceEntries(cfg)
	for i := range entries {
		if declared(entries[i].Units) {
			return true
		}
	}
	if cfg.Loopback == nil {
		return false
	}
	return declared(cfg.Loopback.Units)
}

// discoverPrimaryEthernet finds the ethernet interface of the default network
// instance whose name comes first. Used by dhcp-auto mode to avoid hardcoding
// interface names. Returns "" if no suitable interface is found (e.g., backend not
// loaded, no ethernet). It never answers a member of a named instance, because Ze runs
// no DHCP client there, nor a VRF device, which has a MAC address and is no port.
func discoverPrimaryEthernet(log *slog.Logger) string {
	infos, err := ListDefaultInstanceInterfaces()
	// refuse-by-default: guards dhcpAutoUnit -- an empty name starts no client, and the warning says why
	if err != nil {
		if !errors.Is(err, ErrBackendNotReady) {
			log.Warn("interface: dhcp-auto starts no DHCP client, because Ze could not read the interfaces",
				"err", err, "code", codeDoctorIfaceStateUnread, "fix", "ze show interface")
		}
		return ""
	}
	first := ""
	for i := range infos {
		if infoToZeType(&infos[i]) != zeTypeEthernet {
			continue
		}
		if first == "" || infos[i].Name < first {
			first = infos[i].Name
		}
	}
	if first == "" {
		log.Debug("interface: dhcp-auto found no ethernet interface")
	}
	return first
}

// deprioritizedMetric is the route metric applied when a link goes down.
// Matches gokrazy's behavior (priority 1024 for downed links).
const deprioritizedMetric = 1024

// routeMetricState says where a link handler last put an interface-layer
// default route. A handler that does not know moves a route that is not there:
// (*monitor).handleLinkUpdate (internal/plugins/iface/netlink/monitor_linux.go)
// emits up or down on EVERY RTM_NEWLINK for a link it already knows, with no
// comparison against the state it last reported, so an MTU change or a carrier
// bounce reaches these handlers many times with nothing to do. Each repeat cost
// a delete the kernel refused, a replace that reinstalled the route it had just
// refused to delete, and the route-table read that a refused delete triggers
// (reportRemoveRouteMiss, internal/plugins/iface/netlink/manage_linux.go).
//
// routeMetricUnknown is the zero value and says ze does not know which metric
// carries this route. The handler then runs its full remove-and-add, and three
// paths reach it:
//
//   - An entry ze has not moved since the process started. A previous run that
//     deprioritized the route and exited left it at base + deprioritizedMetric,
//     and the first link event after the lease is what clears it.
//   - A lease event (handleDHCPLeaseEvent), because the DHCP client publishes
//     the lease whether or not its own route install succeeded.
//   - A handler whose AddRoute failed after its RemoveRoute had already taken
//     the route away. The route is then at neither metric, and the full run on
//     the next event is the repair.
type routeMetricState uint8

const (
	routeMetricUnknown routeMetricState = iota
	routeMetricBase
	routeMetricDeprioritized
)

// effectiveMetric returns the metric an interface-layer route is installed at:
// the deprioritized one when a link handler moved it there, the base one
// otherwise. A remove that names the other metric matches nothing, and the
// route it meant to remove stays in the kernel.
func effectiveMetric(base int, state routeMetricState) int {
	if state == routeMetricDeprioritized {
		return base + deprioritizedMetric
	}
	return base
}

// handleDHCPLeaseEvent updates the stored gateway for link-state failover.
func handleDHCPLeaseEvent(data string, active map[dhcpUnitKey]dhcpEntry, log *slog.Logger) {
	var payload struct {
		Name   string `json:"name"`
		Unit   string `json:"unit"`
		Router string `json:"router"`
	}
	if err := json.Unmarshal([]byte(data), &payload); err != nil || payload.Router == "" {
		return
	}
	key := dhcpUnitKey{ifaceName: payload.Name, unit: payload.Unit}
	if entry, ok := active[key]; ok {
		entry.gateway = payload.Router
		// A lease says nothing reliable about which metrics carry a route now.
		// (*DHCPClient).installV4Lease (internal/plugins/iface/dhcp/dhcp_v4_linux.go)
		// installs at the configured metric and then publishes the lease even
		// when that install returned an error (it retries the install later),
		// and its install removes no route
		// a link handler put at the deprioritized metric. Recording either
		// metric here would make the next link event a no-op over a kernel that
		// holds something else, so record that ze does not know: the next link
		// event runs its full remove-and-add and converges the two.
		entry.metricState = routeMetricUnknown
		active[key] = entry
		log.Debug("interface: stored DHCP gateway for failover", "iface", payload.Name, "gw", payload.Router)
	}
}

// handleLinkDown is called by the link worker when an interface carrier drops.
// If there's a DHCP client on that interface with a known gateway, remove the
// normal-metric route and add a deprioritized one. A down event for a route
// already at the deprioritized metric moves nothing (routeMetricState).
// Caller MUST hold dhcpMu.
func handleLinkDown(ifaceName string, active map[dhcpUnitKey]dhcpEntry, log *slog.Logger) {
	for key := range active {
		entry := active[key]
		if key.ifaceName != ifaceName || entry.gateway == "" {
			continue
		}
		if entry.metricState == routeMetricDeprioritized {
			// The route is already at the deprioritized metric. A repeated down
			// event has nothing to move, and moving it again would delete a
			// route that is not at the base metric any more.
			return
		}
		baseMetric := entry.params.routePriority
		newMetric := baseMetric + deprioritizedMetric
		log.Info("interface: link down, deprioritizing route", "iface", ifaceName, "gw", entry.gateway, "from", baseMetric, "to", newMetric)
		// Remove the base-metric route first, then add deprioritized.
		// Linux route identity is (dst, gw, link, metric) so RouteReplace
		// with a different metric creates a second entry, not a replacement.
		_ = RemoveRoute(ifaceName, "0.0.0.0/0", entry.gateway, baseMetric, rtproto.Iface)
		if err := AddRoute(ifaceName, "0.0.0.0/0", entry.gateway, newMetric, rtproto.Iface); err != nil {
			// The remove landed and the add did not, so the kernel now holds
			// this route at neither metric. Record that ze does not know where
			// it is BEFORE leaving: an entry still claiming a metric makes the
			// next opposite event a no-op, and the route stays gone until the
			// next lease. routeMetricUnknown is what makes that event run its
			// full remove-and-add and put the route back.
			entry.metricState = routeMetricUnknown
			active[key] = entry
			log.Debug("interface: deprioritize route failed", "iface", ifaceName, "err", err)
			return
		}
		entry.metricState = routeMetricDeprioritized
		active[key] = entry
		return
	}
}

// handleLinkUp is called by the link worker when an interface carrier is
// restored. Removes the deprioritized route and installs normal metric. An up
// event for a route already at the base metric restores nothing
// (routeMetricState).
// Caller MUST hold dhcpMu.
func handleLinkUp(ifaceName string, active map[dhcpUnitKey]dhcpEntry, log *slog.Logger) {
	for key := range active {
		entry := active[key]
		if key.ifaceName != ifaceName || entry.gateway == "" {
			continue
		}
		if entry.metricState == routeMetricBase {
			// The route is already at the base metric. A repeated up event has
			// nothing to restore.
			return
		}
		baseMetric := entry.params.routePriority
		oldMetric := baseMetric + deprioritizedMetric
		log.Info("interface: link up, restoring route priority", "iface", ifaceName, "gw", entry.gateway, "from", oldMetric, "to", baseMetric)
		// Remove the deprioritized route, restore base metric.
		_ = RemoveRoute(ifaceName, "0.0.0.0/0", entry.gateway, oldMetric, rtproto.Iface)
		if err := AddRoute(ifaceName, "0.0.0.0/0", entry.gateway, baseMetric, rtproto.Iface); err != nil {
			// See handleLinkDown: the route is at neither metric now, so the
			// entry MUST NOT keep claiming one. The next down event then runs
			// its full remove-and-add and puts the route back.
			entry.metricState = routeMetricUnknown
			active[key] = entry
			log.Debug("interface: restore route priority failed", "iface", ifaceName, "err", err)
			return
		}
		entry.metricState = routeMetricBase
		active[key] = entry
		return
	}
}

// parseRouterEvent decodes a router-discovered or router-lost payload far
// enough to key it in the link queue. A payload the handlers would refuse --
// unparseable, or missing either field -- is refused here instead, so the queue
// never holds an entry no handler would act on.
func parseRouterEvent(data string) (RouterEventPayload, bool) {
	var payload RouterEventPayload
	if err := json.Unmarshal([]byte(data), &payload); err != nil || payload.Name == "" || payload.RouterIP == "" {
		return RouterEventPayload{}, false
	}
	return payload, true
}

// handleRouterDiscovered processes a router-discovered event from the netlink monitor.
// It installs an IPv6 default route via the discovered router with
// the route-priority metric the operator wrote for that interface. On an
// interface that priorities does not name it does nothing: the commit that gives Ze the
// default routes of the interface reads which routers it has (learnRouters).
//
// priorities is the map suppressRAForConfig published, so the interfaces ze
// installs ::/0 on are exactly the interfaces whose kernel RA default route ze
// demoted (writtenRoutePriorities).
// Caller MUST hold dhcpMu.
func handleRouterDiscovered(data string, routers map[routerKey]routerEntry, priorities map[string]int, log *slog.Logger) {
	payload, valid := parseRouterEvent(data)
	if !valid {
		return
	}
	key := routerKey{ifaceName: payload.Name, routerIP: payload.RouterIP}
	metric := priorities[payload.Name]
	if metric <= 0 {
		return
	}
	if entry, tracked := routers[key]; tracked && entry.silent {
		entry.silent = false // It was heard again.
		routers[key] = entry
	}
	held, err := followRouters(payload.Name, routers, log)
	if err != nil {
		reportRoutersNotRead(log, payload.Name, err)
	}
	entry, tracked := routers[key]
	if tracked {
		if held != nil {
			held.displace(key, routers, log)
		}
		// The entry can claim a route that the kernel deleted with the link, or none after a
		// write that failed. settleRouter writes nothing when the route is there.
		if err := settleRouter(key, routers, metric, log); err != nil {
			reportRouteUnlessGone(log, key, metric, err)
		}
		return
	}
	entry = routerEntry{metric: metric}
	if held != nil {
		// The route can be gone by now, and a later event says so.
		if !held.admit(key, metric, routers, log) {
			return
		}
		held.displace(key, routers, log)
		entry = routers[key]
		if !entry.serves() {
			return
		}
	} else if err != nil {
		// Nothing says how long the router lives. The next resync reads it.
		entry.readAt = time.Now().Add(routerReadAgain)
	}
	table, err := addRouterRoute(key, metric)
	if errors.Is(err, errOutsideInstance) {
		// The next event for this router can be a long time away, so the entry stays and
		// refreshRouterRoutes writes the route once the interface is in its instance.
		entry.waits = true
		routers[key] = entry
		log.Info("interface: IPv6 default route waits, because the interface is not in its network instance yet",
			"iface", payload.Name, "router", payload.RouterIP)
		return
	}
	if err != nil {
		reportDefaultRouteFailed(log, key, metric, err)
		if held != nil {
			entry.writeLater()
			routers[key] = entry
		}
		return
	}
	entry.metricState, entry.table, entry.waits = routeMetricBase, table, false
	routers[key] = entry
	log.Info("interface: IPv6 default route installed", "iface", payload.Name, "router", payload.RouterIP, "metric", metric)
}

// handleRouterLost processes a router-lost event. It removes the IPv6 default route that was
// installed for this router. For a route that the kernel deleted, the routes that are there now
// decide (followRouters): the kernel also deletes them when the link is set down, and the route
// of Ze then comes back with the link. The monitor sends none for a carrier loss:
// handleLinkDownIPv6 moves the route then.
// Caller MUST hold dhcpMu.
func handleRouterLost(data string, routers map[routerKey]routerEntry, log *slog.Logger) {
	payload, valid := parseRouterEvent(data)
	if !valid {
		return
	}
	key := routerKey{ifaceName: payload.Name, routerIP: payload.RouterIP}
	entry, exists := routers[key]
	if !exists {
		return // not tracking this router
	}
	switch payload.Cause {
	case RouterUnreachable, RouterBecameHost:
		// RFC 4861 Section 7.3.3: "When a node detects that a neighbor has changed from being a
		// router to being a host, the node MUST remove that router from the Default Router List"
		//
		// The kernel can keep its route at the losing metric. So the entry stays too, and says
		// that the route in the list is of no use (learnRouters). The router serves again when the
		// monitor announces it. With neither a lifetime nor a reading to come, nothing would ever
		// end the entry.
		if entry.hasEnd() {
			withdrawRouter(key, routers)
			entry = routers[key]
			entry.silent = true
			routers[key] = entry
			log.Info("interface: IPv6 default route removed", "iface", key.ifaceName, "router", key.routerIP, "cause", payload.Cause)
			writeRemainingRouter(payload.Name, routers, log)
			return
		}
	case RouterDeviceDeleted:
	case RouterRouteDeleted, "":
		held, err := followRouters(payload.Name, routers, log)
		if err != nil {
			reportRoutersNotRead(log, payload.Name, err)
		}
		if held != nil {
			return
		}
	}
	dropRouter(key, routers, log)
	writeRemainingRouter(payload.Name, routers, log)
}

// writeRemainingRouter makes sure that the interface has a default route through one of its
// other routers, after one was lost. The kernel holds one route for each destination, metric
// and table, so the routers of one interface share it, and the lost router can have been the
// one it named. When it was not, settleRouter finds the route and nothing changes.
// Caller MUST hold dhcpMu.
func writeRemainingRouter(ifaceName string, routers map[routerKey]routerEntry, log *slog.Logger) {
	for key, entry := range routers {
		if key.ifaceName != ifaceName {
			continue
		}
		if err := settleRouter(key, routers, entry.metric, log); err != nil {
			// The next link event, or the next announcement of the router, writes the route.
			// A deleted device ends here too, as each of its routers is lost in turn.
			reportRouteUnlessGone(log, key, entry.metric, err)
			continue
		}
		if !routers[key].waits {
			return
		}
	}
}

// handleLinkDownIPv6 deprioritizes all IPv6 default routes on an interface
// when its carrier drops. Same pattern as IPv4 handleLinkDown.
// Caller MUST hold dhcpMu.
func handleLinkDownIPv6(ifaceName string, routers map[routerKey]routerEntry, log *slog.Logger) {
	for key, entry := range routers {
		if key.ifaceName != ifaceName || entry.metricState == routeMetricDeprioritized {
			continue
		}
		if !entry.serves() {
			continue // it has no route
		}
		newMetric := entry.metric + deprioritizedMetric
		log.Info("interface: link down, deprioritizing IPv6 route", "iface", ifaceName, "router", key.routerIP, "from", entry.metric, "to", newMetric)
		if err := moveRouterRoute(key, &entry, entry.metric, newMetric); err != nil {
			// See handleLinkDown: the route is at neither metric now, and
			// moveRouterRoute made the entry claim none, so the next up event
			// writes it. It fails each time the link is set down, because the
			// kernel then takes no route over it, so this is no warning. The routes of the
			// kernel went too.
			entry.doubt()
			routers[key] = entry
			log.Debug("interface: IPv6 deprioritize failed", "iface", ifaceName, "err", err)
			continue
		}
		entry.metricState = routeMetricDeprioritized
		entry.readSoon() // A route of the kernel can win over it at this metric.
		routers[key] = entry
	}
}

// handleLinkUpIPv6 restores all IPv6 default routes on an interface
// when its carrier is restored.
// Caller MUST hold dhcpMu.
func handleLinkUpIPv6(ifaceName string, routers map[routerKey]routerEntry, log *slog.Logger) {
	for key, entry := range routers {
		if key.ifaceName != ifaceName || entry.metricState == routeMetricBase {
			continue
		}
		if !entry.serves() {
			continue // it has no route
		}
		oldMetric := entry.metric + deprioritizedMetric
		log.Info("interface: link up, restoring IPv6 route priority", "iface", ifaceName, "router", key.routerIP, "from", oldMetric, "to", entry.metric)
		if err := moveRouterRoute(key, &entry, oldMetric, entry.metric); err != nil {
			// See handleLinkDown: the route is at neither metric now, and
			// moveRouterRoute made the entry claim none. The next resync tries again
			// (followDueRouters). The routes of the kernel can have gone too.
			entry.doubt()
			routers[key] = entry
			if !entry.waits {
				reportRouteUnlessGone(log, key, entry.metric, err)
			}
			continue
		}
		entry.metricState = routeMetricBase
		entry.doubt() // The link can have been set down in between, and the routes of the kernel gone with it.
		routers[key] = entry
	}
}

// writtenRoutePriorities returns, per interface, the route-priority the
// operator WROTE above 0 on one of its units that also accepts Router
// Advertisements when it forwards (ipv6Settings.acceptsRAForwarding). It is the ONE answer to "does ze
// own the IPv6 default routes of this interface": suppressRAForConfig demotes those of the
// kernel on exactly the interfaces in this map, and
// handleRouterDiscovered installs ::/0 at the metric each one carries.
//
// Deriving that answer twice, from two different sources, is the defect this
// replaced. The suppression read the config while the install read the running
// DHCP clients, and reconcileDHCP starts no client for a unit that enables
// neither DHCPv4 nor DHCPv6. A SLAAC-only unit carrying route-priority was
// therefore suppressed and never installed for: ze deleted the kernel's RA
// default route and put none of its own back, leaving the interface with no
// IPv6 default route at all.
//
// The WRITTEN value is the test, not the effective one: route-priority defaults
// to defaultLearnedRouteMetric, so an interface whose units never mention the
// leaf is absent from this map and the kernel keeps its RA default routes.
// RA routes are per-device, not per-unit, so when several untagged units of one
// interface write both leaves, the first written value above 0 wins. A unit with
// route-priority alone ranks its DHCPv4 default route and is absent here. A VLAN unit
// is a device of its own, <entry>.<vlan-id>, and answers for that one alone.
func writtenRoutePriorities(cfg *ifaceConfig) map[string]int {
	priorities := make(map[string]int)
	collect := func(name string, units []unitEntry) {
		for i := range units {
			u := &units[i]
			if u.Disable {
				continue
			}
			if !u.RoutePrioritySet {
				continue
			}
			if u.RoutePriority <= 0 {
				continue
			}
			// The kernel then learns no router, and a route left from before would be all that
			// Ze follows. Ze takes over no routes that nothing keeps true.
			if !u.IPv6.acceptsRAForwarding() {
				continue
			}
			device := unitOSName(name, u)
			if _, seen := priorities[device]; !seen {
				priorities[device] = u.RoutePriority
			}
		}
	}
	// A disabled interface is left out for the same reason a disabled unit is:
	// the takeover writes ra_defrtr_metric on the interface and makes ze own its
	// IPv6 default routes, which is managing a link the operator took out of
	// service.
	//
	// Loopback is absent rather than forgotten, which is why this walks
	// allIfaceEntries instead of forEachEnabledUnit (config_apply.go): lo
	// learns no default route from the network, and naming it here would make
	// cleanupStaleIPv6DefaultRoutes remove every ::/0 route the kernel shows on
	// lo, which is where a blackhole default sits.
	entries := allIfaceEntries(cfg)
	for i := range entries {
		if entries[i].Disable {
			continue
		}
		collect(entries[i].Name, entries[i].Units)
	}
	return priorities
}

// demoteKernelDefault has the kernel write its IPv6 default routes on the given interface at a
// metric that loses to every route of Ze, through the sysctl component, and removes the routes
// that a Ze before this one left. It records the interface in suppressed, for the restore.
func demoteKernelDefault(ifaceName string, suppressed map[string]bool, eb ze.EventBus, log *slog.Logger) {
	if err := tryDemoteKernelDefault(ifaceName, suppressed, eb, log); err != nil {
		reportSysctlEmitFailed(log, ifaceName, raDefrtrMetricKey(ifaceName), "", sysctlevents.EventDefault, err)
	}
}

// raDefrtrMetricKey names the kernel setting for the metric of the default route that the
// kernel writes for a router advertisement on an interface.
func raDefrtrMetricKey(ifaceName string) string {
	return "net.ipv6.conf." + ifaceName + ".ra_defrtr_metric"
}

// acceptRaDefrtrKey names the kernel setting that lets the kernel install the default route of
// a router advertisement on an interface.
func acceptRaDefrtrKey(ifaceName string) string {
	return "net.ipv6.conf." + ifaceName + ".accept_ra_defrtr"
}

// kernelDefaultSource is the source of the two settings in the sysctl component. It is one for
// each interface, and not that of the config leaves, so the restore clears nothing else.
func kernelDefaultSource(ifaceName string) string { return "interface-router:" + ifaceName }

// tryDemoteKernelDefault is demoteKernelDefault for a caller that tries again: it
// answers the failure and leaves the warning to that caller.
//
// accept_ra_defrtr is 1 unless somebody changed it. A Ze from before this mechanism set it to 0
// and could end with no restore. The kernel would then learn no router, and Ze none from it.
// The metric goes first, so the kernel writes no route in between at the metric it had.
func tryDemoteKernelDefault(ifaceName string, suppressed map[string]bool, eb ze.EventBus, log *slog.Logger) error {
	if suppressed[ifaceName] {
		return nil // already demoted
	}
	source := kernelDefaultSource(ifaceName)
	var metric textbuf.Buffer
	metric.Uint(uint64(rtproto.DemotedRAMetric))
	for _, setting := range []sysctlDefault{
		{Key: raDefrtrMetricKey(ifaceName), Value: metric.String()},
		{Key: acceptRaDefrtrKey(ifaceName), Value: "1"},
	} {
		var tb textbuf.Buffer
		payload := tb.Str(`{"key":`).Quoted(setting.Key).Str(`,"value":`).Quoted(setting.Value).Str(`,"source":`).Quoted(source).Str(`}`).String()
		if _, err := eb.Emit(sysctlevents.Namespace, sysctlevents.EventDefault, payload); err != nil {
			return err
		}
	}
	suppressed[ifaceName] = true
	log.Info("interface: demoted the IPv6 default routes of the kernel", "iface", ifaceName, "metric", rtproto.DemotedRAMetric)
	cleanupStaleIPv6DefaultRoutes(ifaceName, log)
	return nil
}

// restoreKernelDefault hands the IPv6 default routes of an interface back to
// the kernel: it withdraws the two settings, so each goes back to the value from before Ze,
// then removes the ::/0 routes ze installed while it owned them. The kernel has its own route
// all the time, and the next advertisement gives it the metric of before.
//
// An Emit failure leaves the interface as it was, demoted and carrying ze's ::/0, and it
// stays in suppressed so a later suppressRAForConfig retries it. Forgetting the interface
// on a failed Emit would leave the metric with nothing that would ever restore it.
func restoreKernelDefault(ifaceName string, suppressed map[string]bool, routers map[routerKey]routerEntry, eb ze.EventBus, log *slog.Logger) {
	if !suppressed[ifaceName] {
		return
	}
	var tb textbuf.Buffer
	payload := tb.Str(`{"source":`).Quoted(kernelDefaultSource(ifaceName)).Str(`}`).String()
	if _, err := eb.Emit(sysctlevents.Namespace, sysctlevents.EventClearSourceDefaults, payload); err != nil {
		log.Warn("interface: failed to restore ra_defrtr_metric; the interface keeps the ::/0 ze installed, and a later reconcile retries",
			"iface", ifaceName, "err", err, "fix", "ze request reload", "code", codeDoctorIfaceDefaultRoute)
		return
	}
	// The kernel owns these routes again, so ze's own go. A commit that gives them back to Ze
	// reads the routers again (learnRouters).
	for key, entry := range routers {
		if key.ifaceName != ifaceName {
			continue
		}
		removeRouterRoute(key, &entry, effectiveMetric(entry.metric, entry.metricState))
		delete(routers, key)
	}
	delete(suppressed, ifaceName)
	log.Info("interface: restored the IPv6 default routes of the kernel", "iface", ifaceName)
}

// suppressRAForConfig demotes the kernel's IPv6 default routes on every interface whose
// config writes a route-priority above 0 and an accept-ra of 2 on one unit, and
// restores them on interfaces that no longer qualify (config removal). DHCPv6 is not
// part of the test: SLAAC and static IPv6 receive the same RAs. accept-ra is: with
// it off the kernel installs no default route, and Ze MUST NOT install one either.
//
// priorities is the map handleRouterDiscovered reads. This function is what
// publishes it, so one derivation decides both halves: the interfaces ze ASKS to
// demote the kernel's RA default route on are the interfaces ze installs its
// own ::/0 on, at the metric of the config.
//
// The two sets differ only while a sysctl event fails to reach the sysctl
// component, and each of the two failures leaves a default route on the
// interface:
//
//   - The demotion failed. demoteKernelDefault records nothing, so the
//     interface is published here and not demoted. Ze removes a route of the kernel
//     that would win over its own (defaultRoutes.displace). Each resync tries again
//     (raDevices.retryFailed, instance_route.go).
//   - The restore failed. restoreKernelDefault emits before it removes
//     anything and keeps the interface in suppressed, so the interface is
//     demoted, not published, and still carries the ::/0 ze installed. The
//     restore loop below retries it on the next call.
//
// In the second state Ze follows the routers it has, and takes no new one. The kernel's own
// routes are there for those.
// Caller MUST hold dhcpMu.
func suppressRAForConfig(cfg *ifaceConfig, suppressed map[string]bool, routers map[routerKey]routerEntry, priorities map[string]int, eb ze.EventBus, log *slog.Logger) {
	if eb == nil {
		// The settings travel on the sysctl event bus. Without a bus ze cannot
		// demote the kernel's RA default route, so it MUST NOT
		// install one of its own: an empty map keeps handleRouterDiscovered off
		// every interface.
		clear(priorities)
		return
	}
	clear(priorities)
	maps.Copy(priorities, writtenRoutePriorities(cfg))

	// Demote on newly qualifying interfaces: exactly the ones just published.
	for name := range priorities {
		demoteKernelDefault(name, suppressed, eb, log)
	}
	// Restore on interfaces that no longer qualify.
	// Collect keys first: restoreKernelDefault deletes from suppressed.
	restoreList := make([]string, 0)
	for name := range suppressed {
		if _, ok := priorities[name]; !ok {
			restoreList = append(restoreList, name)
		}
	}
	for _, name := range restoreList {
		restoreKernelDefault(name, suppressed, routers, eb, log)
	}
	// The config that was just applied, or put back, can have changed a route-priority, or
	// moved an interface to another network instance.
	refreshRouterRoutes(routers, priorities, log)
}

// emitInterfaceRollback publishes the interface:rollback event after rolling
// back a failed reload transaction and reports any emit failure at WARN and on
// the report bus so operators know downstream plugins may hold stale state.
func emitInterfaceRollback(eb ze.EventBus, log *slog.Logger) {
	if eb == nil {
		return
	}
	if _, emitErr := eb.Emit(ifaceevents.Namespace, ifaceevents.EventRollback, ""); emitErr != nil {
		const fix = "ze show interface; ze request reload"
		log.Warn("interface: rollback notification could not be published; downstream plugins may hold stale interface state",
			"event", ifaceevents.EventRollback, "error", emitErr, "fix", fix, "code", codeDoctorIfaceRollbackEmit)
		report.RaiseErrorFix(reportSourceIface, codeDoctorIfaceRollbackEmit, ifaceevents.EventRollback,
			report.FitMessage("Failed to publish interface:rollback notification; downstream plugins may hold stale state: "+emitErr.Error()),
			fix, map[string]any{"event": ifaceevents.EventRollback, reportKeyError: emitErr.Error()})
	}
}

// cleanupStaleIPv6DefaultRoutes removes the ::/0 routes of the interface that were there before
// ze took them over, such as those of a Ze that ended with no restore. A route that the kernel
// learned from a router stays when the backend can tell it: it says how long the router lives,
// and learnRouters replaces it.
//
// It runs before ze has installed any route via handleRouterDiscovered
// (demoteKernelDefault returns early if already demoted). When the device comes back, or when an
// earlier demotion failed, it runs with such routes there, and the raDevices method that
// asked for it writes them again (settleRoutersOf, instance_route.go).
//
// The kernel puts its route in the table of the instance the device is in now, so that is the
// table to clean, whatever the config says.
func cleanupStaleIPv6DefaultRoutes(ifaceName string, log *slog.Logger) {
	routes, table, err := kernelDefaultRoutes(ifaceName)
	var held *defaultRoutes
	if err == nil {
		held, err = readDefaultRoutes(ifaceName)
	}
	if err != nil {
		fix := "ip -6 route show default dev " + ifaceName
		log.Warn("interface: could not list pre-existing IPv6 default routes for stale cleanup; kernel default routes may remain beside Ze routes",
			"iface", ifaceName, "err", err, "fix", fix, "code", codeDoctorIfaceStaleRouteCleanup)
		report.RaiseErrorFix(reportSourceIface, codeDoctorIfaceStaleRouteCleanup, ifaceName,
			report.FitMessage("Failed to list pre-existing IPv6 default routes on "+ifaceName+" for stale cleanup: "+err.Error()),
			fix, map[string]any{reportSourceIface: ifaceName, reportKeyError: err.Error()})
		return
	}
	for _, r := range routes {
		if held.hasLearned(r) {
			continue
		}
		removeKernelDefaultRoute(ifaceName, r, table)
		log.Info("interface: removed stale IPv6 default route", "iface", ifaceName, "gw", r.Gateway, "metric", r.Metric)
	}
}
