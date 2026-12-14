// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- firewall-wireguard plugin registration and engine lifecycle
// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: table.go -- lowering WireGuard lists into ze_wireguard_source_access
// Related: doctor.go -- wireguard-source-access-table doctor check

package wireguard

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"reflect"
	"sync"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
	wireguardyang "github.com/ze-software/ze/internal/component/firewall/plugins/wireguard/yang"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

var (
	wgLogMu sync.RWMutex
	wgLog   = slogutil.Logger(pluginName)
)

func setLogger(l *slog.Logger) {
	if l == nil {
		return
	}
	wgLogMu.Lock()
	wgLog = l
	wgLogMu.Unlock()
}

func logger() *slog.Logger {
	wgLogMu.RLock()
	l := wgLog
	wgLogMu.RUnlock()
	return l
}

// errApplyWithoutVerify refuses a config-apply that arrives without a prior
// config-verify staging its candidate tables.
var errApplyWithoutVerify = errors.New("firewall-wireguard config apply: no verified tables staged (config-apply arrived without config-verify); refusing to report success over the previous tables")

// pendingTables tracks what OnConfigVerify staged for OnConfigApply.
// staged and tables are separate facts so a removal (tables == nil, staged == true)
// is never confused with an unstaged transaction (staged == false).
//
// NOT safe for concurrent use on its own: callers hold mu across stage, take,
// and clear.
type pendingTables struct {
	tables []firewall.Table
	staged bool
}

func (p *pendingTables) stage(tables []firewall.Table) {
	p.tables = tables
	p.staged = true
}

func (p *pendingTables) take() (tables []firewall.Table, staged bool) {
	tables, staged = p.tables, p.staged
	p.clear()
	return tables, staged
}

func (p *pendingTables) clear() {
	p.tables = nil
	p.staged = false
}

//nolint:gochecknoinits // registration: plugin, config builder, and validator register from init
func init() {
	if err := firewall.RegisterConfigTableBuilder(pluginName, buildTablesFromTree); err != nil {
		panic("BUG: firewall-wireguard: config table builder registration failed: " + err.Error())
	}
	if err := config.RegisterTreeValidator("wireguard-source-access", validateWireguardTree); err != nil {
		panic("BUG: firewall-wireguard: tree validator registration failed: " + err.Error())
	}

	reg := registry.Registration{
		Name:              pluginName,
		Description:       "Firewall-enforced source access lists for WireGuard interfaces",
		Features:          "yang",
		YANG:              wireguardyang.ZeFirewallWireguardConf,
		ConfigRoots:       []string{configRoot},
		ConfigReads:       []string{policy.RootName},
		Dependencies:      []string{dependencyFirewall},
		RunsInProcessOnly: true,
		HoldsBoot:         true,
		DataPlaneFeatures: []registry.DataPlaneFeature{{
			ConfigPath:      "interface wireguard",
			Why:             "WireGuard source access lists register firewall tables",
			FollowsSelector: dependencyFirewall,
			InUseKind:       registry.DataPlaneInUsePredicate,
			InUse:           wireguardDataPlaneInUse,
			DisablePaths: []string{
				"interface/wireguard[*]/allow-from",
				"interface/wireguard[*]/deny-from",
			},
		}},
		InProcessConfigVerifier: verifyWireguardConfig,
		RunEngine:               runWireguardPlugin,
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		DoctorChecks: []registry.DoctorCheckDef{{
			Name:         "wireguard-source-access-table",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        725,
			Dependencies: []string{dependencyFirewall},
			Platforms:    []string{"any"},
			Codes:        []string{doctorWireguardAccessMissingCode},
			Check:        checkWireguardAccessTable,
		}},
	}
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.GetYANG = func() string { return wireguardyang.ZeFirewallWireguardConf.SourceText() }
		cfg.ConfigLogger = func(level string) {
			setLogger(slogutil.PluginLogger(reg.Name, level))
		}
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: firewall-wireguard: registration failed: " + err.Error())
	}
}

func verifyWireguardConfig(sections []sdk.ConfigSection) error {
	rules, err := parseWireguardSections(sections)
	if err != nil {
		return err
	}
	tables := buildTables(rules)
	if len(tables) == 0 {
		return nil
	}
	return firewall.ValidateTables(tables)
}

func stageVerifiedTables(sections []sdk.ConfigSection, pending *pendingTables, mu *sync.Mutex) error {
	rules, err := parseWireguardSections(sections)
	if err != nil {
		return err
	}
	tables := buildTables(rules)
	if len(tables) > 0 {
		if err := firewall.ValidateTables(tables); err != nil {
			return err
		}
	}
	mu.Lock()
	pending.stage(tables)
	mu.Unlock()
	return nil
}

func applyStagedTables(
	pending *pendingTables,
	mu *sync.Mutex,
	oldTables []firewall.Table,
	install func([]firewall.Table) error,
) (*sdk.Journal, error) {
	mu.Lock()
	tables, staged := pending.take()
	mu.Unlock()

	if !staged {
		return nil, errApplyWithoutVerify
	}

	j := sdk.NewJournal()
	err := j.Record(
		func() error { return install(tables) },
		func() error { return install(oldTables) },
	)
	if err != nil {
		j.Rollback()
		return nil, err
	}
	return j, nil
}

func applyWireguardTables(tables []firewall.Table, mu *sync.Mutex, currentTables *[]firewall.Table) error {
	mu.Lock()
	prev := *currentTables
	mu.Unlock()

	if reflect.DeepEqual(prev, tables) {
		return nil
	}
	if len(tables) == 0 {
		_ = firewall.RegisterTables(tableOwner, nil) // withdraw registers no name, so it cannot be refused
		if err := firewall.ApplyAll(); err != nil {
			_ = firewall.RegisterTables(tableOwner, prev)
			_ = firewall.ApplyAll()
			return fmt.Errorf("firewall-wireguard withdraw: %w", err)
		}
		mu.Lock()
		*currentTables = nil
		mu.Unlock()
		logger().Info("wireguard source-access table withdrawn")
		return nil
	}

	if err := firewall.RegisterTables(tableOwner, tables); err != nil {
		return fmt.Errorf("firewall-wireguard apply: %w", err)
	}
	if err := firewall.ApplyAll(); err != nil {
		_ = firewall.RegisterTables(tableOwner, prev)
		_ = firewall.ApplyAll()
		return fmt.Errorf("firewall-wireguard apply: %w", err)
	}
	mu.Lock()
	*currentTables = tables
	mu.Unlock()
	logger().Info("wireguard source-access table applied",
		"sets", len(tables[0].Sets),
		"terms", len(tables[0].Chains[0].Terms),
	)
	return nil
}

func runWireguardPlugin(conn net.Conn) int {
	logger().Debug("firewall-wireguard plugin starting")

	p := sdk.NewWithConn(pluginName, conn)
	defer func() { _ = p.Close() }()

	var mu sync.Mutex
	var currentTables []firewall.Table
	var pending pendingTables

	p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		return stageVerifiedTables(sections, &pending, &mu)
	})

	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		rules, err := parseWireguardSections(sections)
		if err != nil {
			return err
		}
		tables := buildTables(rules)
		if len(tables) > 0 {
			if err := firewall.ValidateTables(tables); err != nil {
				return err
			}
		}
		return applyWireguardTables(tables, &mu, &currentTables)
	})

	var activeJournal *sdk.Journal

	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		mu.Lock()
		oldTables := currentTables
		mu.Unlock()

		j, err := applyStagedTables(&pending, &mu, oldTables, func(tables []firewall.Table) error {
			return applyWireguardTables(tables, &mu, &currentTables)
		})
		if err != nil {
			return err
		}
		activeJournal = j
		return nil
	})

	p.OnConfigRollback(func(_ string) error {
		mu.Lock()
		pending.clear()
		mu.Unlock()

		j := activeJournal
		activeJournal = nil
		// refuse-by-default: guards sdk.Plugin.OnConfigRollback -- rollback before apply ran has no journal to undo
		if j == nil {
			return nil
		}
		if errs := j.Rollback(); len(errs) > 0 {
			return fmt.Errorf("firewall-wireguard rollback: %d errors", len(errs))
		}
		return nil
	})

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{configRoot},
		VerifyBudget: 1,
		ApplyBudget:  2,
	})
	if err != nil {
		logger().Error("firewall-wireguard plugin failed", "code", doctorWireguardAccessMissingCode, "error", err)
		return 1
	}

	// Clean-shutdown teardown belongs to the firewall engine (FlushAllTables,
	// gated on flush-on-shutdown; Rule 3 of table-ownership-and-shutdown-flush.md).
	return 0
}
