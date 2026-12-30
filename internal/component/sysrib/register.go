package sysrib

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	sysribyang "github.com/ze-software/ze/internal/component/sysrib/yang"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/rib/distance"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const configRootRIB = "rib"

// Columns the route views declare in their column order and address fields.
const (
	// columnDistance is the path's administrative distance column. The
	// `rib distance` config container shares its spelling and is a different
	// fact, so it does not use this name.
	columnDistance = "distance"
	columnFamily   = "family"
	columnNextHop  = "next-hop"
	// columnPrefix is the route's prefix field. It shares its spelling with
	// ribrows.KeyPrefix, the `| limit prefix` key, and stays a separate name
	// because a column and a limit key are different facts.
	columnPrefix = "prefix"
)

func sysRIBSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: sysribevents.Namespace + ":" + sysribevents.EventBestChange},
		{Message: sysribevents.Namespace + ":" + sysribevents.EventReplayComplete},
		{Message: mplsfib.Namespace + ":" + mplsfib.EventBindingReplayRequest},
	}
}

func sysRIBReceives() []rpc.MessageReceiveDecl {
	return []rpc.MessageReceiveDecl{
		{Message: sysribevents.Namespace + ":" + sysribevents.EventReplayRequest},
		{Message: mplsfib.Namespace + ":" + mplsfib.EventLabelBinding},
	}
}

func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:        routeViewDoctorCode,
		Title:       "The system routing view is unavailable",
		Description: "The system RIB is initializing, reconstructing, stopped, or failed to synchronize its authoritative routing view and forwarding output. The runtime doctor finding reports the actual consumer state and the configured instance's restart command in either placement.",
		Examples:    []string{"ze show doctor", "ze show diagnostic " + routeViewDoctorCode},
	}); err != nil {
		panic("BUG: sysrib routing-view diagnostic registration refused: " + err.Error())
	}
	// The filter attachment points this plugin's config holds, with the route
	// fields their routes carry and a filter there may set (the route field
	// vocabulary, internal/component/policy/fields.go).
	policy.MustRegisterRouteAttachment(configRootRIB, "rib import",
		[]policy.Field{policy.FieldPrefix, policy.FieldFamily, policy.FieldProtocol, policy.FieldNextHop, policy.FieldInterface, policy.FieldMetric, policy.FieldTag, policy.FieldLevel, policy.FieldRouteType},
		[]policy.Field{policy.FieldDistance, policy.FieldTag})
	// The import chain is compiled into the Loc-RIB gate by the policy plugin.
	policy.MustRegisterRIBImport(policy.RIBImport{Attachment: "rib import", Root: configRootRIB, Scope: policy.RIBScopeCentral})
	// The shared show rib query fixes a refused `| limit` line with the key
	// the operator typed and an example its value kind accepts, read through
	// the key declarations of show_rib_pipes.go (showRIBKeyExample).
	ribrows.RegisterKeyExamples(showRIBKeyExample)

	_ = events.RegisterNamespace(sysribevents.Namespace,
		sysribevents.EventBestChange, sysribevents.EventReplayRequest,
		sysribevents.EventReplayComplete, sysribevents.EventRouteInstall, sysribevents.EventRouteMetrics,
	)
	for _, msg := range []string{
		sysribevents.EventBestChange,
		sysribevents.EventReplayRequest,
		sysribevents.EventReplayComplete,
		sysribevents.EventRouteInstall,
		sysribevents.EventRouteMetrics,
	} {
		if err := events.RegisterMessage(sysribevents.Namespace, msg); err != nil {
			panic("BUG: sysrib: register message " + msg + ": " + err.Error())
		}
	}

	reg := registry.Registration{
		Name:        configRootRIB,
		Description: "System RIB: resolves authoritative routes and publishes forwarding changes",
		Features:    "yang",
		YANG:        sysribyang.ZeRibConf,
		ConfigRoots: []string{configRootRIB},
		// StartAfter, never a load: BGP can populate the shared authority first,
		// but the system RIB also consumes every other registered route source
		// without a BGP process (./le plugin coupling check).
		StartAfter: []string{"bgp-rib"},
		// policy is a hard dependency of every protocol with a filter attachment:
		// the filter instances its chains name live under the policy root.
		Dependencies:            []string{policy.PluginName},
		InProcessConfigVerifier: verifySysRIBConfig,
		Sends:                   sysRIBSends(),
		Receives:                sysRIBReceives(),
		RunEngine:               runSysRIBPlugin,
		Commands:                commandDecls(),
		Pipes:                   pipeDecls(),
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		ConfigureMetrics: func(reg metrics.Registry) {
			SetMetricsRegistry(reg)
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
		panic("BUG: sysrib: registration failed: " + err.Error())
	}
	// The show commands are declared in YANG, so the dispatcher judges the words
	// typed after each against its node (cmd_show.go).
	plugindispatch.RegisterRPCs(showCommandRPCs()...)
	// The daemon serves this plugin's commands through builtin proxies whether
	// or not the plugin has run, so their answer shapes are declared here too,
	// from the same commandDecls() Stage 1 sends: the Stage 1 restatement is
	// equal and changes nothing, and the plugin stopping leaves them in place.
	if err := command.RegisterDeclaredShapes(commandDecls()); err != nil {
		panic("BUG: sysrib: answer shapes: " + err.Error())
	}
	// show rib's `| limit` keys, its views and its default selector are
	// declared here too, from the same pipeDecls() and commandDecls() Stage 1
	// sends, so a line that selects a protocol provider (`show rib | limit
	// protocol bgp`, `show rib bgp`) reaches that provider whether or not this
	// plugin has run: it starts after bgp-rib, and the RIB counts of show bgp
	// are read through that line. The Stage 1 restatement is equal and records
	// nothing under this plugin's name, so its stop or rollback leaves these in
	// place.
	if err := command.RegisterDeclaredPipes(commandDecls(), pipeDecls()); err != nil {
		panic("BUG: sysrib: pipe operations: " + err.Error())
	}
	if err := command.RegisterDeclaredCommandDeclarations(commandDecls()); err != nil {
		panic("BUG: sysrib: default selector: " + err.Error())
	}
	// show rib answers each registered protocol through the provider that
	// protocol's plugin registers (`show rib | limit protocol <p>`, or the one
	// word `show rib <p>`), its keys and views joining show rib's own
	// (showRIBPipeDecls) on that line alone; the command names no protocol.
	command.RegisterProviderCommand(cmdShowRIB)
	// A provider answers its rows, and the counters of the envelope they go in
	// are completed here, by the command that declares that envelope.
	command.RegisterProviderAnswerFinisher(cmdShowRIB, showRIBFinisher{})
	// show rib rpf and show rib nexthop are subjects of their own: neither
	// inherits show rib's `| limit` keys, views, columns or address fields.
	command.RegisterChildBoundary(cmdShowRIB)
}

// publishDistances installs the resolved table on the shared seam
// (internal/core/rib/distance), where the Loc-RIB reads it each time it ranks.
//
// This is not a convenience. locrib.selectBest ranks across protocols BEFORE
// sysrib sees the route: sysrib consumes one already-arbitrated best per
// prefix. A distance that reaches sysrib alone therefore cannot change
// cross-protocol selection, however carefully it was resolved. The seam is how
// the one declaration reaches the only layer that can act on it.
//
// Callers MUST retain an immutable table and reselect the authoritative Loc-RIB
// after publication. The authenticated routing-view distance handler performs
// that operation and acknowledges its completed authority barrier.
func publishDistances(dist map[string]int) {
	distance.Set(func(protocol string) (uint8, bool) {
		d, ok := dist[protocol]
		if !ok || d < 0 || d > 255 {
			return 0, false
		}
		return uint8(d), true //nolint:gosec // bounded immediately above
	})
}

func verifySysRIBConfig(sections []sdk.ConfigSection) error {
	_, _, err := parseRouteViewConfiguration(sections)
	return err
}

func runSysRIBPlugin(conn net.Conn) int {
	logger().Debug("sysrib plugin starting (RPC)")
	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := runRouteViewPlugin(ctx, sdk.NewWithConn(configRootRIB, conn)); err != nil {
		logger().Error("sysrib plugin failed", "error", err, "code", diagnostic.CodeDoctorPluginStopped)
		return 1
	}
	return 0
}

// runRouteViewPlugin owns the consumer and SDK lifetimes. It MUST join and
// close a successfully opened client before releasing its SDK connection.
func runRouteViewPlugin(ctx context.Context, p *sdk.Plugin) (err error) {
	health := newRouteViewHealth(p.MetricsRegistry(), p.InstanceName)
	p.OnDoctorCheck(health.findings)
	var client *routeViewClient
	defer func() {
		if client != nil {
			err = errors.Join(err, client.Close(ctx), client.Failure())
		}
		if closeErr := p.Close(); closeErr != nil {
			if !errors.Is(closeErr, net.ErrClosed) {
				err = errors.Join(err, closeErr)
			}
		}
	}()
	initial, _, err := parseRouteViewConfiguration(nil)
	if err != nil {
		return err
	}
	s := newSysRIB()
	// ConfigTx serializes its installer. The boot installer transitions only
	// after Open and the complete daemon distance declaration are acknowledged;
	// every later configure, apply and rollback uses that same valid lease.
	var install sdk.ConfigInstaller[routeViewConfiguration]
	install = func(cfg routeViewConfiguration) error {
		opened, err := openRouteViewMonitoredClient(ctx, p, s, cfg.distances, cfg.permitted, health)
		if err != nil {
			return err
		}
		client = opened
		p.OnStarted(opened.Start)
		p.OnEvent(opened.HandleEvent)
		p.OnExecuteInstanceCommand(routeViewCommandHandler(ctx, s, opened))
		install = func(cfg routeViewConfiguration) error {
			return opened.applyConfiguration(ctx, cfg.distances, cfg.permitted)
		}
		return nil
	}
	tx := sdk.NewConfigTx(initial, parseRouteViewConfiguration, func(cfg routeViewConfiguration) error {
		return install(cfg)
	})
	// Register MUST precede Run. The parser declares defaults even when Stage2
	// delivers no rib section, so the boot installer always reaches the daemon.
	tx.Register(p)
	p.OnConfigOperationApply(func(input sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) {
		if input.Operation.Type != rpc.OperationSectionRetire {
			return nil, fmt.Errorf("sysrib: unexpected config operation %q", input.Operation.Type)
		}
		tables, err := retiredSysRIBTableIDs(input.Operation.Params.Config)
		if err != nil {
			return nil, fmt.Errorf("sysrib: decode section-retire payload: %w", err)
		}
		if len(tables) > 0 {
			s.retireTables(tables)
		}
		return &sdk.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
	})
	p.OnConfigOperationRollback(func(input sdk.ConfigOperationRollbackInput) error {
		if !slices.ContainsFunc(input.Operations, func(op rpc.ConfigOperation) bool {
			return op.Type == rpc.OperationSectionRetire
		}) {
			return nil
		}
		return nil
	})
	p.SetEventFormat("json")
	p.SetEnvelope(true)
	return p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{configRootRIB},
		VerifyBudget: 1,
		ApplyBudget:  int(routeViewConfigurationApplyBudget / time.Second),
		Commands:     commandDecls(),
		Pipes:        pipeDecls(),
		DoctorChecks: routeViewDoctorDeclarations(),
		Sends:        sysRIBSends(),
		Receives:     sysRIBReceives(),
		ConfigOperations: []rpc.ConfigOperationDecl{{
			Root:       configRootRIB,
			Decompose:  false,
			Operations: []rpc.ConfigOperationType{rpc.OperationSectionRetire},
		}},
	})
}

func retiredSysRIBTableIDs(raw json.RawMessage) ([]uint32, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var sections []rpc.ConfigDiffSection
	if err := json.Unmarshal(raw, &sections); err != nil {
		return nil, err
	}
	seen := make(map[uint32]struct{}, len(sections))
	tables := make([]uint32, 0, len(sections))
	for _, s := range sections {
		if s.Table == 0 {
			continue
		}
		if s.Table == networkinstance.DefaultTableID {
			continue
		}
		if s.NetworkInstance == networkinstance.DefaultName {
			continue
		}
		if _, dup := seen[s.Table]; dup {
			continue
		}
		seen[s.Table] = struct{}{}
		tables = append(tables, s.Table)
	}
	return tables, nil
}

// routeViewCommandHandler answers the commands of the system RIB. show rib and
// show rib rpf read the table of the network instance the line names, and the
// main table for the bare command.
func routeViewCommandHandler(ctx context.Context, s *sysRIB, client *routeViewClient) sdk.ExecuteInstanceCommandHandler {
	const cmdDone = "done"
	const cmdError = "error"
	return func(instance sdk.CommandInstance, _, command string, args []string, _ string, pipes []sdk.PipeOperation) (string, any, error) {
		switch command {
		case cmdShowRIB:
			data, err := client.ShowRIB(ctx, instance, pipes)
			if err != nil {
				return cmdError, "", err
			}
			return cmdDone, data, nil
		case cmdShowRIBRPF:
			lookup, err := rpfLookupOf(args)
			if err != nil {
				return cmdError, "", err
			}
			lookup.instance = instance
			data, err := readConsumer(s, client, lookup.line(), func(resolvers *nhResolvers) *rpfAnswer {
				return resolvers.showRIBRPF(lookup)
			})
			if err != nil {
				return cmdError, "", err
			}
			return cmdDone, data, nil
		case cmdShowRIBNexthop:
			data, err := readConsumer(s, client, nexthopLine, (*nhResolvers).showRIBNexthop)
			if err != nil {
				return cmdError, "", err
			}
			return cmdDone, data, nil
		default:
			return cmdError, "", opererr.New("Unknown system routing command: "+command,
				"The system RIB serves show rib, show rib rpf and show rib nexthop",
				"ze show rib")
		}
	}
}

// pipeDecls is every pipe operation this plugin declares, for its commands.
// Like commandDecls it has two readers, init() and Stage 1, and MUST stay one
// function.
func pipeDecls() []sdk.PipeDecl {
	return showRIBPipeDecls()
}

// commandDecls names the commands this plugin serves and states what each
// answer holds (pkg/plugin/rpc/types.go, CommandDecl).
//
// It has two readers and MUST stay one function. init() puts it on the
// registry.Registration, which anything linking the composition root reads
// without starting an engine, and the runner sends it in the Stage 1
// registration message, which a running daemon reads.
func commandDecls() []sdk.CommandDecl {
	nextHopColumns, nextHopAddressFields := nextHopRowKeys()
	return []sdk.CommandDecl{
		{
			Name:     cmdShowRIB,
			Instance: true,
			Shape:    rpc.AnswerTypeTable,
			// The core keys of every row of the routes envelope, in reading
			// order, read from the row itself (ribrows.Core).
			Columns:       ribrows.CoreColumns(),
			AddressFields: []string{columnPrefix, columnNextHop},
			// One word after the command is an address, a prefix, the start of
			// one, or a registered protocol; the dispatcher rewrites it into the
			// `| limit` key the first accepting choice names.
			DefaultSelectorChoices: showRIBSelectorChoices(),
		},
		{
			Name:     cmdShowRIBRPF,
			Instance: true,
			Shape:    rpc.AnswerTypeDocument,
			// The lookup's one answer (rpfAnswer), in reading order.
			Columns:       []string{"source", columnFamily, "found", "matched-prefix", columnNextHop, columnDistance, "metric"},
			AddressFields: []string{"source", "matched-prefix", columnNextHop},
			Examples: []rpc.CommandExampleDecl{{
				Command: "show rib rpf family ipv4/unicast address 192.0.2.1",
				Summary: "Find the selected Loc-RIB route a reverse-path forwarding check of the address uses",
			}},
		},
		{
			Name:  cmdShowRIBNexthop,
			Shape: rpc.AnswerTypeTable,
			// The keys of each row of the next-hops envelope, read from the
			// row itself (nextHopRowKeys).
			Columns:       nextHopColumns,
			AddressFields: nextHopAddressFields,
		},
	}
}
