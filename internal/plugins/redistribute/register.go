package redistribute

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"

	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/metrics"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

func redistributeSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: redistevents.ReplayNamespace + ":" + redistevents.ReplayRequestEventType},
		{Message: bgpevents.Namespace + ":" + bgpevents.SendUpdate},
	}
}

func redistributeReceives() []rpc.MessageReceiveDecl {
	return []rpc.MessageReceiveDecl{
		{Message: bgpevents.Namespace + ":" + bgpevents.EventState},
	}
}

// Compile-time contract: the SDK plugin is the engine connection a consumer
// factory builds on (configredist.ConsumerFactory, buildFactoryConsumers).
var _ configredist.RouteUpdater = (*sdk.Plugin)(nil)

func init() {
	// Reserve the dedicated non-redistributable "vrf-leak" protocol identity
	// without registering it as an operator-importable source.
	redistevents.RegisterVRFLeakProtocol()

	// The filter attachment points this plugin's config holds, with the route
	// fields their routes carry and a filter there may set (the route field
	// vocabulary, internal/component/policy/fields.go).
	// RFC 8893 Section 3: redistribution policy carries rpki-validation-state
	// using the same primitive as BGP ingress and egress policy.
	policy.MustRegisterRouteAttachment(Name, chainAttachment,
		[]policy.Field{policy.FieldPrefix, policy.FieldFamily, policy.FieldProtocol, policy.FieldNextHop, policy.FieldMetric, policy.FieldTag, policy.FieldRPKIValidationState},
		[]policy.Field{policy.FieldTag, policy.FieldMetric})

	// A withdrawal its consumer could not confirm (withdrawal_diagnostic.go).
	if err := diagnostic.Register(unconfirmedWithdrawalMeta); err != nil {
		panic("BUG: redistribution withdrawal diagnostic registration: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: unconfirmedWithdrawalCode}); err != nil {
		panic("BUG: redistribution withdrawal event registration: " + err.Error())
	}

	// A route that states no routing table (table_diagnostic.go).
	if err := diagnostic.Register(noTableMeta); err != nil {
		panic("BUG: redistribution no-table diagnostic registration: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: noTableCode}); err != nil {
		panic("BUG: redistribution no-table event registration: " + err.Error())
	}

	// Cross-instance leak failures when a target Loc-RIB or evaluator is unavailable.
	if err := diagnostic.Register(instanceImportSinkMeta); err != nil {
		panic("BUG: redistribution instance-leak diagnostic registration: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: instanceImportSinkCode}); err != nil {
		panic("BUG: redistribution instance-leak event registration: " + err.Error())
	}

	bgpRoots := bgpConfigReadRoots()
	configReads := make([]string, 0, 2+len(bgpRoots))
	configReads = append(configReads, policy.RootName, ni.ConfigRoot)
	configReads = append(configReads, bgpRoots...)

	reg := registry.Registration{
		Name:        Name,
		Description: "Redistribute orchestrator: dispatches protocol route events to registered consumers",
		ConfigRoots: []string{configRoot, instanceRoot, importRoot, instanceImportRoot},
		// policy: each import's chain names instances under the policy root,
		// which this plugin compiles itself (compileRuleChains).
		// network: resolves `from <instance>` names and per-instance BGP presence.
		// bgp (under ze_bgp): detects whether the default instance runs BGP
		// so BGP-to-BGP leaking defers to Option B2 bgp-rib.
		ConfigReads:             configReads,
		InProcessConfigVerifier: verifyRedistributeConfig,
		// policy: the redistribute import chains name filters under the policy root.
		Dependencies: []string{policy.PluginName},
		// bgp is order only. A destination such as BGP whose consumer a
		// factory builds over this plugin's connection (buildFactoryConsumers)
		// needs its engine up before the consumer sends, and its peer state
		// events are what fire the peer-up replay. A config with no bgp block
		// starts no bgp: redistribution between other protocols needs none, and
		// a rule naming BGP without the block is refused before startup
		// (config.RefuseRedistributeRules).
		StartAfter: []string{bgpDestination},
		Sends:      redistributeSends(),
		Receives:   redistributeReceives(),
		RunEngine:  runPlugin,
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		ConfigureMetrics: func(r metrics.Registry) {
			setMetricsRegistry(r)
		},
		ConfigureEventBus: func(eb ze.EventBus) {
			setEventBus(eb)
		},
	}
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.ConfigLogger = func(level string) {
			setLogger(slogutil.PluginLogger(reg.Name, level))
		}
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: " + Name + " registration failed: " + err.Error())
	}
	// A declared root that crosses a list loads nothing by itself, so attach
	// the ConfigNeed to network-instance directly from register.go.
	if err := registry.AddConfigNeed(instancePlugin, registry.ConfigNeed{
		Path:      []string{ni.ConfigRoot, ni.InstanceListKey, registry.AnyEntry, configRoot},
		Value:     registry.AnyValue,
		Providers: []string{Name},
	}); err != nil {
		panic("BUG: " + Name + ": config need of the network instances: " + err.Error())
	}
	if err := registry.AddConfigNeed(instancePlugin, registry.ConfigNeed{
		Path:      []string{ni.ConfigRoot, ni.InstanceListKey, registry.AnyEntry, importLeaf},
		Value:     registry.AnyValue,
		Providers: []string{Name},
	}); err != nil {
		panic("BUG: " + Name + ": config need of cross-instance imports: " + err.Error())
	}
}

func runPlugin(conn net.Conn) int {
	logger().Debug(Name + " plugin starting (RPC)")

	p := sdk.NewWithConn(Name, conn)
	defer func() { _ = p.Close() }()

	ctx, cancel := sdk.SignalContext()
	// Peer-up trigger: fire a targeted redistribute replay to a peer that
	// establishes after an injection (spec-redistribute-late-join-replay).
	coord := newReplayCoordinator()
	var (
		initialized bool
		issues      *issuequeue.Queue
		workers     sync.WaitGroup
	)
	// Register ONE OnOriginAdmissionLookup callback on the single connection
	// before SDK.Run so all per-table BGP consumers share one lookup and one
	// monotonic admission ID counter (AC-41).
	hub := newTableConsumerHub(p)
	hub.ensureTable(mainTable, "")

	// OnStarted runs synchronously before Run enters its event loop. Its run
	// worker MUST finish before the original queue stops and p closes. Stop
	// seals report admission and drains accepted reports. A copied event
	// callback that runs later keeps this queue and logs its late refusal.
	defer func() {
		cancel()
		if !initialized {
			return
		}
		tableHubPtr.CompareAndSwap(hub, nil)
		workers.Wait()
		replayCoordPtr.CompareAndSwap(coord, nil)
		if issues != nil {
			issues.Stop()
		}
	}()

	// The import rules are this plugin's to install: it owns the redistribute
	// root, and the evaluator it reads is the one it sets.
	rules := &ruleState{hub: hub}
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		if !initialized {
			initialized = true
			// The consumer episodes a previous run dispatched to ended with it.
			consumerHeld.beginRun()
			issues = issuequeue.Start(p)
			rules.mu.Lock()
			rules.runtimeContext = withRedistributionIssues(ctx, issues)
			rules.mu.Unlock()
			setTableHub(hub)
			setReplayCoordinator(coord)
		}
		return rules.configure(sections)
	})
	p.OnConfigVerify(rules.verify)
	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error { return rules.apply() })
	p.OnConfigRollback(func(_ string) error { return rules.rollback() })
	p.OnConfigCommitted(func(txID string) error {
		rules.committedTx(txID)
		return nil
	})
	p.OnConfigOperationApply(func(input sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) {
		if input.Operation.Type != rpc.OperationSectionRetire {
			return nil, fmt.Errorf("%s: unexpected config operation %q", Name, input.Operation.Type)
		}
		if err := rules.retireForTx(input.TransactionID, input.Operation.Params.Config); err != nil {
			return nil, err
		}
		return &sdk.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
	})
	p.OnConfigOperationRollback(func(input sdk.ConfigOperationRollbackInput) error {
		if !slices.ContainsFunc(input.Operations, func(op rpc.ConfigOperation) bool {
			return op.Type == rpc.OperationSectionRetire
		}) {
			return nil
		}
		return rules.rollbackRetired(input.TransactionID)
	})

	p.OnStarted(func(startedCtx context.Context) error {
		instanceLeaks.setRuntime(ctx, p)
		hub.start()
		workers.Go(func() {
			run(withRedistributionIssues(startedCtx, issues))
		})
		return nil
	})

	// Peer state subscription is declared in Stage 1 Receives (dormant on
	// non-BGP builds); on a down->up edge fire a targeted replay so a
	// newly-established peer receives the current redistribute route set for
	// its own network instance's routing table. Mirrors the watchdog's
	// state-subscription pattern (in-process DirectBridge via OnStructuredEvent,
	// text fallback via OnEvent).
	p.SetEncoding("text")
	p.OnStructuredEvent(func(events []any) error {
		bus := getEventBus()
		for _, event := range events {
			se, ok := event.(*rpc.StructuredEvent)
			if !ok {
				continue
			}
			if se.PeerAddress == "" {
				continue
			}
			table, known := resolveStateEventTable(se.NetworkInstance, hub)
			if !known {
				logger().Warn(Name+": peer state event names unknown network instance, ignoring",
					"code", diagnostic.CodeDoctorInternalDefect,
					"network_instance", se.NetworkInstance, "peer", se.PeerAddress,
					"fix", "ze show doctor")
				continue
			}
			if se.State == rpc.SessionStateUp {
				coord.onStateUp(bus, table, se.PeerAddress, se.Reason)
			} else if se.State != rpc.SessionStateUnspecified {
				coord.onPeerDown(table, se.PeerAddress)
			}
		}
		return nil
	})
	p.OnEvent(func(eventStr string) error {
		peerAddr, state, reason, instance := parseStateEvent(eventStr)
		if peerAddr == "" {
			return nil
		}
		table, known := resolveStateEventTable(instance, hub)
		// refuse-by-default: guards runPlugin -- text peer state event for an unknown network instance is dropped after warning rather than routed to table 254
		if !known {
			logger().Warn(Name+": text peer state event names unknown network instance, ignoring",
				"code", diagnostic.CodeDoctorInternalDefect,
				"network_instance", instance, "peer", peerAddr,
				"fix", "ze show doctor")
			return nil
		}
		bus := getEventBus()
		if state == "up" {
			coord.onStateUp(bus, table, peerAddr, reason)
		} else {
			coord.onPeerDown(table, peerAddr)
		}
		return nil
	})

	bgpWantsRoots := bgpConfigReadRoots()
	wantsConfig := make([]string, 0, 6+len(bgpWantsRoots))
	wantsConfig = append(wantsConfig, configRoot, instanceRoot, importRoot, instanceImportRoot, policy.RootName, ni.ConfigRoot)
	wantsConfig = append(wantsConfig, bgpWantsRoots...)
	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig: wantsConfig,
		Sends:       redistributeSends(),
		Receives:    redistributeReceives(),
		ConfigOperations: []rpc.ConfigOperationDecl{{
			Root:       instanceRoot,
			Decompose:  false,
			Operations: []rpc.ConfigOperationType{rpc.OperationSectionRetire},
		}},
	}); err != nil {
		logger().Error(Name+" plugin failed", "error", err)
		return 1
	}
	return 0
}

// tableConsumer is one consumer a factory built, and the routing table it serves.
type tableConsumer struct {
	table    uint32
	consumer configredist.RedistConsumer
}

// Consumer constructors register optional SDK callbacks before Run. Registry
// publication still waits for Started, because it can trigger source replay.
// A destination registers its factory from init; this orchestrator imports no
// protocol and a build without the destination carries no factory.
// constructFactoryConsumers MUST precede SDK.Run: constructors register their
// optional callbacks. publishFactoryConsumers MUST follow actual SDK readiness.
// Each factory builds one consumer for each routing table in tables.
func constructFactoryConsumers(updater configredist.RouteUpdater, tables []uint32) []tableConsumer {
	factories := configredist.ConsumerFactories()
	consumers := make([]tableConsumer, 0, len(factories)*len(tables))
	for _, table := range tables {
		for _, factory := range factories {
			consumers = append(consumers, tableConsumer{table: table, consumer: factory.New(updater)})
		}
	}
	return consumers
}

// publishFactoryConsumers MUST follow constructFactoryConsumers and Started.
// Registry visibility may fire a producer replay and therefore requires ready I/O.
func publishFactoryConsumers(consumers []tableConsumer) {
	for _, built := range consumers {
		if configredist.ReregisterConsumer(built.table, built.consumer) {
			logger().Debug(Name+": consumer rebuilt", "destination", built.consumer.Name(), "table", built.table)
		}
	}
}

// parseStateEvent extracts the peer address, state, reason, and optional
// network-instance name from a text state event (the non-DirectBridge /
// external-plugin delivery path). Format:
// "peer 10.0.0.1 remote as 65001 state up [reason attached] [network-instance red] initial-replay 42\n".
// It reads the values after each keyword, not the final token; replay receipts
// are not relevant to this non-readiness consumer. Unrecognized lines return
// ("", "", "", "").
func parseStateEvent(text string) (peerAddr, state, reason, instance string) {
	fields := strings.Fields(strings.TrimRight(text, "\n"))
	if len(fields) < 4 {
		return "", "", "", ""
	}
	if fields[0] != "peer" {
		return "", "", "", ""
	}
	for i := 2; i < len(fields)-1; i++ {
		switch fields[i] {
		case "state":
			i++
			state = fields[i]
		case "reason":
			i++
			reason = fields[i]
		case "network-instance":
			i++
			instance = fields[i]
		}
	}
	if state == "" {
		return "", "", "", ""
	}
	return fields[1], state, reason, instance
}
