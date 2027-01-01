package fibkernel

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/health"
	"github.com/ze-software/ze/internal/core/metrics"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/statestore"
	fibevents "github.com/ze-software/ze/internal/plugins/fib/kernel/events"
	fibyang "github.com/ze-software/ze/internal/plugins/fib/kernel/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
	"github.com/ze-software/ze/pkg/zefs"
)

// labelOwnerStateKey registers the bucketed AF_MPLS in-label -> source store
// pattern in ZeFS so fib-kernel can persist ownership across restarts.
var labelOwnerStateKey = zefs.MustRegister(zefs.KeyEntry{
	Pattern:     labelOwnerStatePrefix + "{bucket}",
	Description: "Kernel FIB AF_MPLS in-label source ownership buckets (JSON)",
})

func fibKernelSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: fibevents.Namespace + ":" + fibevents.EventExternalChange},
		{Message: mplsfibevents.Namespace + ":" + mplsfibevents.EventReplayRequest},
		{Message: sysctlevents.Namespace + ":" + sysctlevents.EventDefault},
		{Message: sysribevents.Namespace + ":" + sysribevents.EventReplayRequest},
	}
}

// configRoot is the YANG container this plugin reads.
const configRoot = "fib/kernel"

// pluginName is the name this plugin registers under, reports as the source
// of a sysctl default, and enrolls its kernel capability with.
const pluginName = "fib-kernel"

// kernelPlaneName is the data-plane name and kernel dependency name this plugin registers under.
const (
	kernelPlaneName = "kernel"
	depSysctl       = "sysctl"
)

type fibConfig struct {
	FlushOnStop bool
	SweepDelay  time.Duration
}

func parseFIBConfig(sections []sdk.ConfigSection) (fibConfig, error) {
	cfg := fibConfig{SweepDelay: sweepDelay}
	for _, sec := range sections {
		if sec.Root != configRoot || sec.Data == "" {
			continue
		}
		var delivered map[string]any
		if err := json.Unmarshal([]byte(sec.Data), &delivered); err != nil {
			return cfg, fmt.Errorf("fib/kernel: invalid config JSON: %w", err)
		}
		// An EMPTY object is the root being REMOVED, not a malformed section.
		// Every producer spells a deleted root that way
		// (buildPluginConfigSectionsTransition and marshalOperationRoot in
		// internal/component/config, reload.go in the plugin server), so
		// refusing it would stop an operator deleting a `fib { kernel { } }`
		// block they can commit today. The defaults stand, which is what the
		// removal asks for.
		if len(delivered) == 0 {
			continue
		}
		// The section arrives wrapped in its full root path, so configRoot
		// "fib/kernel" delivers {"fib":{"kernel":{...}}}. Indexing the outer
		// map by leaf name found nothing and kept every default, which is why
		// neither setting had ever reached a running daemon.
		tree := configvalue.Section(configRoot, delivered)
		if tree == nil {
			return cfg, fmt.Errorf("fib/kernel: config section carries no %q object", configRoot)
		}
		// The delivered map carries every leaf as the string the operator
		// wrote: Tree.values is a map[string]string and toMap copies it
		// through unchanged (internal/component/config/tree.go). A .(bool) or
		// .(float64) assertion here never succeeds, so both settings were
		// silently discarded and the defaults stood whatever the config said.
		//
		// An ABSENT leaf and an UNREADABLE one are separated here rather than
		// inside the reader: both make configvalue answer false, and keeping
		// the default for the second is the same silence this replaced. The
		// map lookup says which, so a malformed value is refused and named.
		if raw, present := tree["flush-on-stop"]; present {
			v, ok := configvalue.Bool(raw)
			if !ok {
				return cfg, fmt.Errorf("fib/kernel: flush-on-stop is %q, want true or false", raw)
			}
			cfg.FlushOnStop = v
		}
		// 0 is a value, not an absence. ze-fib-conf.yang declares sweep-delay
		// as a uint16 with no range, so `sweep-delay 0` commits, and it asks
		// for the sweep to run at once rather than after a reconvergence
		// window. Guarding on v > 0 would keep the 30-second default over it,
		// which is the operator's setting discarded in silence.
		if raw, present := tree["sweep-delay"]; present {
			v, ok := configvalue.Int(raw)
			if !ok || v < 0 {
				return cfg, fmt.Errorf("fib/kernel: sweep-delay is %q, want a whole number of seconds", raw)
			}
			cfg.SweepDelay = time.Duration(v) * time.Second
		}
	}
	return cfg, nil
}

// preservesForwardingState answers whether the routes this plugin installs are
// still in the kernel after ze stops. RFC 4724's Forwarding State bit reports that
// to a peer, unless another writer that runs loses the same family
// (registry.PreservedFamilies,
// internal/component/plugin/registry/forwarding_held.go).
//
// It is asked only when this plugin runs, so one setting decides:
// flush-on-stop must be off, because the plugin removes every route it installed
// as it stops when that leaf is true (f.run, fibkernel.go). With no
// `fib { kernel { } }` block the engine loaded the plugin itself, for a route
// producer, and it runs on its defaults. The default keeps the routes, and
// ze-fib-conf.yang says so: "The default false keeps those routes in the
// kernel after shutdown, which supports graceful restart."
//
// What happens on the way back up is the other half, and it is why the
// default is the honest answer rather than an optimistic one: startupSweep
// (fibkernel.go) marks the surviving ze routes rather than deleting them, and
// sweepInstance removes only the ones sysrib does not refresh inside the sweep
// window. So the forwarding state is continuous across the restart. Which
// routes did survive is the separate question heldForwardingState answers
// (forwarding_held.go).
//
// A malformed leaf answers false. parseFIBConfig REFUSES such a section, so
// the daemon never reaches a state where this prediction matters, and false
// is the answer that claims nothing.
func preservesForwardingState(tree map[string]any) bool {
	raw, present := configvalue.Section(configRoot, tree)["flush-on-stop"]
	if !present {
		return true
	}
	flush, ok := configvalue.Bool(raw)
	if !ok {
		return false
	}
	return !flush
}

// preservedFamilies are the families whose routes stay in the kernel over a
// restart of ze and that heldForwardingState can answer for. It lists a route by
// table and prefix, which names a unicast route alone. FlowSpec is programmed by
// another plugin, which drops its rules at every start, and ze programs no
// forwarding state for a VPN or EVPN route.
var preservedFamilies = []family.Family{family.IPv4Unicast, family.IPv6Unicast}

func init() {
	// This plugin raises the fib-* warning codes (fibkernel.go); the FIB
	// programming layer owns its health row.
	health.Register("fib", report.HealthProbeDegraded(
		"fib-sync-failure", "fib-orphan", "fib-programming-lag"))

	// The backup warning (backup_report.go) is a state this plugin raises on
	// the report bus. It is described first, because RegisterEventCode refuses
	// a code `ze show diagnostic` cannot describe. It stays out of the health
	// row: the routes it counts forward on their primary path.
	if err := diagnostic.Register(fibBackupDiagnosticCode); err != nil {
		panic("BUG: register fib-kernel backup diagnostic code: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: reportCodeFIBBackupNotProgrammed}); err != nil {
		panic("BUG: register fib-kernel backup event code: " + err.Error())
	}

	// The warning about SRv6 routes in the table of a network instance
	// (srv6_instance.go) is registered the same way. It stays out of the health
	// row, where fib-sync-failure already counts the same routes.
	if err := diagnostic.Register(srv6InstanceDiagnosticCode); err != nil {
		panic("BUG: register fib-kernel SRv6 instance diagnostic code: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorSRv6InstanceRoute}); err != nil {
		panic("BUG: register fib-kernel SRv6 instance event code: " + err.Error())
	}

	// The stop-flush error (fibkernel.go, reportFlushLocked) is registered the
	// same way. It stays out of the health row: run raises it only after its
	// context ended, as the writer stops, and nothing clears it, so in a row
	// it would hold the box degraded after a later start whose stale sweep
	// removed the routes it counted.
	if err := diagnostic.Register(fibFlushDiagnosticCode); err != nil {
		panic("BUG: register fib-kernel flush diagnostic code: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: reportCodeFIBFlushIncomplete}); err != nil {
		panic("BUG: register fib-kernel flush event code: " + err.Error())
	}

	// The startup-sweep error (fibkernel.go, sweepInstance and sweepShared) is
	// registered the same way. It stays out of the health row for the same
	// reason: each sweep runs once per start and nothing clears what it raised.
	if err := diagnostic.Register(fibSweepDiagnosticCode); err != nil {
		panic("BUG: register fib-kernel sweep diagnostic code: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: reportCodeFIBSweepIncomplete}); err != nil {
		panic("BUG: register fib-kernel sweep event code: " + err.Error())
	}

	// The sync-failure code (fibkernel.go, pending_retry.go) degrades the fib
	// health row above while active and clears once the prefix installs or
	// withdraws cleanly.
	if err := diagnostic.Register(fibSyncFailureDiagnosticCode); err != nil {
		panic("BUG: register fib-kernel sync-failure diagnostic code: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: reportCodeFIBSyncFailure}); err != nil {
		panic("BUG: register fib-kernel sync-failure event code: " + err.Error())
	}

	// The orphan warning (fibkernel.go, sweepInstance) counts what each startup
	// sweep removed.
	if err := diagnostic.Register(fibOrphanDiagnosticCode); err != nil {
		panic("BUG: register fib-kernel orphan diagnostic code: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: reportCodeFIBOrphan}); err != nil {
		panic("BUG: register fib-kernel orphan event code: " + err.Error())
	}

	// The label-owner persistence warning (mplsowner.go) stays active while
	// unsaved buckets await retry on the next batch or at stop.
	if err := diagnostic.Register(fibLabelOwnerUnsavedDiagnosticCode); err != nil {
		panic("BUG: register fib-kernel label-owner-unsaved diagnostic code: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: reportCodeFIBLabelOwnerUnsaved}); err != nil {
		panic("BUG: register fib-kernel label-owner-unsaved event code: " + err.Error())
	}

	statestore.RegisterPluginKeys(pluginName, labelOwnerStateKey)

	_ = events.RegisterNamespace(fibevents.Namespace, fibevents.EventExternalChange)

	reg := registry.Registration{
		Name:         pluginName,
		Description:  "FIB kernel: programs OS routes from system RIB via netlink/route socket",
		Features:     "yang",
		YANG:         fibyang.ZeFibConf,
		ConfigRoots:  []string{configRoot},
		Dependencies: []string{"rib", depSysctl},
		// StartAfter, never a load: the stale sweep listens for bgp-rib's
		// selection-deferred and selection-complete so it keeps preserved routes
		// until BGP has selected (waitAndSweepStale). With no BGP process neither
		// event arrives and the configured sweep delay alone runs the sweep.
		//
		// The sweep keeps one deadline for each network instance, so it reads the
		// configured instances as it starts, and network-instance publishes them
		// in its own configure. That plugin can itself start after bgp-rib, so the
		// edge to bgp-rib alone does not order it before this one.
		StartAfter: []string{"bgp-rib", "network-instance"},
		// This plugin is the writer for the kernel data plane, the name
		// `interface { backend }` gives the Linux kernel. A route producer
		// that declares NeedsDataPlane is answered with this plugin when the
		// operator wrote no `fib { ... }` block of their own.
		//
		// HostSideDataPlane marks that this declaration acts on the Linux host
		// itself, beside the selected data plane: on a VPP deployment, fib-kernel
		// programs the Linux route table for the router's own traffic when paired
		// with fib-vpp (fib-kernel alone under VPP is refused by the verdict).
		ProgramsFIB:              true,
		DataPlane:                kernelPlaneName,
		HostSideDataPlane:        true,
		PreservesForwardingState: preservesForwardingState,
		ForwardingStateFamilies:  preservedFamilies,
		HoldsForwardingState:     heldForwardingState,
		InProcessConfigVerifier:  verifyFIBConfig,
		Sends:                    fibKernelSends(),
		RunEngine:                runFIBKernelPlugin,
		// A next hop that names an interface is resolved through the backend
		// the interface plugin loads in the daemon (iface.GetBackend), and a
		// label source learns that its entry is installed through a Go callback
		// (mplsfib.EntryBatch.Acknowledge). A forked process holds neither.
		RunsInProcessOnly: true,
		Commands:          commandDecls(),
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		ConfigureMetrics: func(reg metrics.Registry) {
			SetMetricsRegistry(reg)
		},
		ConfigureEventBus: func(eb ze.EventBus) {
			setEventBus(eb)
		},
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: fib-kernel: registration failed: " + err.Error())
	}
	// The command is declared in YANG, so the dispatcher judges the words typed
	// after it against its node (cmd_show.go).
	plugindispatch.RegisterRPCs(showKernelRPC())
	// The daemon serves this plugin's commands through builtin proxies whether
	// or not the plugin has run, so their answer shapes are declared here too,
	// from the same commandDecls() Stage 1 sends: the Stage 1 restatement is
	// equal and changes nothing, and the plugin stopping leaves them in place.
	if err := command.RegisterDeclaredShapes(commandDecls()); err != nil {
		panic("BUG: fib-kernel: answer shapes: " + err.Error())
	}
}

func verifyFIBConfig(sections []sdk.ConfigSection) error {
	_, err := parseFIBConfig(sections)
	return err
}

// newFIBBackend constructs the platform routeBackend for runFIBKernelPlugin.
// Tests override this seam to verify Stage 1 inertness without opening a
// kernel netlink handle.
var newFIBBackend = newBackend

// runFIBKernelPlugin is the engine-mode entry point.
//
// The plugin MUST run in the daemon, for the two reasons the registration
// gives. Config validation, the process start and `ze plugin fib-kernel` all
// refuse a separate process from RunsInProcessOnly, so this guard answers only
// a caller that runs the engine over a plain connection itself. It refuses
// before Stage 1, so such a process opens no route backend.
func runFIBKernelPlugin(conn net.Conn) int {
	return runFIBKernelPluginObserved(conn, nil)
}

func runFIBKernelPluginObserved(conn net.Conn, onStart func(*fibKernel)) int {
	logger().Debug("fib-kernel plugin starting (RPC)")

	p := sdk.NewWithConn(pluginName, conn)
	defer func() { _ = p.Close() }()

	if !p.IsInternal() {
		logger().Error("plugin 'fib-kernel' cannot run as a process of its own, so it programs no route",
			"code", diagnostic.CodeDoctorPluginExternalUnsupported,
			"reason", "it uses state that only the ze daemon holds: ze's interface names, and the callback that tells a label source its entry is installed",
			"fix", "bus { endpoint "+pluginName+" { internal "+pluginName+"; } }")
		return 1
	}

	var (
		backendMu   sync.Mutex
		initialized atomic.Bool
		backend     routeBackend
		fibPtr      atomic.Pointer[fibKernel]
	)
	defer func() {
		if !initialized.Load() {
			return
		}
		backendMu.Lock()
		b := backend
		backend = nil
		backendMu.Unlock()
		if b != nil {
			if err := b.close(); err != nil {
				logger().Warn("fib-kernel: backend close failed", "error", err)
			}
		}
	}()

	stateCtx, stateCancel := context.WithCancel(context.Background())
	defer stateCancel()

	ctx, cancel := sdk.SignalContext()
	var workers sync.WaitGroup
	// Cancel and join both workers before stateCancel and the deferred backend close.
	defer func() {
		cancel()
		workers.Wait()
	}()

	var activeJournal *sdk.Journal
	var pendingCfg fibConfig
	var runningCfg fibConfig
	var retireMu sync.Mutex
	retiredByTx := make(map[string][]uint32)

	p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		cfg, err := parseFIBConfig(sections)
		if err != nil {
			return err
		}
		pendingCfg = cfg
		return nil
	})

	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		cfg, err := parseFIBConfig(sections)
		if err != nil {
			return err
		}
		pendingCfg = cfg
		return nil
	})

	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		prev := runningCfg
		next := pendingCfg
		j := sdk.NewJournal()
		if err := j.Record(func() error {
			runningCfg = next
			if f := fibPtr.Load(); f != nil {
				f.setConfig(next)
			}
			return nil
		}, func() error {
			runningCfg = prev
			if f := fibPtr.Load(); f != nil {
				f.setConfig(prev)
			}
			return nil
		}); err != nil {
			return err
		}
		activeJournal = j
		logger().Info("fib-kernel config applied via transaction",
			"flush-on-stop", next.FlushOnStop, "sweep-delay", next.SweepDelay)
		return nil
	})

	p.OnConfigCommitted(func(txID string) error {
		activeJournal = nil
		retireMu.Lock()
		delete(retiredByTx, txID)
		retireMu.Unlock()
		return nil
	})

	p.OnConfigOperationApply(func(input sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) {
		if input.Operation.Type != rpc.OperationSectionRetire {
			return nil, fmt.Errorf("fib-kernel: unexpected config operation %q", input.Operation.Type)
		}
		tables, err := retiredKernelTableIDs(input.Operation.Params.Config)
		if err != nil {
			return nil, fmt.Errorf("fib-kernel: decode section-retire payload: %w", err)
		}
		if len(tables) > 0 {
			retireMu.Lock()
			retiredByTx[input.TransactionID] = tables
			retireMu.Unlock()
			if f := fibPtr.Load(); f != nil {
				f.retireTables(tables)
			}
		}
		return &sdk.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
	})

	p.OnConfigOperationRollback(func(input sdk.ConfigOperationRollbackInput) error {
		if !slices.ContainsFunc(input.Operations, func(op rpc.ConfigOperation) bool {
			return op.Type == rpc.OperationSectionRetire
		}) {
			return nil
		}
		retireMu.Lock()
		tables := retiredByTx[input.TransactionID]
		delete(retiredByTx, input.TransactionID)
		retireMu.Unlock()
		if len(tables) > 0 {
			if eb := getEventBus(); eb != nil {
				if _, err := sysribevents.ReplayRequest.Emit(eb, &replay.Request{ReplayID: replay.Broadcast}); err != nil {
					logger().Warn("fib-kernel: section-retire rollback replay-request emit failed",
						"code", reportCodeFIBSyncFailure, "error", err)
				}
			}
		}
		return nil
	})

	p.OnConfigRollback(func(_ string) error {
		j := activeJournal
		activeJournal = nil
		// refuse-by-default: guards runFIBKernelPlugin -- OnConfigRollback when no apply opened a journal has nothing applied to undo
		if j == nil {
			return nil
		}
		if errs := j.Rollback(); len(errs) > 0 {
			return fmt.Errorf("fib-kernel rollback: %d errors", len(errs))
		}
		logger().Info("fib-kernel config rolled back")
		return nil
	})

	p.OnStarted(func(ctx context.Context) error {
		cfg := pendingCfg
		runningCfg = cfg

		backendMu.Lock()
		if backend == nil {
			backend = newFIBBackend()
			fibPtr.Store(newFIBKernel(backend))
			initialized.Store(true)
		}
		backendMu.Unlock()

		f := fibPtr.Load()
		f.setConfig(cfg)
		if onStart != nil {
			onStart(f)
		}
		f.setLabelOwnerStore(p.StateKeys(stateCtx))

		emitForwardingDefaults()

		stale := f.startupSweep()

		ready := make(chan error, 1)
		workers.Go(func() { f.run(ctx, cfg.FlushOnStop, ready) })
		// Dependencies may emit immediately after OnStarted returns. We MUST
		// wait until both native forwarding subscriptions can acknowledge them.
		if err := <-ready; err != nil {
			return err
		}

		if len(stale) > 0 || f.hasStaleMPLS() {
			delay := cfg.SweepDelay
			sweepReady := make(chan struct{})
			workers.Go(func() {
				f.waitAndSweepStale(ctx, stale, delay, sweepReady)
			})
			<-sweepReady
		}

		return nil
	})

	p.OnExecuteCommand(func(_, command string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
		if command == cmdShowKernel {
			f := fibPtr.Load()
			if f == nil {
				return "done", []any{}, nil
			}
			data := f.showInstalled()
			return "done", data, nil
		}
		return "error", "", opererr.New(
			"unknown command: "+command,
			"fib-kernel only handles "+cmdShowKernel,
			"run "+cmdShowKernel,
		)
	})

	// Beside the other callbacks, because a full table takes longer to list than the
	// one second a commit has. Run waits for it, so the backend is still open.
	p.OnConcurrentDriftCheck(func(ctx context.Context, _ string) (rpc.DriftCheckOutput, error) {
		f := fibPtr.Load()
		if f == nil {
			return rpc.DriftCheckOutput{
				Subsystem: pluginName,
				Status:    string(drift.StatusUnavailable),
				Checked:   0,
				Findings:  []rpc.DriftFinding{},
			}, nil
		}
		return f.checkDriftWhile(ctx), nil
	})

	err := p.Run(ctx, &sdk.Registration{
		WantsConfig:     []string{configRoot},
		VerifyBudget:    1,
		ApplyBudget:     1,
		Commands:        commandDecls(),
		Sends:           fibKernelSends(),
		DriftSubsystems: []string{pluginName},
		ConfigOperations: []rpc.ConfigOperationDecl{{
			Root:       configRoot,
			Decompose:  false,
			Operations: []rpc.ConfigOperationType{rpc.OperationSectionRetire},
		}},
	})
	if err != nil {
		logger().Error("fib-kernel plugin failed", "error", err)
		return 1
	}

	return 0
}

func retiredKernelTableIDs(raw json.RawMessage) ([]uint32, error) {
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

// commandDecls names the commands this plugin serves and states what each
// answer holds (pkg/plugin/rpc/types.go, CommandDecl).
//
// It has two readers and MUST stay one function. init() puts it on the
// registry.Registration, which anything linking the composition root reads
// without starting an engine, and the runner sends it in the Stage 1
// registration message, which a running daemon reads.
func commandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{
		{
			Name:          cmdShowKernel,
			Shape:         rpc.AnswerTypeTable,
			Columns:       []string{"prefix", keyTableID, "next-hop"},
			AddressFields: []string{"prefix", "next-hop"},
		},
	}
}
