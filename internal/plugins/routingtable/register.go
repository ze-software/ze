// Design: docs/architecture/static-routes.md -- routing-table plugin registration

package routingtable

import (
	"maps"
	"net"
	"sync"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	rt "github.com/ze-software/ze/internal/core/routingtable"
	"github.com/ze-software/ze/internal/core/slogutil"
	rtyang "github.com/ze-software/ze/internal/plugins/routingtable/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	pluginName       = "routing-table"
	staticPluginName = "static"
)

type routingTableConfig struct {
	tables map[string]uint32
	rules  []routingRule
}

// routingTableState holds the running routing table map alongside the kernel
// rule reconciler so `show routing rule` can validate `| limit table` names
// against the configured tables.
//
// Safe for concurrent use.
type routingTableState struct {
	mu         sync.Mutex
	tables     map[string]uint32
	reconciler *routingRuleReconciler
}

func newRoutingTableState(rec *routingRuleReconciler) *routingTableState {
	return &routingTableState{reconciler: rec}
}

func (s *routingTableState) snapshotTables() map[string]uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.tables) == 0 {
		return map[string]uint32{}
	}
	return maps.Clone(s.tables)
}

func (s *routingTableState) setTables(tables map[string]uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(tables) == 0 {
		s.tables = nil
		return
	}
	s.tables = maps.Clone(tables)
}

func init() {
	// Leaves naming a routing table declare `ze:reference "routing-table"`:
	// the editor completes configured table names, and commit judges them,
	// through this source (reference.go).
	yang.RegisterReferenceSource(ReferenceSourceName, routingTableReference)

	command.RegisterValueKind(command.ValueKind{
		Name:      valueKindRoutingRuleFamily,
		Check:     checkRoutingRuleFamily,
		Noun:      "routing rule family",
		Plural:    "routing rule families",
		Example:   familyNameIPv4,
		Enumerate: routingRuleFamilyTokens,
	})
	command.RegisterChildBoundary(cmdShowRoutingRule)
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod:    wireShowRoutingRule,
			Handler:       forwardShowRoutingRule,
			PluginCommand: cmdShowRoutingRule,
		},
	)

	reg := registry.Registration{
		Name:                 pluginName,
		Description:          "Named routing table registry and standalone fwmark routing rules",
		Features:             "yang",
		YANG:                 rtyang.ZeRoutingTableConf,
		ConfigRoots:          []string{rt.ConfigRoot},
		ConfigReads:          []string{ni.ConfigRoot},
		OptionalDependencies: []string{staticPluginName},
		ConfigNeeds: []registry.ConfigNeed{{
			Path:      []string{rt.ConfigRoot, rt.TableListKey, registry.AnyEntry, staticPluginName},
			Value:     registry.AnyValue,
			Providers: []string{staticPluginName},
		}},
		DataPlaneFeatures: []registry.DataPlaneFeature{{
			ConfigPath:   routingRuleConfigPath,
			Why:          "standalone routing rules program Linux kernel ip rule entries",
			Planes:       []string{"kernel"},
			InUseKind:    registry.DataPlaneInUsePredicate,
			InUse:        routingRuleDataPlaneInUse,
			DisablePaths: []string{rt.RuleConfigPath},
		}},
		Commands:                commandDecls(),
		Pipes:                   pipeDecls(),
		InProcessConfigVerifier: verifyRoutingTableConfig,
		RunEngine:               runRoutingTablePlugin,
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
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
		panic("BUG: routing-table: registration failed: " + err.Error())
	}
}

// routingRuleDataPlaneInUse reports whether the lowered candidate config tree
// defines at least one `routing { rule ... }` entry. Configs carrying only
// `routing { table ... }` entries answer InUse=false so named-table VPP configs
// remain accepted, and VPP start-time exclusion prunes only `routing/rule`.
func routingRuleDataPlaneInUse(tree map[string]any) registry.DataPlaneFeatureUse {
	routingMap, _ := tree[rt.ConfigRoot].(map[string]any)
	if len(configvalue.ListEntries(routingMap[rt.RuleListKey])) == 0 {
		return registry.DataPlaneFeatureUse{}
	}
	return registry.DataPlaneFeatureUse{
		InUse:      true,
		ConfigPath: routingRuleConfigPath,
		SecondFix:  "delete " + routingRuleConfigPath,
	}
}

func verifyRoutingTableConfig(sections []sdk.ConfigSection) error {
	_, _, err := parseRoutingTableSections(sections)
	return err
}

// parseRoutingTableSections reads the single `routing` section of one delivery,
// parsing `routing { table ... }` and validating every `routing { rule ... }`
// entry against the candidate table map and against the network instances of the
// `network` section, which this plugin reads and does not own.
func parseRoutingTableSections(sections []sdk.ConfigSection) (routingTableConfig, bool, error) {
	for _, section := range sections {
		if section.Root != rt.ConfigRoot {
			continue
		}
		tables, err := ParseConfig(section.Data)
		if err != nil {
			return routingTableConfig{}, true, err
		}
		rules, err := parseRoutingRules(section.Data, tables)
		if err != nil {
			return routingTableConfig{}, true, err
		}
		instances, err := networkInstances(sections)
		if err != nil {
			return routingTableConfig{}, true, err
		}
		if err := checkInputInstances(rules, instances); err != nil {
			return routingTableConfig{}, true, err
		}
		return routingTableConfig{
			tables: tables,
			rules:  rules,
		}, true, nil
	}
	return routingTableConfig{}, false, nil
}

// newRoutingTableConfigTx is the plugin's side of the config transaction using
// a fresh kernel rule reconciler.
func newRoutingTableConfigTx() *sdk.ConfigTx[routingTableConfig] {
	return newRoutingTableConfigTxWithState(newRoutingTableState(newRoutingRuleReconciler()))
}

// newRoutingTableConfigTxWithState binds parseRoutingTableSections and an
// atomic table+rule installer over state.
func newRoutingTableConfigTxWithState(state *routingTableState) *sdk.ConfigTx[routingTableConfig] {
	return sdk.NewConfigTx(
		routingTableConfig{},
		parseRoutingTableSections,
		func(cfg routingTableConfig) error {
			return installRoutingTableConfig(state, cfg)
		},
	)
}

// installRoutingTableConfig reconciles standalone routing rules first (so a
// kernel error leaves both rules and registry unchanged) and then publishes
// the routing-table registry atomically.
func installRoutingTableConfig(state *routingTableState, cfg routingTableConfig) error {
	if err := state.reconciler.reconcile(cfg.rules); err != nil {
		return err
	}
	state.setTables(cfg.tables)
	SetRegistry(New(cfg.tables))
	logger().Info("routing-table registry loaded", "count", len(cfg.tables))
	return nil
}

func runRoutingTablePlugin(conn net.Conn) int {
	logger().Debug("routing-table plugin starting")

	p := sdk.NewWithConn(pluginName, conn)
	defer func() { _ = p.Close() }()

	reconciler := newRoutingRuleReconciler()
	defer reconciler.shutdown()

	state := newRoutingTableState(reconciler)
	newRoutingTableConfigTxWithState(state).Register(p)

	p.OnExecuteCommand(func(_, cmdName string, _ []string, _ string, pipe []sdk.PipeOperation) (string, any, error) {
		return handleCommand(state, cmdName, pipe)
	})

	p.OnDoctorCheck(func(name string) ([]rpc.DoctorCheckDiagnostic, error) {
		if name != routingRuleDeleteCheckName {
			return nil, opererr.New(
				"routing-table: unknown doctor check "+name,
				"routing-table only implements the "+routingRuleDeleteCheckName+" runtime check",
				"ze show doctor",
			)
		}
		return reconciler.doctorDeleteFindings(), nil
	})

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	err := p.Run(ctx, sdkRegistration())
	if err != nil {
		logger().Error("routing-table plugin failed", "error", err)
		return 1
	}

	return 0
}

func sdkRegistration() *sdk.Registration {
	return &sdk.Registration{
		WantsConfig:  []string{rt.ConfigRoot, ni.ConfigRoot},
		VerifyBudget: 1,
		ApplyBudget:  2,
		Commands:     commandDecls(),
		Pipes:        pipeDecls(),
		DoctorChecks: []rpc.DoctorCheckDecl{routingRuleDeleteCheckDecl()},
	}
}
