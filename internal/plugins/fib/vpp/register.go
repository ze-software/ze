package fibvpp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"
	"sync/atomic"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/config/segmentrouting"
	"github.com/ze-software/ze/internal/component/iface"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/statestore"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
	fibvppyang "github.com/ze-software/ze/internal/plugins/fib/vpp/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
	"github.com/ze-software/ze/pkg/zefs"
)

// configRoot is the YANG container this plugin reads. The plugin registers as
// "fib-vpp"; the config path is "fib/vpp".
const configRoot = "fib/vpp"

var srv6OwnershipKey = zefs.MustRegister(zefs.KeyEntry{
	Pattern:     srv6StatePrefix + "{kind}/{identity}",
	Description: "VPP SRv6 policy, steering and ordinary fallback ownership (JSON)",
})

func fibVPPSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: mplsfib.Namespace + ":" + mplsfib.EventReplayRequest},
		{Message: sysribevents.Namespace + ":" + sysribevents.EventReplayRequest},
	}
}

func init() {
	statestore.RegisterPluginKeys("fib-vpp", srv6OwnershipKey)
	reg := registry.Registration{
		Name:         "fib-vpp",
		Description:  "FIB VPP: programs VPP FIB entries from system RIB via GoVPP binary API",
		Features:     "yang",
		ConfigRoots:  []string{configRoot},
		ConfigReads:  []string{segmentrouting.SRv6SectionPath},
		Dependencies: []string{"rib", "vpp"},
		// StartAfter, never a load. The stale sweep listens for bgp-rib's
		// selection-deferred and selection-complete, and reads the configured
		// network instances as it starts, as fib-kernel's does (newSweepSchedule).
		StartAfter: []string{"bgp-rib", "network-instance"},
		// This plugin is the writer for the vpp data plane, the name
		// `interface { backend }` gives VPP. A route producer that declares
		// NeedsDataPlane is answered with this plugin on a VPP deployment,
		// which is why such a deployment needs no `fib { vpp { } }` block to
		// have its static routes programmed.
		ProgramsFIB: true,
		DataPlane:   "vpp",
		// The families this plugin programs. It has no PreservesForwardingState: a
		// VPP in its systemd unit keeps its routes while ze restarts, but nothing
		// checks at the start which ones it kept. The drift check (drift.go) runs
		// later. So where this plugin runs no neighbor is told that they were kept,
		// also when another writer beside it keeps its own routes.
		ForwardingStateFamilies: []family.Family{family.IPv4Unicast, family.IPv6Unicast},
		YANG:                    fibvppyang.ZeFibVPPConf,
		Sends:                   fibVPPSends(),
		RunEngine:               runFibVPPPlugin,
		// The plugin reaches VPP through the connector the vpp component holds
		// in the daemon (vppcomp.GetActiveConnector). A forked process holds
		// none, so it would program no route.
		RunsInProcessOnly: true,
		// `ze config validate` runs no plugin, so the refusals of a start are
		// judged in this process.
		InProcessConfigVerifier: verifyFibVPPConfig,
		Commands:                commandDecls(),
		ConfigureEngineLogger: func(loggerName string) {
			setFibVPPLogger(slogutil.Logger(loggerName))
		},
		ConfigureMetrics: func(reg metrics.Registry) {
			SetMetricsRegistry(reg)
		},
		ConfigureEventBus: func(eb ze.EventBus) {
			setFibVPPEventBus(eb)
		},
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: fib-vpp: registration failed: " + err.Error())
	}
	if err := vppcomp.RegisterRecoveryCondition("fib-vpp", checkFibVPPRecovery); err != nil {
		panic("BUG: fib-vpp: recovery condition registration failed: " + err.Error())
	}
	// The command is declared in YANG, so the dispatcher judges the words typed
	// after it against its node (cmd_show.go).
	plugindispatch.RegisterRPCs(showVPPRPC())
}

type fibVPPRecoveryState struct {
	mu      *sync.Mutex
	fib     **fibVPP
	stopped *bool
}

var activeFibVPPRecovery atomic.Pointer[fibVPPRecoveryState]

func checkFibVPPRecovery(_ context.Context) (bool, string) {
	state := activeFibVPPRecovery.Load()
	if state == nil {
		return false, ""
	}
	state.mu.Lock()
	if *state.stopped {
		state.mu.Unlock()
		return false, ""
	}
	f := *state.fib
	state.mu.Unlock()
	if f == nil {
		return true, "fib-vpp writer not open"
	}
	return f.recoveryPending()
}

// writerOpener opens a writer that programs table through connector.
// openFibVPPWriter is the one the plugin runs with.
type writerOpener func(connector *vppcomp.Connector, table uint32, store srv6StateStore, locators *atomic.Pointer[srv6LocatorConfig]) (*fibVPP, error)

type adoptedWriterOpener func(connector *vppcomp.Connector, table uint32, store srv6StateStore, locators *atomic.Pointer[srv6LocatorConfig], marks *adoptedMarks) (*fibVPP, error)

func runFibVPPPlugin(conn net.Conn) int {
	return runFibVPPWithOpeners(conn, openFibVPPWriter, openFibVPPWriterAdopted, nil)
}

// runFibVPPWithOpener runs the plugin on conn and opens each writer, at start
// and each time VPP connects, through openWriter. Tests pass their own opener
// to read the table a restart asks for without a VPP.
func runFibVPPWithOpener(conn net.Conn, openWriter writerOpener) int {
	return runFibVPPWithOpenerAndObserver(conn, openWriter, nil)
}

func runFibVPPWithOpenerAndObserver(conn net.Conn, openWriter writerOpener, onRuntime func(*fibVPPRuntimeObserver)) int {
	return runFibVPPWithOpeners(conn, openWriter, nil, onRuntime)
}

type fibVPPRuntimeObserver struct {
	tableID    *atomic.Uint32
	batchCfg   *atomicBatchConfig
	locatorCfg *atomic.Pointer[srv6LocatorConfig]
}

func (o *fibVPPRuntimeObserver) snapshot() (tableID uint32, batch batchConfig, loc *srv6LocatorConfig) {
	return o.tableID.Load(), o.batchCfg.load(), o.locatorCfg.Load()
}

func runFibVPPWithOpeners(conn net.Conn, openWriter writerOpener, openAdopted adoptedWriterOpener, onRuntime func(*fibVPPRuntimeObserver)) int {
	lg := logger()
	lg.Debug("fib-vpp plugin starting")

	p := sdk.NewWithConn("fib-vpp", conn)
	defer func() { _ = p.Close() }()

	// The event bus delivers Connected and Reconnected on its own goroutines,
	// and the "show fib vpp" handler answers on another, so the state a
	// reconnect rewrites is guarded. Safe for concurrent use.
	var fibMu sync.Mutex
	// tableID, batchCfg, and locatorCfg are stored atomically outside fibMu
	// because restart holds fibMu while VPP answers: a commit that waited for
	// fibMu would pass the one-second apply budget and be rolled back. tableID
	// takes effect on the next writer; batchCfg and locatorCfg apply live
	// without restarting VPP.
	var tableID atomic.Uint32
	batchCfg := newAtomicBatchConfig(defaultBatchConfig())
	var locatorCfg atomic.Pointer[srv6LocatorConfig]
	locatorCfg.Store(&srv6LocatorConfig{})
	if onRuntime != nil {
		onRuntime(&fibVPPRuntimeObserver{
			tableID:    &tableID,
			batchCfg:   batchCfg,
			locatorCfg: &locatorCfg,
		})
	}
	var activeBatcher atomic.Pointer[routeBatcher]
	var fibPtr atomic.Pointer[fibVPP]
	var fib *fibVPP
	var unreachable error // why fib is nil after OnStarted; nil before it
	var runCancel context.CancelFunc
	var stopped bool
	var retireMu sync.Mutex
	retiredByTx := make(map[string][]uint32)

	recState := &fibVPPRecoveryState{mu: &fibMu, fib: &fib, stopped: &stopped}

	var vppUnsub func() // VPP reconnect subscription cleanup
	var restoredFollower *iface.RestoreFollower
	var bestChangeUnsub func()
	var labelEntryUnsub func()
	defer func() {
		activeFibVPPRecovery.CompareAndSwap(recState, nil)
		fibMu.Lock()
		stopped = true
		activeBatcher.Store(nil)
		fibPtr.Store(nil)
		if fib != nil {
			fib.mu.Lock()
			fib.retired = true
			fib.mu.Unlock()
		}
		if runCancel != nil {
			runCancel()
		}
		vppU := vppUnsub
		rf := restoredFollower
		bestU := bestChangeUnsub
		labelU := labelEntryUnsub
		vppUnsub = nil
		restoredFollower = nil
		bestChangeUnsub = nil
		labelEntryUnsub = nil
		fibMu.Unlock()
		if vppU != nil {
			vppU()
		}
		if rf != nil {
			rf.Stop()
			rf.Wait()
		}
		if bestU != nil {
			bestU()
		}
		if labelU != nil {
			labelU()
		}
	}()

	newFibVPPConfigTx(func(cfg fibVPPConfig) {
		tableID.Store(cfg.tableID)
		batchCfg.store(batchConfig{size: cfg.batchSize, intervalMs: cfg.batchIntervalMs})
		locatorCfg.Store(&srv6LocatorConfig{
			locators: cfg.srv6Locators,
			selector: cfg.srv6Locator,
		})
		if b := activeBatcher.Load(); b != nil {
			b.notifyConfig()
		}
		lg.Info("fib-vpp: config applied", "table-id", cfg.tableID,
			"batch-size", cfg.batchSize, "batch-interval-ms", cfg.batchIntervalMs,
			"srv6-locators", cfg.srv6Locators.Len(), "srv6-locator", cfg.srv6Locator)
	}).Register(p)

	p.OnConfigCommitted(func(txID string) error {
		retireMu.Lock()
		delete(retiredByTx, txID)
		retireMu.Unlock()
		return nil
	})

	p.OnConfigOperationApply(func(input sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) {
		if input.Operation.Type != rpc.OperationSectionRetire {
			return nil, fmt.Errorf("fib-vpp: unexpected config operation %q", input.Operation.Type)
		}
		tables, err := retiredVPPTableIDs(input.Operation.Params.Config)
		if err != nil {
			return nil, fmt.Errorf("fib-vpp: decode section-retire payload: %w", err)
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
					lg.Warn("fib-vpp: section-retire rollback replay-request emit failed",
						"code", codeRouteFailed, "error", err)
				}
			}
		}
		return nil
	})

	p.OnStarted(func(ctx context.Context) error {
		activeFibVPPRecovery.Store(recState)
		// The plugin-lifetime subscription MUST precede restore and survive
		// replacement. Its callback shares fibMu so an event arriving during
		// restore reaches the replacement, never a retired writer.
		restartWithMode := func(adopted bool) {
			fibMu.Lock()
			defer fibMu.Unlock()
			if stopped {
				return
			}
			if bestChangeUnsub == nil {
				if eb := getEventBus(); eb != nil {
					bestChangeUnsub = subscribeFibVPP(eb, &fibMu, &fib)
				}
			}
			if labelEntryUnsub == nil {
				if eb := getEventBus(); eb != nil {
					labelEntryUnsub = subscribeFibVPPLabels(eb, &fibMu, &fib, func() error { return unreachable })
				}
			}

			var marks *adoptedMarks
			if adopted && fib != nil {
				snap := fib.snapshotAdoptedMarks()
				marks = &snap
			}

			activeBatcher.Store(nil)
			fibPtr.Store(nil)
			if fib != nil {
				fib.mu.Lock()
				fib.retired = true
				if err := fib.backend.close(); err != nil {
					lg.Error("fib-vpp: retire backend failed", "code", codeRouteFailed, "error", err)
				}
				fib.mu.Unlock()
			}
			if runCancel != nil {
				runCancel()
			}
			var next *fibVPP
			var err error
			if marks != nil && openAdopted != nil {
				next, err = openAdopted(vppcomp.GetActiveConnector(), tableID.Load(), p.StateKeys(ctx), &locatorCfg, marks)
			} else {
				next, err = openWriter(vppcomp.GetActiveConnector(), tableID.Load(), p.StateKeys(ctx), &locatorCfg)
				if err == nil && marks != nil {
					next.adoptedMark = marks
					if next.routes != nil {
						next.routes.markStaleKeys(marks.ipKeys)
					}
				}
			}
			if err != nil {
				// No writer until VPP answers: the Connected and Reconnected
				// events call restart again, and its replay then installs
				// every route. A best-change arriving meanwhile reaches no
				// writer, and `show fib vpp` answers the cause.
				fib = nil
				fibPtr.Store(nil)
				runCancel = nil
				unreachable = err
				lg.Error("fib-vpp: no route is programmed into VPP", "code", codeRouteFailed, "error", err)
				return
			}
			b := newRouteBatcher(batchCfg)
			next.batcher = b
			activeBatcher.Store(b)
			unreachable = nil
			var runCtx context.Context
			runCtx, runCancel = context.WithCancel(ctx)
			fib = next
			fibPtr.Store(next)
			go next.run(runCtx, false)
		}

		eb := getEventBus()
		if eb != nil {
			const (
				wakeNone    int32 = 0
				wakeRestart int32 = 1
				wakeAdopted int32 = 2
			)
			var pendingWake atomic.Int32
			onRestartEvent := events.AsString(func(event string) {
				pendingWake.Store(wakeRestart)
				lg.Info("fib-vpp: VPP ready, scheduling backend restart", "event", event)
			})
			onAdoptedEvent := events.AsString(func(_ string) {
				pendingWake.CompareAndSwap(wakeNone, wakeAdopted)
				lg.Info("fib-vpp: VPP adopted, scheduling dump-less background replay")
			})
			// Subscribe wake-mode handlers before FollowDataplaneRestored so the
			// mode is recorded before the follower notifies its worker.
			unsub1 := eb.Subscribe(vppevents.Namespace, vppevents.EventConnected, onRestartEvent)
			unsub2 := eb.Subscribe(vppevents.Namespace, vppevents.EventReconnected, onRestartEvent)
			unsub3 := eb.Subscribe(vppevents.Namespace, vppevents.EventAdopted, onAdoptedEvent)
			unsub4 := subscribeFibVPPWriterStopped(eb, &fibMu, &fib)
			rf := iface.FollowDataplaneRestored(eb, func() {
				mode := pendingWake.Swap(wakeNone)
				restartWithMode(mode == wakeAdopted)
			})
			combined := func() { unsub1(); unsub2(); unsub3(); unsub4() }
			fibMu.Lock()
			if stopped {
				fibMu.Unlock()
				rf.Stop()
				rf.Wait()
				combined()
			} else {
				vppUnsub = combined
				restoredFollower = rf
				fibMu.Unlock()
			}
		}

		restartWithMode(false)
		return nil
	})

	p.OnExecuteCommand(func(_, command string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
		if command == cmdShowVPP {
			fibMu.Lock()
			f, cause := fib, unreachable
			fibMu.Unlock()
			installed, err := answerShowFibVPP(f, cause)
			if err != nil {
				return "error", "", err
			}
			return "done", installed, nil
		}
		return "error", "", unknownCommand(command)
	})

	p.OnDoctorCheck(func(name string) ([]rpc.DoctorCheckDiagnostic, error) {
		fibMu.Lock()
		f, cause := fib, unreachable
		fibMu.Unlock()
		if name == tableIDCheckName {
			return tableIDDoctorFindings(f, tableID.Load()), nil
		}
		return answerDoctorCheck(name, f, cause)
	})

	// Beside the other callbacks, because VPP takes longer to list a full table than
	// the one second a commit has.
	p.OnConcurrentDriftCheck(func(ctx context.Context, _ string) (rpc.DriftCheckOutput, error) {
		fibMu.Lock()
		f, cause := fib, unreachable
		fibMu.Unlock()
		return answerDriftCheckWhile(ctx, f, cause), nil
	})

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	err := p.Run(ctx, engineRegistration())
	if err != nil {
		lg.Error("fib-vpp plugin failed", "error", err, "code", diagnostic.CodeDoctorPluginStopped)
		return 1
	}

	return 0
}

// engineRegistration is the Stage 1 registration the runner sends: the config
// it wants, the commands it serves, and the runtime doctor checks and the drift
// check it answers.
func engineRegistration() *sdk.Registration {
	return &sdk.Registration{
		WantsConfig:  []string{configRoot},
		VerifyBudget: 1,
		ApplyBudget:  1,
		Commands:     commandDecls(),
		Sends:        fibVPPSends(),
		ConfigOperations: []rpc.ConfigOperationDecl{{
			Root:       configRoot,
			Decompose:  false,
			Operations: []rpc.ConfigOperationType{rpc.OperationSectionRetire},
		}},
		DoctorChecks: []rpc.DoctorCheckDecl{
			labelEntriesCheckDecl, staleRoutesCheckDecl, srv6CheckDecl, tableIDCheckDecl,
			refusedRoutesCheckDecl, routeFailuresCheckDecl, sourcePriorityCheckDecl, linuxRoutesCheckDecl,
			noWriterCheckDecl,
		},
		DriftSubsystems: []string{driftSubsystem},
		ManualDriftSubsystems: map[string]string{
			driftSubsystem: driftManualReason,
		},
	}
}

func retiredVPPTableIDs(raw json.RawMessage) ([]uint32, error) {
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

// answerDoctorCheck answers the runtime doctor check named name from the
// current writer f, or from unreachable, why there is none. The caller answers
// tableIDCheckName itself, because that check also needs the committed table.
// A name fib-vpp did not declare is refused by answerLabelDoctorCheck.
func answerDoctorCheck(name string, f *fibVPP, unreachable error) ([]rpc.DoctorCheckDiagnostic, error) {
	switch name {
	case staleRoutesCheckName:
		return staleRouteDoctorFindings(f, unreachable), nil
	case srv6CheckName:
		return srv6DoctorFindings(f), nil
	case refusedRoutesCheckName:
		return refusedRouteDoctorFindings(f), nil
	case routeFailuresCheckName:
		return routeFailureDoctorFindings(f), nil
	case noWriterCheckName:
		return noWriterDoctorFindings(f, unreachable), nil
	case sourcePriorityCheckName:
		return sourcePriorityDoctorFindings(f), nil
	case linuxRoutesCheckName:
		return linuxRouteDoctorFindings(f), nil
	default:
		return answerLabelDoctorCheck(name, f)
	}
}

// answerLabelDoctorCheck answers the runtime doctor check named name from
// the current writer f. With no writer there is no label state to judge, so
// it answers no finding: VPP being unreachable is reported by the vpp
// component's own checks. A name fib-vpp did not declare is refused.
func answerLabelDoctorCheck(name string, f *fibVPP) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != labelEntriesCheckName {
		return nil, fmt.Errorf("unknown fib-vpp doctor check %s", name)
	}
	if f == nil {
		return nil, nil
	}
	return f.labelDoctorFindings(), nil
}

// openFibVPPWriter returns a COMPLETE fibVPP programming VPP through
// connector, or the reason none can exist. The MPLS and SRv6 backends are
// attached before the value is returned, so a reader can never see a fibVPP
// whose backends are still nil. A nil connector (the vpp component is not
// running) and a channel that will not open are refused, never answered with a
// writer that programs nothing: such a writer would report every route as
// installed while VPP holds none. So is a VPP that gives the writer no FIB
// source (routesource.go): its routes could not be told from another owner's,
// so no stale sweep could ever remove them safely.
func openFibVPPWriter(connector *vppcomp.Connector, table uint32, store srv6StateStore, locators *atomic.Pointer[srv6LocatorConfig]) (*fibVPP, error) {
	return openFibVPPWriterWithMarks(connector, table, store, locators, nil)
}

func openFibVPPWriterAdopted(connector *vppcomp.Connector, table uint32, store srv6StateStore, locators *atomic.Pointer[srv6LocatorConfig], marks *adoptedMarks) (*fibVPP, error) {
	return openFibVPPWriterWithMarks(connector, table, store, locators, marks)
}

func openFibVPPWriterWithMarks(connector *vppcomp.Connector, table uint32, store srv6StateStore, locators *atomic.Pointer[srv6LocatorConfig], marks *adoptedMarks) (*fibVPP, error) {
	if connector == nil {
		return nil, errFibVPPNoConnector
	}
	if !connector.IsConnected() {
		return nil, fmt.Errorf("fib-vpp: open a GoVPP channel: %w; run 'ze doctor' to see "+
			"why VPP is not answering", core.ErrNotConnected)
	}
	// Read before the channel opens: when VPP reconnects in between, the writer
	// counts the connection as gone, and the event of the new one opens another.
	generation, err := connector.ConnectionGeneration()
	if err != nil {
		if !connector.IsConnected() {
			return nil, fmt.Errorf("fib-vpp: open a GoVPP channel: %w; run 'ze doctor' to see "+
				"why VPP is not answering", core.ErrNotConnected)
		}
		return nil, fmt.Errorf("fib-vpp: open a GoVPP channel: %w; run 'ze doctor' to see "+
			"why VPP is not answering", err)
	}
	ch, err := connector.NewChannel()
	if err != nil {
		if !connector.IsConnected() {
			return nil, fmt.Errorf("fib-vpp: open a GoVPP channel: %w; run 'ze doctor' to see "+
				"why VPP is not answering", core.ErrNotConnected)
		}
		return nil, fmt.Errorf("fib-vpp: open a GoVPP channel: %w; run 'ze doctor' to see "+
			"why VPP is not answering", err)
	}
	lost := connectionLostSince(connector, generation)
	f, err := openFibVPPWriterOnWithMarks(newWriterChannel(ch, lost), table, store, locators, connector.BeginLongRead, marks)
	if err != nil {
		return nil, err
	}
	f.openCheckChannel = checkChannelOpener(connector.NewChannel, lost)
	return f, nil
}

// checkChannelOpener opens the channel of one drift check beside the writer's. It
// keeps the writer's lost, so a check never reads another connection than the one
// its writer programs.
func checkChannelOpener(open func() (api.Channel, error), lost func() bool) func() (*writerChannel, error) {
	return func() (*writerChannel, error) {
		ch, err := open()
		if err != nil {
			return nil, fmt.Errorf("fib-vpp: open a GoVPP channel for the drift check: %w", err)
		}
		ch.SetReplyTimeout(vppReplyTimeout())
		return newWriterChannel(ch, lost), nil
	}
}

// openFibVPPWriterOn is openFibVPPWriter on an open channel. It bounds every
// reply on ch before the first request, so a VPP that goes silent fails the
// open, or a route, instead of holding the lifecycle lock for ever
// (reply_timeout.go). It owns ch: it closes it when it refuses, and the writer
// it returns closes it otherwise.
func openFibVPPWriterOn(ch *writerChannel, table uint32, store srv6StateStore, locators *atomic.Pointer[srv6LocatorConfig]) (*fibVPP, error) {
	return openFibVPPWriterOnWithMarks(ch, table, store, locators, nil, nil)
}

func openFibVPPWriterOnWithMarks(ch *writerChannel, table uint32, store srv6StateStore, locators *atomic.Pointer[srv6LocatorConfig], beginLongRead func(string) func(), marks *adoptedMarks) (*fibVPP, error) {
	ch.SetReplyTimeout(vppReplyTimeout())
	routes, err := openRouteSource(ch)
	if err != nil {
		ch.Close()
		return nil, fmt.Errorf("%w; fib-vpp cannot mark the routes it installs as its own, so it programs "+
			"none: run 'ze show doctor' to see whether VPP is answering, and run a VPP release that "+
			"serves fib_source_add and ip_route_add_del_v2", err)
	}
	if marks != nil {
		routes.markStaleKeys(marks.ipKeys)
		routes.markHiddenKeys(marks.hidden)
	} else {
		// Read what the source holds before any route is installed or any replay
		// asked for: everything under it now is a previous run's.
		routes.beginLongRead = beginLongRead
		routes.markStale()
	}
	f := newFibVPP(newGovppBackend(ch, table, routes))
	f.routes = routes
	f.beginLongRead = beginLongRead
	f.adoptedMark = marks
	f.mplsBackend = newGovppMPLSBackend(ch, table, routes)
	f.srv6TableID = table
	f.ipTableID = table
	f.labelReplayToken = mplsfib.NewReplayToken()
	f.srv6Backend = newGovppSRv6Backend(ch, table, store, locators)
	if err := f.restoreSRv6(); err != nil {
		if isSRv6StoreUnavailable(err) {
			logger().Info("fib-vpp: durable daemon state is unavailable; plain IP and MPLS routes will be programmed, SRv6 service routes will be refused until 'ze init' is run", "error", err)
		} else {
			f.srv6RestoreErr = err
			logger().Error("fib-vpp: SRv6 ownership restore failed; run 'ze show doctor' for the fix", "error", err, "code", codeSRv6Refused)
		}
	}
	return f, nil
}

// answerShowFibVPP answers `show fib vpp` from the current writer. With no
// writer it refuses: before OnStarted with errFibVPPNotStarted, after it with
// unreachable, the reason openFibVPPWriter gave. An empty list would read as
// "VPP holds no Ze route" in both cases.
func answerShowFibVPP(f *fibVPP, unreachable error) (any, error) {
	if f != nil {
		return f.showInstalled(), nil
	}
	if unreachable != nil {
		return nil, fmt.Errorf("show fib vpp: no Ze route is programmed into VPP: %w", unreachable)
	}
	return nil, errFibVPPNotStarted
}

// subscribeFibVPP routes each change to the current writer. It acquires mu
// only long enough to read the published writer pointer, then hands the batch
// to enqueueEvent outside mu so show fib vpp, doctor checks, and synchronous
// label entries can interleave between 1-entry chunks when batch-size is 1.
// The caller MUST hold mu while subscribing and replacing current, and MUST
// unsubscribe when the plugin stops.
func subscribeFibVPP(eb ze.EventBus, mu *sync.Mutex, current **fibVPP) func() {
	return sysribevents.BestChange.Subscribe(eb, func(batch *incomingBatch) {
		mu.Lock()
		f := *current
		mu.Unlock()
		if f != nil {
			f.enqueueEvent(batch)
		}
	})
}

// subscribeFibVPPLabels routes each (mpls-fib, entry) batch to the current
// writer under the lifecycle lock, and acknowledges with the cause while there
// is none, so mplsfib.Apply fails and a producer advertises no label VPP does
// not hold. A targeted replay answer meant for a writer that is gone is left
// unacknowledged, as every writer leaves another's. The caller MUST hold mu
// while subscribing and replacing current, and MUST unsubscribe when the plugin
// stops.
func subscribeFibVPPLabels(eb ze.EventBus, mu *sync.Mutex, current **fibVPP, unreachable func() error) func() {
	return mplsfib.EntryChange.Subscribe(eb, func(batch *mplsfib.EntryBatch) {
		mu.Lock()
		defer mu.Unlock()
		if *current != nil {
			(*current).handleMPLSEntry(batch)
			return
		}
		if batch == nil {
			return
		}
		if !batch.Addresses(0) {
			return
		}
		if batch.Acknowledge != nil {
			batch.Acknowledge(noLabelWriterError(unreachable()))
		}
	})
}

// subscribeFibVPPWriterStopped listens for (mpls-fib, writer-stopped) after a
// reload stops another ProgramsFIB writer and emits one targeted
// (mpls-fib, replay-request) with the current writer's token. It releases mu
// before emitting because label sources answer synchronously via ApplyReplay on
// the same goroutine, and does NOT re-run markStaleLabelsLocked. The caller
// MUST unsubscribe when the plugin stops.
func subscribeFibVPPWriterStopped(eb ze.EventBus, mu *sync.Mutex, current **fibVPP) func() {
	return mplsfib.WriterStopped.Subscribe(eb, func() {
		mu.Lock()
		var token uint64
		if f := *current; f != nil {
			f.mu.RLock()
			retired := f.retired
			f.mu.RUnlock()
			if !retired {
				token = f.labelReplayToken
			}
		}
		mu.Unlock()
		if token == 0 {
			return
		}
		if _, err := mplsfib.ReplayRequest.Emit(eb, &replay.Request{ReplayID: token}); err != nil {
			logger().Warn("fib-vpp: mpls-fib post-stop replay-request emit failed", "error", err,
				"code", mplsfib.CodeDoctorNoWriter)
		}
	})
}

// noLabelWriterError names why fib-vpp cannot program a label entry.
func noLabelWriterError(unreachable error) error {
	if unreachable == nil {
		return errors.New("mpls-fib: fib-vpp has not opened its VPP writer yet, so no label entry is " +
			"programmed; the producer's entries are re-applied once it opens")
	}
	return fmt.Errorf("mpls-fib: fib-vpp holds no VPP writer, so no label entry is programmed: %w", unreachable)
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
			Name:          cmdShowVPP,
			Shape:         rpc.AnswerTypeTable,
			Columns:       []string{"prefix", "next-hop", "table-id", "mpls", "skipped", "skip-reason"},
			AddressFields: []string{"prefix", "next-hop"},
		},
	}
}
