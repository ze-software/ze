// Design: docs/architecture/firewall/README.md -- Firewall plugin engine (SDK 5-stage)
// Related: register.go -- plugin registration that invokes runEngine
// Related: backend.go -- Backend interface + Load/Get/Close
// Related: accessor.go -- LastApplied/ActiveBackendName consumed by show handlers
// Related: config.go -- ParseFirewallConfig produces []Table from JSON

package firewall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/config/transaction"
	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

var (
	errFirewallNoBackendConfiguredAndNo      = diagnostic.HostVerdict(errors.New("firewall: no backend configured and no OS default available"))
	errFirewallConfigApplyNoBackendAvailable = errors.New("firewall config apply: no backend available")
)

// ConfigRoot is the YANG config root the firewall plugin owns.
// The YANG container name and this constant MUST match.
const ConfigRoot = "firewall"

// backendLeafPath is the YANG path of this component's declared data-plane
// selector leaf.
const backendLeafPath = "/firewall/backend"

// firewallConfig carries parsed firewall state from OnConfigVerify into
// OnConfigApply. Backend is the selected backend name; Tables is the
// desired kernel state. StaticTables holds tables with no sourced-group
// references (applied immediately in Step A OnConfigure); SourcedTables holds
// metadata for tables referencing sourced policy address-groups (applied in
// Step B OnStarted and on live notices). RawData carries the JSON for
// global-options extraction and per-table re-lowering. FlushOnShutdown mirrors
// the `flush-on-shutdown` leaf (default true): remove ze-owned tables on a
// clean daemon stop. Configured says the operator wrote a `firewall {}` block;
// without one the engine runs only for the conntrack helpers. Helpers is
// `system conntrack module`, and HelperTables the tables it lowers to
// (ConntrackHelperTables), which the engine registers under
// conntrackHelperOwner beside its own.
type firewallConfig struct {
	Backend           string
	Tables            []Table
	StaticTables      []Table
	SourcedTables     []SourcedTableMeta
	SourcedByTable    map[string]Table
	DestTermsByTable  map[string][]AppliedDestTerm
	AllSourcedGroups  []string
	SourcedIdentities map[string]policygroup.SourceIdentity
	VerifiedDatasets  map[string]policygroup.StoredDataset
	PolicySection     map[string]any
	ExtraSections     map[string]map[string]any
	RawData           string
	FlushOnShutdown   bool
	Configured        bool
	Helpers           []string
	HelperTables      []Table
}

func (c *firewallConfig) policyLookup() policygroup.Lookup {
	if c == nil {
		return policygroup.FromSection(map[string]any{})
	}
	if c.PolicySection == nil {
		return policygroup.FromSection(map[string]any{})
	}
	return policygroup.FromSection(c.PolicySection)
}

func (c *firewallConfig) attachLoweredSourced(parsed *ParsedFirewallConfig, datasets map[string]policygroup.StoredDataset) {
	c.Tables = parsed.Tables
	c.StaticTables = parsed.StaticTables
	c.SourcedTables = parsed.SourcedTables
	c.AllSourcedGroups = parsed.AllSourcedGroups()
	c.DestTermsByTable = parsed.DestTermsByTable
	c.SourcedByTable = sourcedTablesByBareName(parsed)
	c.VerifiedDatasets = datasets
}

func sourcedTablesByBareName(parsed *ParsedFirewallConfig) map[string]Table {
	if parsed == nil {
		return nil
	}
	if len(parsed.SourcedTables) == 0 {
		return nil
	}
	byName := make(map[string]Table, len(parsed.SourcedTables))
	sourcedSet := make(map[string]string, len(parsed.SourcedTables))
	for _, meta := range parsed.SourcedTables {
		sourcedSet[tableNamePrefix+meta.BareName] = meta.BareName
	}
	for _, tbl := range parsed.Tables {
		if bare, ok := sourcedSet[tbl.Name]; ok {
			byName[bare] = tbl
		}
	}
	return byName
}

// parseConfigSections reads one delivery onto base, the running config. A
// reload hands the engine only the roots that changed, so a root the delivery
// does not carry keeps its running value, while a root the operator deleted
// arrives as an empty section and parses to nothing: an absent `system
// conntrack` block is an empty helper list, and its tables are withdrawn.
// base nil starts from the defaults (boot, offline validate).
func parseConfigSections(sections []sdk.ConfigSection, base *firewallConfig) (*firewallConfig, error) {
	cfg := &firewallConfig{Backend: defaultBackendName, FlushOnShutdown: true}
	var baseExtra map[string]map[string]any
	if base != nil {
		running := *base
		cfg = &running
		baseExtra = base.ExtraSections
	}
	extraSecs, extraChanged, err := extractExtraConfigSections(sections, baseExtra)
	if err != nil {
		return nil, err
	}
	cfg.ExtraSections = extraSecs
	if hasFirewallSection(sections) {
		fw, err := parseFirewallSections(sections, extraSecs)
		if err != nil {
			return nil, err
		}
		fw.Helpers, fw.HelperTables = cfg.Helpers, cfg.HelperTables
		cfg = fw
	} else if base != nil && base.Configured {
		policySec, hasPolicy, err := policySectionFromSections(sections)
		if err != nil {
			return nil, err
		}
		if hasPolicy {
			groups := policygroup.FromSection(policySec)
			parsed, err := ParseFirewallConfigWithDatasets(base.RawData, groups, nil)
			if err != nil {
				return nil, err
			}
			identities, err := extractSourcedIdentitiesWithSections(parsed.AllSourcedGroups(), groups, extraSecs)
			if err != nil {
				return nil, err
			}
			cfg.PolicySection = policySec
			cfg.SourcedIdentities = identities
			cfg.attachLoweredSourced(parsed, nil)
		} else if extraChanged {
			if len(base.AllSourcedGroups) > 0 {
				identities, err := extractSourcedIdentitiesWithSections(base.AllSourcedGroups, cfg.policyLookup(), extraSecs)
				if err != nil {
					return nil, err
				}
				cfg.SourcedIdentities = identities
			}
		}
	}
	modules, delivered, err := conntrackSectionModules(sections)
	if err != nil {
		return nil, err
	}
	if delivered {
		tables, err := ConntrackHelperTables(modules)
		if err != nil {
			return nil, fmt.Errorf("system conntrack module: %w", err)
		}
		cfg.Helpers, cfg.HelperTables = modules, tables
	}
	return cfg, nil
}

// desiredTables is every table the engine registers, its own and the helper
// tables, as one backend verifier judges them.
func (c *firewallConfig) desiredTables() []Table {
	return append(slices.Clone(c.Tables), c.HelperTables...)
}

// registerConfigTables registers both of the engine's table owners for cfg
// and reconciles. A possible helper refusal names the helper fixes.
func registerConfigTables(cfg *firewallConfig) error {
	return registerFirewallAndHelperTables(cfg.Tables, cfg.HelperTables, cfg.Helpers)
}

func registerFirewallAndHelperTables(fwTables, helperTables []Table, helperNames []string) error {
	if err := RegisterTables("firewall", fwTables); err != nil {
		return err
	}
	if err := RegisterTables(conntrackHelperOwner, helperTables); err != nil {
		return err
	}
	if err := ApplyAll(); err != nil {
		return conntrackHelperApplyError(helperNames, err)
	}
	return nil
}

// policySectionFromSections extracts the delivered policy section map from one
// transaction's sections. It never reuses a previous transaction's lookup:
// an absent policy section (when the candidate config holds no policy block)
// returns an empty map so any @group reference fails closed with an
// unknown-group diagnostic rather than reusing stale definitions.
func policySectionFromSections(sections []sdk.ConfigSection) (map[string]any, bool, error) {
	for _, s := range sections {
		if s.Root != configRootPolicy {
			continue
		}
		if strings.TrimSpace(s.Data) == "" {
			return map[string]any{}, true, nil
		}
		var root map[string]any
		if err := json.Unmarshal([]byte(s.Data), &root); err != nil {
			return nil, true, fmt.Errorf("firewall config: decode policy: %w", err)
		}
		section := configvalue.Section(configRootPolicy, root)
		if section == nil {
			// The engine delivers {} when the last policy block was removed.
			section = map[string]any{}
		}
		return section, true, nil
	}
	return map[string]any{}, false, nil
}

// extractExtraConfigSections merges any delivered extra config roots
// registered via policygroup.RegisterExtraConfigRead onto a shallow copy of
// base, unwrapping each section with configvalue.Section. Empty or "{}"
// deliveries clear that root to an empty map so removed overrides take effect.
func extractExtraConfigSections(sections []sdk.ConfigSection, base map[string]map[string]any) (map[string]map[string]any, bool, error) {
	var out map[string]map[string]any
	if len(base) > 0 {
		out = make(map[string]map[string]any, len(base))
		maps.Copy(out, base)
	}
	extraRoots := policygroup.ExtraConfigReads()
	if len(extraRoots) == 0 {
		return out, false, nil
	}
	changed := false
	for _, root := range extraRoots {
		for _, s := range sections {
			if s.Root != root {
				continue
			}
			changed = true
			if out == nil {
				out = make(map[string]map[string]any, len(extraRoots))
			}
			if strings.TrimSpace(s.Data) == "" {
				out[root] = map[string]any{}
				break
			}
			var decoded map[string]any
			if err := json.Unmarshal([]byte(s.Data), &decoded); err != nil {
				return nil, false, fmt.Errorf("firewall config: decode %s: %w", root, err)
			}
			section := configvalue.Section(root, decoded)
			if section == nil {
				section = map[string]any{}
			}
			out[root] = section
			break
		}
	}
	return out, changed, nil
}

// parseFirewallSections extracts the firewall section from the SDK
// payload and returns a firewallConfig. When no section is present the
// returned config has an empty Tables slice and the default backend
// name -- callers distinguish via hasFirewallSection.
func parseFirewallSections(sections []sdk.ConfigSection, extraSections map[string]map[string]any) (*firewallConfig, error) {
	cfg := &firewallConfig{Backend: defaultBackendName, FlushOnShutdown: true, ExtraSections: extraSections}
	policySec, _, err := policySectionFromSections(sections)
	if err != nil {
		return nil, err
	}
	groups := policygroup.FromSection(policySec)
	for _, s := range sections {
		if s.Root != ConfigRoot {
			continue
		}
		backend, err := extractBackend(s.Data)
		if err != nil {
			return nil, err
		}
		if backend != "" {
			cfg.Backend = backend
		}
		flush, err := extractFlushOnShutdown(s.Data)
		if err != nil {
			return nil, err
		}
		cfg.FlushOnShutdown = flush
		parsed, err := ParseFirewallConfigWithDatasets(s.Data, groups, nil)
		if err != nil {
			return nil, err
		}
		identities, err := extractSourcedIdentitiesWithSections(parsed.AllSourcedGroups(), groups, extraSections)
		if err != nil {
			return nil, err
		}
		cfg.PolicySection = policySec
		cfg.SourcedIdentities = identities
		cfg.attachLoweredSourced(parsed, nil)
		cfg.RawData = s.Data
		configured, err := firewallRootPresent(s.Data)
		if err != nil {
			return nil, err
		}
		cfg.Configured = configured
		return cfg, nil
	}
	return cfg, nil
}

// extractBackend reads the `firewall/backend` leaf directly. The main
// parser (ParseFirewallConfig) ignores it because the model does not
// carry a backend field.
func extractBackend(data string) (string, error) {
	if strings.TrimSpace(data) == "" {
		return "", nil
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return "", fmt.Errorf("firewall config: unmarshal: %w", err)
	}
	fw, ok := root[ConfigRoot].(map[string]any)
	if !ok {
		return "", nil
	}
	b, _ := fw["backend"].(string)
	return b, nil
}

// extractFlushOnShutdown reads the `firewall/flush-on-shutdown` leaf. Absent or
// empty means the default (true): remove ze-owned tables on a clean shutdown.
// The value may arrive as a JSON bool or, from the CLI/YANG string encoding, as
// "true"/"false"; anything else is rejected so a typo cannot silently flip the
// fail-safe.
func extractFlushOnShutdown(data string) (bool, error) {
	if strings.TrimSpace(data) == "" {
		return true, nil
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return false, fmt.Errorf("firewall config: unmarshal: %w", err)
	}
	fw, ok := root[ConfigRoot].(map[string]any)
	if !ok {
		return true, nil
	}
	switch v := fw["flush-on-shutdown"].(type) {
	case nil:
		return true, nil
	case bool:
		return v, nil
	case string:
		switch v {
		case "true":
			return true, nil
		case "false":
			return false, nil
		}
	}
	return false, fmt.Errorf("firewall config: flush-on-shutdown: expected true or false, got %v", fw["flush-on-shutdown"])
}

// firewallRootPresent reports whether a delivered firewall section holds a
// `firewall {}` block. A deleted block arrives as an empty section, which the
// engine applies as "no firewall tables" and then no longer counts as
// configured.
func firewallRootPresent(data string) (bool, error) {
	if strings.TrimSpace(data) == "" {
		return false, nil
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return false, fmt.Errorf("firewall config: unmarshal: %w", err)
	}
	_, ok := root[ConfigRoot]
	return ok, nil
}

// hasFirewallSection reports whether the SDK delivered a firewall
// section in this payload. Lets the engine distinguish "no firewall
// configured" (legitimately idle) from "firewall section present but
// empty" (apply empty desired state so orphan ze_* tables are removed).
func hasFirewallSection(sections []sdk.ConfigSection) bool {
	for _, s := range sections {
		if s.Root == ConfigRoot {
			return true
		}
	}
	return false
}

// VerifyConfig validates firewall config, and the conntrack helper tables
// `system conntrack module` lowers to, without loading or applying a backend.
// It is the InProcessConfigVerifier, so `ze config validate` refuses what the
// commit would refuse.
func VerifyConfig(sections []sdk.ConfigSection) error {
	_, err := parseAndVerifyFirewallSections(sections, nil)
	return err
}

// parseAndVerifyFirewallSections parses one delivery onto base, the running
// config (nil for boot and offline validate), and refuses what the backend
// cannot apply exactly: the firewall tables and the helper tables are judged
// by configured-table validation and by the selected backend's verifier, so a
// backend with no conntrack helper (vpp) refuses a listed helper at verify,
// before anything is applied.
func parseAndVerifyFirewallSections(sections []sdk.ConfigSection, base *firewallConfig) (*firewallConfig, error) {
	cfg, err := parseConfigSections(sections, base)
	if err != nil {
		return nil, err
	}
	if hasFirewallSection(sections) {
		if cfg.Backend == "" {
			return nil, errFirewallNoBackendConfiguredAndNo
		}
		if _, err := ExtractGlobalOptions(cfg.RawData); err != nil {
			return nil, err
		}
	}
	if len(cfg.Tables) == 0 && len(cfg.HelperTables) == 0 {
		return cfg, nil
	}
	if cfg.Backend == "" {
		return nil, errFirewallNoBackendConfiguredAndNo
	}
	if err := validateConfiguredFirewallTables(cfg); err != nil {
		return nil, err
	}
	if err := RunVerifier(cfg.Backend, cfg.desiredTables()); err != nil {
		return nil, err
	}
	return cfg, nil
}

func validateConfiguredFirewallTables(cfg *firewallConfig) error {
	if err := refuseReservedTableNames(cfg.Tables); err != nil {
		return err
	}
	if err := validateTables(cfg.Tables, cfg.Backend == "kernel"); err != nil {
		return err
	}
	if err := ValidateTables(cfg.HelperTables); err != nil {
		return fmt.Errorf("system conntrack module: %w", err)
	}
	return nil
}

// setLogger stores the engine-provided logger for package-level use.
func setLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

const globalOptionsSource = "firewall:global-options"

// emitGlobalOptionsSysctlDefaults extracts global-options from the config
// section and emits each as a sysctl default via EventBus. The sysctl
// plugin receives these at the default layer, so explicit sysctl config
// settings always win. On reload, clears previous defaults first so
// removed global-options revert to the original OS value.
func emitGlobalOptionsSysctlDefaults(eb ze.EventBus, data string, reload bool, log *slog.Logger) {
	if eb == nil {
		return
	}
	opts, err := ExtractGlobalOptions(data)
	if err != nil {
		log.Warn("firewall: global-options extraction failed", "err", err)
		return
	}
	if reload {
		clearPayload, _ := json.Marshal(struct {
			Source string `json:"source"`
		}{Source: globalOptionsSource})
		if _, emitErr := eb.Emit(sysctlevents.Namespace, sysctlevents.EventClearSourceDefaults, string(clearPayload)); emitErr != nil {
			log.Warn("firewall: clear global-options defaults failed", "err", emitErr)
		}
	}
	type sysctlDefault struct {
		Key    string `json:"key"`
		Value  string `json:"value"`
		Source string `json:"source"`
	}
	for key, value := range opts {
		payload, _ := json.Marshal(sysctlDefault{Key: key, Value: value, Source: globalOptionsSource})
		if _, emitErr := eb.Emit(sysctlevents.Namespace, sysctlevents.EventDefault, string(payload)); emitErr != nil {
			log.Warn("firewall: emit sysctl default failed", "key", key, "err", emitErr)
		}
	}
	if len(opts) > 0 {
		log.Info("firewall: emitted global-options sysctl defaults", "keys", len(opts))
	}
}

// configureAfterFlush is configureAtStart for an engine that may follow another
// one in the same process. `request plugin restart firewall` stops the engine as
// a daemon stop does, so the flush took every owner's tables while copp, policy
// routing and the others kept running. They register nothing again on their own,
// so this start gives their tables back, also when its own config is idle or
// refused.
func configureAfterFlush(sections []sdk.ConfigSection, activeCfg *atomic.Pointer[firewallConfig], eb ze.EventBus, log *slog.Logger) error {
	readmitted := readmitFlushedTables()
	err := configureAtStart(sections, activeCfg, eb, log)
	if !readmitted {
		return err
	}
	if applyErr := ApplyAll(); applyErr != nil {
		return errors.Join(err, fmt.Errorf("firewall restart: tables of the other owners: %w", applyErr))
	}
	return err
}

// configureAtStart applies the initial firewall configuration delivered by
// OnConfigure at daemon boot and records activeCfg. A parse or validation
// refusal is returned, with its operator fix, before any table is applied:
// the firewall is an essential service that holds the boot, so ze never
// starts without it (plan/records/ruling-essential-services-hold-boot.md),
// and the refusal fails the start as it fails a commit or a reload.
func configureAtStart(sections []sdk.ConfigSection, activeCfg *atomic.Pointer[firewallConfig], eb ze.EventBus, log *slog.Logger) error {
	cfg, err := parseConfigSections(sections, nil)
	if err != nil {
		return err
	}
	if !cfg.Configured && len(cfg.HelperTables) == 0 {
		log.Debug("firewall: no configuration, plugin idle")
		activeCfg.Store(cfg)
		// No one-time legacy sweep here. This branch is reached only when
		// the plugin was started with nothing to install: an explicit
		// `bus { endpoint firewall { internal firewall; } }` block, or a `system conntrack`
		// block that lists no helper. getConfigPathPlugins
		// (internal/component/plugin/server/startup_autoload.go) starts
		// this plugin for a PRESENT config root and there is no always-load
		// phase. The owners of the legacy names run that reconcile instead,
		// at their own startup, where the state is reachable and tested
		// (legacy_tables.go).
		return nil
	}
	if cfg.Backend == "" {
		return errFirewallNoBackendConfiguredAndNo
	}

	if err := validateConfiguredFirewallTables(cfg); err != nil {
		return err
	}
	setFlushOnShutdown(cfg.FlushOnShutdown)

	// Without a `firewall {}` block the OS default backend is the one
	// ApplyAll loads on demand, as it does for copp's tables, so a
	// backend another owner already loaded is not replaced.
	if cfg.Configured {
		if err := LoadBackend(cfg.Backend); err != nil {
			return fmt.Errorf("firewall backend %q: %w", cfg.Backend, err)
		}
		log.Info("firewall backend loaded", "backend", cfg.Backend)
	}

	// Step A (OnConfigure): apply static tables and conntrack helpers now with
	// zero StateGet calls; tables referencing sourced policy address-groups stay
	// pending until Step B (OnStarted) binds the state reader.
	if err := registerFirewallAndHelperTables(cfg.StaticTables, cfg.HelperTables, cfg.Helpers); err != nil {
		return fmt.Errorf("firewall config apply: %w", err)
	}
	activeCfg.Store(cfg)
	log.Info("firewall config applied",
		"tables", len(cfg.StaticTables),
		"sourced-tables-pending", len(cfg.SourcedTables),
		"conntrack-helpers", cfg.Helpers)

	emitGlobalOptionsSysctlDefaults(eb, cfg.RawData, false, log)
	return nil
}

// runEngine is the engine-mode entry point for the firewall plugin.
// Mirrors the traffic plugin's 5-stage lifecycle: Step A applies static tables
// in OnConfigure; Step B binds the state reader in OnStarted to lower sourced
// policy address-group tables and follow dataset notices; subsequent reloads
// go through OnConfigVerify + OnConfigApply with rollback support.
func runEngine(conn net.Conn) int {
	log := loggerPtr.Load()
	log.Debug("firewall plugin starting")

	p := sdk.NewWithConn("firewall", conn)
	defer func() { _ = p.Close() }()

	eb := getEventBusRef()
	reader := newSourcedReader(log)

	// pendingCfg carries the verified config from OnConfigVerify into
	// OnConfigApply. Cleared once OnConfigApply consumes it.
	var pendingCfg *firewallConfig

	// activeCfg holds the last successfully applied config so
	// OnConfigApply can diff and OnConfigRollback can restore it.
	var activeCfg atomic.Pointer[firewallConfig]
	var activeJournal *sdk.Journal
	stageConfig := func(cfg *firewallConfig) bool {
		return deferRestoredFirewallConfig(func() {
			activeCfg.Store(cfg)
			reader.setInitialConfig(cfg)
			setFlushOnShutdown(cfg.FlushOnShutdown)
			emitGlobalOptionsSysctlDefaults(eb, cfg.RawData, true, log)
		})
	}

	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		if !restoredFirewallConfigPending() {
			if err := configureAfterFlush(sections, &activeCfg, eb, log); err != nil {
				return err
			}
			reader.setInitialConfig(activeCfg.Load())
			return nil
		}
		cfg, err := parseAndVerifyFirewallSections(sections, nil)
		if err != nil {
			return err
		}
		if stageConfig(cfg) {
			return nil
		}
		return errors.New("firewall restore ended before candidate startup staged its configuration")
	})

	p.OnStarted(func(ctx context.Context) error {
		reader.bind(p, p)
		reader.start()
		reader.reconcileInitial(ctx)
		return nil
	})

	p.OnEvent(func(event string) error {
		reader.onNotice(event)
		return nil
	})

	p.OnExecuteCommand(func(_, command string, args []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
		return handleFirewallPluginCommand(context.Background(), reader, command, args)
	})

	p.OnDoctorCheck(reader.answerDoctorCheck)
	reader.registerRestore(p, &activeCfg)

	p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		cfg, err := parseAndVerifyFirewallSections(sections, activeCfg.Load())
		if err != nil {
			return err
		}
		if reader.isBound() && len(cfg.AllSourcedGroups) > 0 {
			datasets, parsed, err := reader.verifyCandidate(context.Background(), cfg)
			if err != nil {
				return err
			}
			cfg.attachLoweredSourced(parsed, datasets)
		}
		pendingCfg = cfg
		log.Debug("firewall config verified", "backend", cfg.Backend, "tables", len(cfg.Tables),
			"sourced-tables", len(cfg.SourcedTables), "conntrack-helpers", cfg.Helpers)
		return nil
	})

	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		cfg := pendingCfg
		pendingCfg = nil
		if cfg == nil {
			log.Warn("firewall config apply: no pending config (verify not called?)")
			return nil
		}
		if stageConfig(cfg) {
			return nil
		}
		// Track the option across reloads: removing the firewall section reverts
		// FlushOnShutdown to the parsed default (true).
		setFlushOnShutdown(cfg.FlushOnShutdown)

		previousCfg := activeCfg.Load()

		desiredBackend := cfg.Backend
		if desiredBackend == "" && previousCfg != nil {
			desiredBackend = previousCfg.Backend
		}
		if desiredBackend == "" {
			desiredBackend = defaultBackendName
		}
		if desiredBackend == "" {
			return errFirewallConfigApplyNoBackendAvailable
		}

		if GetBackend() == nil || (previousCfg != nil && previousCfg.Backend != desiredBackend) {
			if err := LoadBackend(desiredBackend); err != nil {
				return fmt.Errorf("firewall backend %q: %w", desiredBackend, err)
			}
			log.Info("firewall backend loaded", "backend", desiredBackend)
		}

		// The journal restores both owners, the firewall tables and the
		// conntrack helper tables, as well as the sourced-group reader state,
		// so a failed reload or a rollback puts the exact prior ruleset back.
		var previousSnap sourcedSnapshot
		var snapRecorded bool
		j := sdk.NewJournal()
		err := j.Record(
			func() error {
				snap, applyErr := reader.applyAndInstallVerifiedConfig(context.Background(), cfg)
				if applyErr != nil {
					return fmt.Errorf("firewall reload: %w", applyErr)
				}
				previousSnap = snap
				snapRecorded = true
				return nil
			},
			func() error {
				previous := &firewallConfig{}
				if previousCfg != nil {
					previous = previousCfg
				}
				if snapRecorded {
					if rollbackErr := reader.rollbackAndRestoreSnapshot(context.Background(), previous, previousSnap); rollbackErr != nil {
						return fmt.Errorf("firewall rollback: %w", rollbackErr)
					}
				} else if rollbackErr := registerFirewallAndHelperTables(previous.Tables, previous.HelperTables, previous.Helpers); rollbackErr != nil {
					return fmt.Errorf("firewall rollback: %w", rollbackErr)
				}
				if previousCfg != nil {
					activeCfg.Store(previousCfg)
					setFlushOnShutdown(previousCfg.FlushOnShutdown)
				}
				return nil
			},
		)
		if err != nil {
			j.Rollback()
			return err
		}
		activeCfg.Store(cfg)
		activeJournal = j
		log.Info("firewall config reloaded", "tables", len(cfg.Tables), "conntrack-helpers", cfg.Helpers)

		emitGlobalOptionsSysctlDefaults(eb, cfg.RawData, true, log)
		return nil
	})

	p.OnConfigRollback(func(_ string) error {
		j := activeJournal
		activeJournal = nil
		// refuse-by-default: guards OnConfigRollback -- nil activeJournal means no apply journal was recorded to roll back
		if j == nil {
			return nil
		}
		if errs := j.Rollback(); len(errs) > 0 {
			return fmt.Errorf("firewall rollback: %d errors", len(errs))
		}
		log.Info("firewall config rolled back")
		return nil
	})

	p.OnDriftCheck(handleDriftCheck)

	// removed is set when a reload removes this plugin while the daemon keeps
	// running. The engine says so with a bye, and sends none on a daemon stop
	// (sdk.Plugin.OnBye). Run returns after the bye, so it is read once below.
	var removed bool
	p.OnBye(func(reason string) error {
		removed = reason == byeReasonRemoved
		return nil
	})

	ctx := context.Background()
	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig:      []string{ConfigRoot, configRootConntrack},
		Sends:            firewallSends(),
		Receives:         firewallReceives(),
		Commands:         firewallCommandDecls(),
		DoctorChecks:     []rpc.DoctorCheckDecl{sourcedGroupsDoctorCheckDecl()},
		ConfigOperations: transaction.FilterRestoreOperations(ConfigRoot),
		DriftSubsystems:  []string{driftSubsystemFirewall},
		VerifyBudget:     2,
		ApplyBudget:      10,
	}); err != nil {
		reader.stop()
		log.Error("firewall plugin failed", "error", err)
		return 1
	}

	// Stop the sourced-group worker before flushing or closing the backend so
	// no concurrent ApplyAll races with orderly teardown.
	reader.stop()

	// Orderly-stop table teardown. This runs when p.Run returned cleanly: the
	// daemon closed the connection, or a reload removed this plugin. A crash
	// never reaches here, so ze-owned tables persist across a crash. With
	// flush-on-shutdown=false the tables are also left in place, so ze can act
	// as a one-shot provisioner. The firewall engine owns the backend and does
	// the flush sequentially before CloseBackend, so it is the single ordered
	// actor: no race with the per-plugin withdraw paths (copp/policy-routes/
	// ddos-local) that share this in-process backend.
	if FlushOnShutdownEnabled() {
		if err := flushOnStop(removed); err != nil {
			log.Warn("firewall flush-on-shutdown failed: ze-owned nft tables may remain after the stop",
				"error", err, "fix", "nft list tables, then nft delete table <family> <ze_name>")
		} else {
			log.Info("firewall tables flushed on clean shutdown")
		}
	} else {
		log.Info("firewall flush-on-shutdown disabled: leaving tables in place")
	}

	if err := CloseBackend(); err != nil {
		log.Warn("firewall backend close failed", "error", err)
	}
	log.Info("firewall backend closed")

	return 0
}

// byeReasonRemoved is the reason the engine's bye carries when a reload removes
// the plugin while the daemon keeps running (sdk.Plugin.OnBye).
const byeReasonRemoved = "removed"

// flushOnStop removes the tables a clean stop owes. On a daemon stop the engine
// is the single ordered actor for every ze-owned table and flushes them all
// (FlushAllTables), with or without a `firewall {}` block: copp, policy routing
// and ddos-local start this plugin as their dependency when there is none, and
// copp leaves its teardown to it. removed says a reload took this plugin's last
// config root away (`system conntrack`) while the daemon lives on. Those owners
// may still hold their tables then, so it withdraws only its own two.
func flushOnStop(removed bool) error {
	if removed {
		return registerConfigTables(&firewallConfig{})
	}
	return FlushAllTables()
}
