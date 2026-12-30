package ntp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/dnssource"
	"github.com/ze-software/ze/internal/core/events"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/statestore"
	ntpevents "github.com/ze-software/ze/internal/plugins/ntp/events"
	ntpyang "github.com/ze-software/ze/internal/plugins/ntp/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
	"github.com/ze-software/ze/pkg/zefs"
)

// eventBusMu guards eventBusRef.
var (
	eventBusMu  sync.Mutex
	eventBusRef ze.EventBus
)

const configRootEnvironment = "environment"

// configPathNTP is the one environment container ntp owns. Auto-load matches
// ConfigRoots against every container path of the config, so the bare
// environment root would start ntp for any environment block, such as
// api-server, including during reload compensation.
const configPathNTP = configRootEnvironment + "/ntp"

func setEventBus(eb ze.EventBus) {
	eventBusMu.Lock()
	defer eventBusMu.Unlock()
	eventBusRef = eb
}

func getEventBus() ze.EventBus {
	eventBusMu.Lock()
	defer eventBusMu.Unlock()
	return eventBusRef
}

func ntpSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: ntpevents.Namespace + ":" + ntpevents.EventClockSynced},
		{Message: ifaceevents.Namespace + ":" + ifaceevents.EventDHCPReplayRequest},
		{Message: dnssource.Namespace + ":" + dnssource.SnapshotRequestEventType},
		{Message: "resolve:dns"},
	}
}

func init() {
	_ = events.RegisterNamespace(ntpevents.Namespace, ntpevents.EventClockSynced)

	d := slogutil.DiscardLogger()
	loggerPtr.Store(d)

	statestore.RegisterPluginKeys("ntp", zefs.KeyNTPLastTime)

	reg := registry.Registration{
		Name:        "ntp",
		Description: "NTP client: system clock synchronization",
		Features:    "yang",
		YANG:        ntpyang.ZeNTPConf,
		ConfigRoots: []string{configPathNTP},
		// StartAfter, never a load: ntp emits ifaceevents.DHCPReplayRequest
		// which iface-dhcp subscribes to; iface-dhcp runs in ApplyStageInterface
		// before ntp and works without it (./le plugin coupling check).
		StartAfter:              []string{"iface-dhcp"},
		InProcessConfigVerifier: verifyNTPConfig,
		Sends:                   ntpSends(),
		RunEngine:               runNTPPlugin,
		Commands:                commandDecls(),
	}
	registry.SetNTPSyncProvider(ntpSyncInfo)

	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.GetYANG = reg.YANG.SourceText
		cfg.ConfigLogger = func(level string) {
			loggerPtr.Store(slogutil.PluginLogger(reg.Name, level))
		}
		return cli.RunPlugin(cfg, args)
	}

	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod:    "ze-ntp:show-system-ntp",
			Handler:       forwardShowSystemNTP,
			PluginCommand: commandNTPStatus,
		},
		plugindispatch.RPCRegistration{
			WireMethod:    "ze-ntp:show-system-ntp-peers",
			Handler:       forwardShowSystemNTPPeers,
			PluginCommand: commandNTPPeers,
		},
	)

	reg.ConfigureEngineLogger = func(loggerName string) {
		l := slogutil.Logger(loggerName)
		if l != nil {
			loggerPtr.Store(l)
		}
	}
	reg.ConfigureEventBus = func(eb ze.EventBus) {
		setEventBus(eb)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: ntp: registration failed: " + err.Error())
	}
	if err := config.RegisterSourceAddress(config.SourceAddressRegistration{
		Name:                    "ntp-server-source-address",
		Path:                    "environment/ntp/server[*]",
		Service:                 "NTP",
		Feature:                 "the NTP client",
		Effect:                  "keeps this server in the configuration without asking it; DHCP-offered servers are not asked either",
		SupportsNetworkInstance: true,
		Target: func(node *config.Tree, _ string) string {
			addr, _ := node.Get("address")
			return addr
		},
	}); err != nil {
		panic("BUG: ntp: source-address registration refused: " + err.Error())
	}

	// The client reads environment/ntp and adjusts the clock, so this plugin
	// owns the readiness checks that probe its servers and its CAP_SYS_TIME
	// (doctor.go).
	registerNTPDoctorChecks()
}

func verifyNTPConfig(sections []sdk.ConfigSection) error {
	for _, s := range sections {
		if s.Root != configRootEnvironment {
			continue
		}
		cfg, err := parseNTPConfig(s.Data)
		if err != nil {
			return fmt.Errorf("ntp: %w", err)
		}
		if err := firstSourceErr(cfg); err != nil {
			if opErr, ok := errors.AsType[*opererr.Error](err); ok {
				return opErr
			}
			return opererr.New("ntp source-address is invalid", err.Error(), "set environment ntp server <name> source-address auto")
		}
	}
	return nil
}

// runNTPPlugin is the engine-mode entry point for the NTP plugin.
// errApplyWithoutVerify rejects a config-apply that arrives without the
// config-verify that stages its candidate. Returning nil accepted the
// transaction while silently keeping the RUNNING worker, so the daemon would
// report a successful reload over config it never installed.
var errApplyWithoutVerify = errors.New("ntp config apply: no verified config staged (config-apply arrived without config-verify); refusing to report success over the previous config")

// pendingNTPConfig is what OnConfigVerify stages for OnConfigApply.
//
// staged and cfg answer two different questions, and one pointer cannot answer
// both. staged says a verify ran for this transaction. cfg says what that
// verify found, and the ntp block being absent is a real answer: parseNTPConfig
// returns defaultConfig, whose Enabled is false, and startWorker stops the sync
// worker for it. Folding the two made nil mean both "nothing staged" and
// "nothing to do", so an apply arriving out of protocol left the worker running
// and reported success (ai/rules/principles.md -- a value that is silently
// wrong must not be reachable).
//
// NOT safe for concurrent use, and it does not need to be: the plugin SDK
// drives verify, apply and rollback for one transaction on one goroutine.
type pendingNTPConfig struct {
	cfg    ntpConfig
	staged bool
}

// stage records the candidate a config-verify accepted.
func (p *pendingNTPConfig) stage(cfg ntpConfig) {
	p.cfg = cfg
	p.staged = true
}

// take returns the staged candidate and unstages it, so a second apply behind
// one verify gets staged false and the caller's fail-closed branch.
func (p *pendingNTPConfig) take() (cfg ntpConfig, staged bool) {
	cfg, staged = p.cfg, p.staged
	p.clear()
	return cfg, staged
}

// clear unstages the candidate without applying it. The rollback path calls it:
// a transaction that verified here and then failed elsewhere never reaches this
// plugin's apply, and a candidate left staged is applied by the NEXT
// transaction that reaches an apply without a verify, restarting the sync
// worker on config the operator's commit never installed.
func (p *pendingNTPConfig) clear() {
	p.cfg = ntpConfig{}
	p.staged = false
}

// applyStagedConfig is the body of the plugin's OnConfigApply handler: it takes
// the candidate a config-verify staged and hands it to start.
//
// start is startWorker in production. It is a parameter so the verify-to-apply
// seam can be proven without a network, a clock write or an event bus.
func applyStagedConfig(pending *pendingNTPConfig, start func(ntpConfig)) error {
	cfg, staged := pending.take()
	if !staged {
		// Fail closed. The reload transaction drives verify and apply over the
		// SAME participant set -- runTxCoordinator builds both from `affected`
		// (internal/component/plugin/server/reload_tx.go) -- so reaching apply
		// with nothing staged is a protocol violation, not a normal state.
		return errApplyWithoutVerify
	}
	start(cfg)
	return nil
}

func runNTPPlugin(conn net.Conn) int {
	log := loggerPtr.Load()
	log.Debug("ntp plugin starting")

	p := sdk.NewWithConn("ntp", conn)
	defer func() { _ = p.Close() }()

	var (
		issuesOnce sync.Once
		issuesPtr  atomic.Pointer[issuequeue.Queue]
	)
	ensureIssues := func() *issuequeue.Queue {
		issuesOnce.Do(func() {
			issuesPtr.Store(issuequeue.Start(p))
		})
		return issuesPtr.Load()
	}
	// Report-bus queue over the SDK connection; Stop runs after finishNTPWorkerContext
	// and left.stopAndWait() finish, and before p.Close().
	defer func() {
		if q := issuesPtr.Load(); q != nil {
			q.Stop()
		}
	}()

	p.OnExecuteCommand(executeNTPCommand)

	var (
		workerMu     sync.Mutex
		worker       *syncWorker
		unsubscribe  func()
		drainRefusal *opererr.Error
		// leaving is the worker a drain or a bye told to stop and did not wait
		// for. The shutdown below joins it after Run returns.
		leaving     *syncWorker
		startedOnce sync.Once
		started     atomic.Bool
	)
	startedCh := make(chan struct{})

	// session is what each worker leaves to the next: a reload replaces the worker.
	// It stays empty until startWorker takes what an earlier NTP plugin of this
	// process left: a plugin changes nothing shared before Ze accepts it.
	session := newClientSession()
	session.learned.issues = ensureIssues

	// takeWorker gives the caller the worker to end, and the function that ends
	// the DHCP subscriptions. Each is nil when there is nothing to end.
	takeWorker := func() (*syncWorker, func()) {
		workerMu.Lock()
		defer workerMu.Unlock()
		w, unsub := worker, unsubscribe
		worker, unsubscribe = nil, nil
		return w, unsub
	}

	// startWorker stops any existing worker, then starts a new one
	// with the given config. Safe to call multiple times (reload).
	startWorker := func(cfg ntpConfig) {
		workerMu.Lock()
		defer workerMu.Unlock()

		// A configuration arrives only after Stage 1, so Ze has accepted the plugin.
		session.resume()

		// The plugin listens to DHCP from its first configuration until it ends,
		// with a worker or without: a lease that arrives while NTP is disabled is
		// not announced again when NTP is enabled.
		eb := getEventBus()
		if unsubscribe == nil && eb != nil {
			unsubscribe = session.learned.subscribe(eb)
		}
		if worker != nil {
			worker.stopAndWait()
			worker = nil
		}
		if !cfg.Enabled {
			session.restoreDue = false
			log.Debug("ntp: disabled in config")
			storeState(&syncState{Enabled: cfg.Enabled})
			return
		}
		// A replacement worker MUST publish before a reader can use its state.
		// Clearing the old snapshot makes the asynchronous first publication
		// an explicit unknown, rather than a stale enabled or disabled answer.
		storeState(nil)
		if eb == nil && len(cfg.Servers) == 0 {
			warnNoServerSource(ensureIssues())
		}
		worker = newSyncWorker(cfg, eb)
		worker.session = session
		worker.state = p
		worker.lookup = p.ResolveDNS
		worker.routed = hasRoute
		worker.issues = ensureIssues()
		worker.ready = startedCh
		worker.start()
		log.Info("ntp: sync worker started",
			"servers", cfg.Servers, "interval", cfg.IntervalSec)
	}

	// pending holds the candidate between the verify and the apply phase.
	var pending pendingNTPConfig

	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		for _, s := range sections {
			if s.Root != configRootEnvironment {
				continue
			}
			cfg, err := parseNTPConfig(s.Data)
			if err != nil {
				return fmt.Errorf("ntp: %w", err)
			}
			// This is the first configuration, never a reload: a reload comes
			// through OnConfigApply.
			session.restoreDue = true
			startWorker(cfg)
			return nil
		}
		return nil
	})

	// Release the worker's SDK state RPC calls only after the 5-stage startup
	// handshake completes (sdk.Plugin state calls MUST begin no earlier than
	// OnStarted).
	p.OnStarted(func(_ context.Context) error {
		started.Store(true)
		startedOnce.Do(func() { close(startedCh) })
		return nil
	})

	p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		for _, s := range sections {
			if s.Root != configRootEnvironment {
				continue
			}
			cfg, err := parseNTPConfig(s.Data)
			if err != nil {
				return fmt.Errorf("ntp: %w", err)
			}
			if err := firstSourceErr(cfg); err != nil {
				if opErr, ok := errors.AsType[*opererr.Error](err); ok {
					return opErr
				}
				return opererr.New("ntp source-address is invalid", err.Error(), "set environment ntp server <name> source-address auto")
			}
			pending.stage(cfg)
			return nil
		}
		return nil
	})

	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		return applyStagedConfig(&pending, startWorker)
	})

	// A rollback ends the transaction, so the candidate this plugin verified is
	// unstaged (pendingNTPConfig.clear). The SDK runs this handler only after an
	// apply this plugin accepted (pkg/plugin/sdk/config_tx_gate.go). A candidate
	// verified in a transaction that failed before this plugin's apply stays
	// staged, as after an abort, and the next verify replaces it: verify and
	// apply run over the same participant set.
	p.OnConfigRollback(func(_ string) error {
		pending.clear()
		return nil
	})

	// Persist the final clock snapshot while the daemon RPC transport is still
	// open (works identically for internal and external plugin processes). The
	// worker can be inside a query for longer than DrainBudget, so the drain tells
	// it to stop and does not wait, as the bye below does.
	p.OnDrain(func(drainCtx context.Context, _ rpc.DrainInput) error {
		w, unsub := takeWorker()
		if unsub != nil {
			unsub()
		}
		refusal := signalNTPWorker(drainCtx, w)
		workerMu.Lock()
		defer workerMu.Unlock()
		if w != nil {
			leaving = w
		}
		if refusal != nil {
			drainRefusal = refusal
			return refusal
		}
		return nil
	})

	// The engine waits pluginRemovalGrace (500 ms) for this answer and refuses
	// the reload when it is late, so the bye does only what fits: it saves the
	// last-known time under byeSaveBudget, while the connection is still open,
	// and tells the worker to stop. It does not wait for the worker, which can
	// be inside a query for up to 8 seconds (query.go): Run returns once the bye is
	// answered, and the join below runs then. A save that did not land is the
	// plugin's refusal at exit, never the removal's.
	p.OnBye(func(_ string) error {
		if !started.Load() {
			return nil
		}
		w, unsub := takeWorker()
		if unsub != nil {
			unsub()
		}
		refusal := leaveNTPWorker(context.Background(), w)
		workerMu.Lock()
		if w != nil { // a drain before this bye took the worker already
			leaving = w
		}
		if refusal != nil {
			drainRefusal = refusal
		}
		workerMu.Unlock()
		return nil
	})

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	runErr := p.Run(ctx, &sdk.Registration{
		Commands:     commandDecls(),
		Sends:        ntpSends(),
		WantsConfig:  []string{configRootEnvironment},
		VerifyBudget: 2,
		// ApplyBudget in seconds (orchestrator sums per-tier maxima). The
		// worst-case OnConfigApply cost is the synchronous worker handoff:
		// stopAndWait returns within one in-flight query, which is at most twice
		// queryPartTimeout (8 s): name resolution, then the reply. A worker that is
		// in a state call instead ends within stateCallTimeout (5 s), and doSync
		// starts none after a stop. Goroutine handoff comes on top
		// (startup-resilience FIX 1).
		ApplyBudget: 10,
		DrainBudget: 5,
	})

	// Shutdown: save time (when not already saved during OnDrain/OnBye), stop
	// the worker, and join the worker a drain or a bye signaled.
	w, unsub := takeWorker()
	if unsub != nil {
		unsub()
	}
	if w != nil {
		if !started.Load() {
			// Startup aborted before OnStarted: the SDK state RPC transport
			// never became active, so stop the worker without sending StatePut.
			w.state = nil
		}
	}
	shutdownErr := finishNTPWorkerContext(context.Background(), w)
	workerMu.Lock()
	left := leaving
	workerMu.Unlock()
	if left != nil {
		// The time is saved and the worker is signaled; its in-flight query
		// is waited out here, where no answer is owed to the engine.
		left.stopAndWait()
	}
	workerMu.Lock()
	session.end() // every worker is joined
	if shutdownErr == nil {
		shutdownErr = drainRefusal
	}
	workerMu.Unlock()
	refusal := shutdownErr
	if runErr != nil {
		if shutdownErr != nil {
			runErr = errors.Join(runErr, shutdownErr)
		}
		refusal = opererr.Wrap(runErr, "NTP plugin failed",
			"The plugin could not complete startup or runtime. Its configured worker and subscriptions have been stopped.",
			"ze show doctor")
	}
	if refusal != nil {
		_, _ = fmt.Fprintln(os.Stderr, refusal.Error())
		return 1
	}

	log.Info("ntp plugin stopped")
	return 0
}

// warnNoServerSource reports an enabled client that can learn no server: DHCP lease
// events exist only on the daemon's event bus, which a separate process has not.
func warnNoServerSource(issues *issuequeue.Queue) {
	const (
		problem = "NTP runs as a separate process, so it cannot learn servers from DHCP, and no server is configured: it will never set the clock"
		fix     = "set environment ntp server <name> address <address> source-address auto"
	)
	log := loggerPtr.Load()
	failed := func(err error) {
		log.Warn("NTP could not deliver the no-server report to the daemon; check daemon health",
			"code", codeDoctorNTPNoServerSource, "error", err, "fix", fixShowDoctor)
	}
	queued := issues.RaiseError(codeDoctorNTPNoServerSource, subjectNoServerSource, problem, fix, failed)
	log.Warn(problem, "code", codeDoctorNTPNoServerSource, "fix", fix, issuequeue.Outcome(queued))
}

// finishNTPWorker stops the worker even when its final managed-store write
// fails. A failed save is a failed shutdown, with its original cause retained;
// the caller releases its remaining resources before rendering the refusal.
func finishNTPWorker(worker *syncWorker) *opererr.Error {
	return finishNTPWorkerContext(context.Background(), worker)
}

func finishNTPWorkerContext(ctx context.Context, worker *syncWorker) *opererr.Error {
	if worker == nil {
		return nil
	}
	defer worker.stopAndWait()
	return saveFinalTime(ctx, worker)
}

// byeSaveBudget bounds the last-known-time save a bye performs. It sits below
// pluginRemovalGrace, the 500 ms the engine waits for the bye answer before it
// refuses the reload (internal/component/plugin/server/startup_removal.go), so
// a slow store costs the saved time, reported at exit, and never the removal.
const byeSaveBudget = 400 * time.Millisecond

// leaveNTPWorker is the body of the plugin's OnBye handler for a running
// worker: it saves the last-known time within byeSaveBudget and signals the
// worker to stop, without waiting for it. The caller MUST join the worker
// with stopAndWait once the bye is answered. A nil worker has nothing to
// leave.
//
// The state put is issued from the SDK's callback loop, and it does not wait
// on that loop: its answer arrives on the connection's own read loop
// (rpc.MuxConn) or, for a plugin in the daemon, is the return of a direct
// call (DirectBridge).
func leaveNTPWorker(ctx context.Context, worker *syncWorker) *opererr.Error {
	saveCtx, cancel := context.WithTimeout(ctx, byeSaveBudget)
	defer cancel()
	return signalNTPWorker(saveCtx, worker)
}

// signalNTPWorker saves the last-known time and tells the worker to stop, without
// waiting for it. The caller MUST join the worker with stopAndWait later. A nil
// worker has nothing to save.
func signalNTPWorker(ctx context.Context, worker *syncWorker) *opererr.Error {
	if worker == nil {
		return nil
	}
	defer worker.requestStop()
	return saveFinalTime(ctx, worker)
}

// saveFinalTime writes the last-known time to the managed store for a worker
// that is ending: the newest time Ze has reason to trust, carried forward. It does
// not save what the system clock reads. That can be any time, and the next start
// moves the clock forward to a saved time, so a wrong one would come back after the
// operator corrected it. With no time to trust it writes nothing.
func saveFinalTime(ctx context.Context, worker *syncWorker) *opererr.Error {
	last, ok := worker.session.trustedNow(worker.clock.Now())
	// refuse-by-default: guards signalNTPWorker -- a client with no trusted time has nothing to save, which is no failed save, so the stop goes on
	if !ok {
		return nil
	}
	if err := saveTime(ctx, worker.state, last); err != nil {
		return opererr.Wrap(err, "NTP shutdown could not save the last-known time",
			"The managed state store refused the write, so the next boot cannot rely on a fresh saved clock. Inspect the store and restore write access before restarting NTP.",
			"ze show doctor")
	}
	return nil
}

// ntpSyncInfo reads the NTP owner's runtime answer, including when that owner
// is forked. Only an explicit inactive answer permits a date without metadata.
func ntpSyncInfo(query registry.CommandQuery) (map[string]any, *opererr.Error) {
	if query == nil {
		return nil, ntpReadRefusal(errors.New("the daemon command reader is unavailable"))
	}
	data, err := query(commandNTPStatus)
	if err != nil {
		return nil, ntpReadRefusal(err)
	}
	enabled, err := ntpReplyEnabled(data)
	if err != nil {
		return nil, ntpReadRefusal(err)
	}
	if !enabled {
		// An explicit inactive answer needs no measurements. Nil metadata with
		// no refusal is that answer under the NTPSyncProvider contract.
		return nil, nil
	}
	metadata, err := ntpActiveMetadata(data)
	if err != nil {
		return nil, ntpReadRefusal(err)
	}
	return metadata, nil
}

// ntpReplyEnabled reads whether the NTP owner answered as an active client.
// A missing or non-boolean enabled field is unknown, never an inactive client.
// A caller MUST read enabled with this function, or an equivalent check, and
// MUST NOT call ntpActiveMetadata unless it answered true.
func ntpReplyEnabled(data map[string]any) (bool, error) {
	enabled, ok := data[fieldEnabled].(bool)
	if !ok {
		return false, errors.New("the NTP response has no boolean enabled field")
	}
	return enabled, nil
}

// ntpActiveMetadata validates an active answer's synchronization fields before
// projecting them. The caller MUST have read enabled=true with ntpReplyEnabled
// or an equivalent check first: an inactive answer carries no measurements.
func ntpActiveMetadata(data map[string]any) (map[string]any, error) {
	synced, ok := data["synced"].(bool)
	if !ok {
		return nil, errors.New("the active NTP response has no boolean synced field")
	}
	source, ok := data["source"].(string)
	if !ok {
		return nil, errors.New("the active NTP response has no string source field")
	}
	offset, ok := data["offset"].(string)
	if !ok {
		return nil, errors.New("the active NTP response has no string offset field")
	}
	if _, err := time.ParseDuration(offset); err != nil {
		return nil, fmt.Errorf("the active NTP offset is unreadable: %w", err)
	}
	return map[string]any{
		"ntp-synced": synced,
		"ntp-source": source,
		"ntp-offset": offset,
	}, nil
}

func ntpReadRefusal(cause error) *opererr.Error {
	return ntpCommandReadRefusal("show system date", cause)
}

// ntpCommandReadRefusal is the refusal of the command name when the NTP state
// could not be read because of cause. A cause that is an operator error, native
// or as the text an answer carried, holds the fix: a plugin that does not run
// is started by it, and reading the state again is not. That fix is kept, so
// the refusal prints one.
func ntpCommandReadRefusal(name string, cause error) *opererr.Error {
	inner, operator := errors.AsType[*opererr.Error](cause)
	if !operator {
		if rendered, err := opererr.FromRendered(cause.Error()); err == nil {
			inner, operator = rendered, true
		}
	}
	if operator {
		return opererr.Wrap(inner.Unwrap(), name+" cannot read NTP state",
			"The NTP state is read from the running NTP plugin. Apply the fix below, then run ze "+name+" again. "+
				inner.Problem()+": "+inner.Why(),
			inner.Fix())
	}
	return opererr.New(name+" cannot read NTP state",
		cause.Error()+" The NTP state must be read from its running owner before this command can succeed.",
		"ze show system ntp")
}

// fieldEnabled is the YANG leaf that switches NTP on, and the JSON key the
// status view answers with.
const fieldEnabled = "enabled"

// fieldPeers and fieldPeerCount are the JSON keys the peers view answers
// with: one row for each server, and the number of rows in that array.
const (
	fieldPeers     = "peers"
	fieldPeerCount = "count"
)

// handleShowSystemNTP returns the NTP sync status summary.
func handleShowSystemNTP(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	st := loadState()
	if st == nil {
		return plugin.OperatorErrorResponse(ntpStateUnavailable()), nil
	}
	if !st.Enabled {
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{fieldEnabled: false},
		}, nil
	}
	data := map[string]any{
		fieldEnabled:    true,
		"synced":        st.Synced,
		"source":        st.Source,
		"offset":        st.Offset.String(),
		"stratum":       st.Stratum,
		"poll-interval": st.PollInterval,
	}
	if !st.LastSync.IsZero() {
		data["last-sync"] = st.LastSync.Format(time.RFC3339)
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(data)}, nil
}

// handleShowSystemNTPPeers returns per-server NTP state.
func handleShowSystemNTPPeers(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	st := loadState()
	if st == nil {
		return plugin.OperatorErrorResponse(ntpStateUnavailable()), nil
	}
	if !st.Enabled {
		return plugin.OperatorErrorResponse(ntpCommandReadRefusal(commandNTPPeers,
			errors.New("the NTP worker is disabled while the daemon is reading an active client"))), nil
	}
	if len(st.Servers) == 0 {
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{fieldPeers: []map[string]any{}, fieldPeerCount: 0},
		}, nil
	}
	peers := make([]map[string]any, 0, len(st.Servers))
	for i := range st.Servers {
		s := &st.Servers[i]
		row := map[string]any{
			"address": s.Address,
			"offset":  s.Offset.String(),
			"rtt":     s.RTT.String(),
			"stratum": s.Stratum,
			"reach":   s.Reach,
		}
		if !s.LastQuery.IsZero() {
			row["last-query"] = s.LastQuery.Format(time.RFC3339)
		}
		if s.LastError != "" {
			row["last-error"] = s.LastError
		}
		peers = append(peers, row)
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldPeers: peers, fieldPeerCount: len(peers)},
	}, nil
}
