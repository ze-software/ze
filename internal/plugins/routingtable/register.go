// Design: docs/architecture/static-routes.md -- routing-table plugin registration

package routingtable

import (
	"maps"
	"net"
	"sync"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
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

// routingTableState holds the running routing-table map alongside the kernel
// rule reconciler so single-root reloads (editing only routing-rule or only
// routing-table) validate and re-resolve against the unchanged sibling root.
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
		Noun:      "routing-rule family",
		Plural:    "routing-rule families",
		Example:   familyNameIPv4,
		Enumerate: routingRuleFamilyTokens,
	})
	command.RegisterChildBoundary(cmdShowRoutingRule)
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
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
		ConfigRoots:          []string{pluginName, routingRuleRoot},
		OptionalDependencies: []string{staticPluginName},
		ConfigNeeds: []registry.ConfigNeed{{
			Path:      []string{pluginName, registry.AnyEntry, staticPluginName},
			Value:     registry.AnyValue,
			Providers: []string{staticPluginName},
		}},
		DataPlaneFeatures: []registry.DataPlaneFeature{{
			ConfigPath:   routingRuleRoot,
			Why:          "standalone routing rules program Linux kernel ip rule entries",
			Planes:       []string{"kernel"},
			InUseKind:    registry.DataPlaneInUsePredicate,
			InUse:        routingRuleDataPlaneInUse,
			DisablePaths: []string{routingRuleRoot},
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
// defines at least one top-level `routing-rule` entry. Configs carrying only
// `routing-table` entries answer InUse=false so named-table VPP configs remain
// accepted, and VPP start-time exclusion prunes only `routing-rule`.
func routingRuleDataPlaneInUse(tree map[string]any) registry.DataPlaneFeatureUse {
	if len(configvalue.ListEntries(tree[routingRuleRoot])) == 0 {
		return registry.DataPlaneFeatureUse{}
	}
	return registry.DataPlaneFeatureUse{
		InUse:      true,
		ConfigPath: routingRuleRoot,
		SecondFix:  "delete " + routingRuleRoot,
	}
}

func verifyRoutingTableConfig(sections []sdk.ConfigSection) error {
	_, _, err := parseRoutingTableSections(sections, nil)
	return err
}

// parseRoutingTableSections reads `routing-table` and `routing-rule` sections
// of one delivery and validates every routing-rule against the candidate
// routing-table map. When state is non-nil (live reload), a root absent from a
// single-root reload carries forward its running counterpart so editing only
// `routing-rule` sees the running tables and deleting a referenced
// `routing-table` is refused even when `routing-rule` did not change.
func parseRoutingTableSections(sections []sdk.ConfigSection, state *routingTableState) (routingTableConfig, bool, error) {
	var (
		tables    map[string]uint32
		ruleJSON  string
		hasTables bool
		hasRules  bool
	)
	for _, section := range sections {
		switch section.Root {
		case pluginName:
			parsed, err := ParseConfig(section.Data)
			if err != nil {
				return routingTableConfig{}, true, err
			}
			tables = parsed
			hasTables = true
		case routingRuleRoot:
			ruleJSON = section.Data
			hasRules = true
		}
	}
	if !hasTables && !hasRules {
		return routingTableConfig{}, false, nil
	}
	if !hasTables {
		if state != nil {
			tables = state.snapshotTables()
		} else {
			tables = map[string]uint32{}
		}
	}

	var (
		rules []routingRule
		err   error
	)
	if hasRules {
		rules, err = parseRoutingRules(ruleJSON, tables)
	} else if state != nil {
		rules, err = resolveCarriedRules(state.reconciler.activeRules(), tables)
	}
	if err != nil {
		return routingTableConfig{}, true, err
	}
	return routingTableConfig{
		tables: tables,
		rules:  rules,
	}, true, nil
}

func resolveCarriedRules(carried []routingRule, tables map[string]uint32) ([]routingRule, error) {
	if len(carried) == 0 {
		return nil, nil
	}
	resolved := make([]routingRule, len(carried))
	for i, r := range carried {
		tableID, exists := tables[r.Table]
		if !exists {
			var problem, fix textbuf.Buffer
			problem.Str(routingRulePrefix).Quoted(r.Name).Str(": routing-table ").Quoted(r.Table).Str(" is not defined")
			fix.Str("set routing-table ").Str(r.Table).Str(" id 100 or delete routing-rule ").Str(r.Name)
			return nil, opererr.New(
				problem.String(),
				"every routing-rule must reference an existing top-level routing-table entry; deleting a referenced table is refused",
				fix.String(),
			)
		}
		r.TableID = tableID
		resolved[i] = r
	}
	return resolved, nil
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
		func(sections []sdk.ConfigSection) (routingTableConfig, bool, error) {
			return parseRoutingTableSections(sections, state)
		},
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
		return handleCommand(reconciler, cmdName, pipe)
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
	err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{pluginName, routingRuleRoot},
		VerifyBudget: 1,
		ApplyBudget:  2,
		Commands:     commandDecls(),
		Pipes:        pipeDecls(),
		DoctorChecks: []rpc.DoctorCheckDecl{routingRuleDeleteCheckDecl()},
	})
	if err != nil {
		logger().Error("routing-table plugin failed", "error", err)
		return 1
	}

	return 0
}
