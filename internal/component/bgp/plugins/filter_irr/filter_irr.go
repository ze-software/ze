// Design: docs/architecture/bgp/filter-irr.md -- IRR prefix-list filter plugin entry point
// Detail: state.go -- handleConfigure, apply and publishLocked, every write of the config and the lists
// Related: stored.go -- the reader that feeds publishLocked from the irr plugin's store
// Related: doctor.go -- the runtime doctor check over what the reader could not read

package filter_irr

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

var errFilterIrrInvalidBgpConfigJson = errors.New("filter-irr: invalid bgp config JSON")

const (
	configRootBGP = "bgp"

	invalidPeerWarnWindow = time.Minute
	invalidPeerWarnMax    = 256
	invalidPeerLabelMax   = 64
)

var logger = slogutil.LazyLogger("bgp.filter.irr")

// interestFailure is the last refused write of the interest key.
type interestFailure struct {
	err   string
	since time.Time
}

type irrPlugin struct {
	plugin *sdk.Plugin
	issues *issuequeue.Queue
	// started is set by OnStarted, after the startup handshake. Configure runs
	// inside that handshake, where no state RPC is served, so the first
	// configure leaves the store read to OnStarted, and only a reload
	// configure, which arrives after it, asks the reader itself. Guarded by mu.
	started bool

	mu sync.RWMutex
	// Default routing instance state embedded directly so default-instance
	// access stays lock-free and field-compatible with existing code.
	irrInstanceState
	// instances holds named network instances keyed by canonical VRF name.
	// Guarded by mu; instanceTable carries an immutable copy for lock-free
	// lookups on the hot filter path.
	instances          map[string]*irrInstanceState
	instanceTable      atomic.Pointer[map[string]*irrInstanceState]
	lastDelivery       irrDelivery
	pendingTxInstances []string

	// datasets holds the one shared compiled state of every IRR list enforced
	// across all routing instances. Guarded by mu.
	datasets map[datasetRef]*datasetState
	restore  transaction.FilterRestoreSnapshot[irrRestoreState]

	// reader reads the irr plugin's stored lists and writes the filter's
	// interest key (stored.go). Nil in tests that build the plugin as a
	// literal and publish lists themselves.
	reader *storeReader
	// interestErr is the last refused interest write, nil once one succeeds.
	interestErr atomic.Pointer[interestFailure]
	// startupTimedOut is true from when the initial startup store read exceeds
	// its wait budget until the first read publishes or a live restore takes over.
	startupTimedOut atomic.Bool

	// Shared wake channels for the two coordinator loops (AC-54 constant
	// goroutine budget across any number of VRFs).
	readmitWake      chan struct{}
	readmitCompleted chan struct{}
	waitsWake        chan struct{}

	// invalidPeerCount counts filter UPDATE verdicts whose peer identifier
	// could not be parsed as an IP address. invalidPeerWarned rate-limits
	// warnings per sanitized peer string, capped at invalidPeerWarnMax.
	invalidPeerCount  atomic.Uint64
	invalidPeerMu     sync.Mutex
	invalidPeerWarned map[string]time.Time

	// filterNameDefectRaised and fieldsDefectRaised ensure engine-contract
	// invariant violations on the hot filter path raise doctor-internal-defect
	// once rather than per route (AC-80).
	filterNameDefectRaised atomic.Bool
	fieldsDefectRaised     atomic.Bool
}

func runFilterIRR(conn net.Conn) int {
	p := sdk.NewWithConn(pluginName, conn)
	defer func() { _ = p.Close() }()

	var issues *issuequeue.Queue
	var issuesOnce sync.Once

	plug := &irrPlugin{
		plugin:           p,
		readmitWake:      make(chan struct{}, 1),
		readmitCompleted: make(chan struct{}, 1),
		waitsWake:        make(chan struct{}, 1),
	}
	plug.reader = newStoreReader(plug, p)
	engine := dispatchEngine{plugin: p}
	plug.readmit = newReadmitter(engine, plug, readmitInterval)
	plug.readmit.watch = &memberWatch{plug: plug, engine: engine}
	plug.readmit.onWake = plug.wakeReadmitCoordinator
	plug.readmit.onCompleted = plug.wakeReadmitCompleted
	plug.waits = newPeerWaits(plug, sdkWaitEngine{commands: engine, events: p})
	plug.waits.onPoke = plug.wakeWaitsCoordinator
	p.OnPeerReady(plug.answerPeerReady)

	// A plugin holding OnConfigure alone answers every config-apply OK and
	// changes nothing, so a live IRR edit was accepted and ignored. The reload
	// callbacks are what makes a commit reach the filter (config_tx.go).
	configTx := newIRRConfigTx(plug)
	irrTransaction{plug: plug, config: configTx}.register(p)
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		issuesOnce.Do(func() {
			issues = issuequeue.Start(p)
			plug.issues = issues
			plug.mu.RLock()
			for _, st := range plug.allInstancesLocked() {
				if st.readmit != nil {
					st.readmit.issues = issues
				}
			}
			plug.mu.RUnlock()
		})
		if transaction.HasFilterRestoreStartup(sections) {
			plug.restore.PrivateStart()
			return nil
		}
		return configTx.Configure(sections)
	})
	plug.registerRestore(p, configTx)

	// The one evaluator registration (FR-8): the typed bridge slot when the
	// plugin runs internal, the filter-update batch when it runs forked.
	p.OnFilter(plug.evaluate)

	p.OnExecuteInstanceCommand(func(instance sdk.CommandInstance, serial, command string, args []string, peer string, pipes []sdk.PipeOperation) (string, any, error) {
		return plug.handleCommandWithPipesInInstance(instance.Name, command, args, pipes)
	})
	p.OnDoctorCheck(plug.answerDoctorCheck)

	// The irr plugin's notice of a stored or removed dataset comes from Stage 1
	// Receives (filterIRRBusReceives in register.go), activated at stage 5
	// before any event flows so notices sent before OnStarted are queued.
	p.OnEvent(func(event string) error {
		plug.reader.notice(event)
		return nil
	})

	ctx, cancel := sdk.SignalContext()
	stop := make(chan struct{})
	var workers sync.WaitGroup
	defer func() {
		cancel()
		close(stop)
		workers.Wait()
		if issues != nil {
			issues.Stop()
		}
	}()
	p.OnStarted(func(_ context.Context) error {
		plug.mu.Lock()
		plug.started = true
		plug.mu.Unlock()
		// The three workers live as long as the plugin, across every configure
		// cycle and every network instance: the readmit coordinator stops with
		// stop, the others with ctx.
		workers.Go(func() { plug.runReadmitCoordinator(stop) })
		workers.Go(func() { plug.runWaitsCoordinator(ctx) })
		plug.reader.start(ctx, &workers)
		return nil
	})

	if err := p.Run(ctx, &sdk.Registration{
		Commands:         commandDecls(),
		Pipes:            pipeDecls(),
		Sends:            filterIRRBusSends(),
		Receives:         filterIRRBusReceives(),
		WantsConfig:      []string{configRootBGP, instanceRootBGP},
		ConfigOperations: transaction.FilterRestoreOperations(configRootBGP),
		ConfigCompletion: true,
		Filters:          filterDecls(),
		DoctorChecks:     []sdk.DoctorCheckDecl{storedCopyCheckDecl},
	}); err != nil {
		logger().Error("filter-irr plugin failed", "error", err)
		return 1
	}
	return 0
}

// readmitAfterPublish wakes every active instance's readmitter: a shared list
// that arrived or changed may now authorize a prefix any instance rejected.
func (plug *irrPlugin) readmitAfterPublish() {
	for _, st := range plug.allInstancesSnapshot() {
		plug.readmitAfterPublishInInstance(st)
	}
}

func (plug *irrPlugin) readmitAfterPublishInInstance(st *irrInstanceState) {
	if st == nil {
		return
	}
	if st.readmit != nil {
		st.readmit.notify()
	}
}

// readmitIfRepublishedInInstance wakes the readmitter when a snapshot replaced
// judgedBy, the one a verdict that just held a prefix was judged by. The list
// that admits the prefix can be published between the read of judgedBy and the
// hold: the wake of that publish then finds nothing held, and no other wake has
// to come before the worker's timer. The caller MUST have made the hold first,
// so that a publish this read does not see wakes a worker that finds it.
func (plug *irrPlugin) readmitIfRepublishedInInstance(st *irrInstanceState, judgedBy *irrSnapshot) {
	if st == nil {
		return
	}
	if st.snapshot.Load() != judgedBy {
		plug.readmitAfterPublishInInstance(st)
	}
}

// readmitAfterCommit wakes the default instance's readmitter for a transaction
// that completed, after the delay the engine needs to end it (readmitRetryMin).
func (plug *irrPlugin) readmitAfterCommit() {
	plug.readmitAfterCommitInInstance(&plug.irrInstanceState)
}

func (plug *irrPlugin) readmitAfterCommitInInstance(st *irrInstanceState) {
	if st == nil {
		return
	}
	if st.readmit != nil {
		st.readmit.notifyCompleted()
	}
}

// evaluate is the plugin's filter evaluator, on both transports (OnFilter).
// It honors the fast-path contract: it reads only the published snapshot,
// never waits, and keeps nothing of route past its return.
func (plug *irrPlugin) evaluate(route *sdk.FilterRoute) (*sdk.FilterUpdateOutput, error) {
	in, err := route.Input()
	if err != nil {
		return nil, err
	}
	return plug.handleFilterUpdate(&in), nil
}

// handleFilterUpdate judges one UPDATE against the list its session enforces
// under the filter named, from the route fields filterDecls declares: peer-name
// and peer-group with the header's AS number say which session it is, and
// prefix and withdrawn are what the list judges. It never waits: a session
// with no list yet has its announced prefixes rejected, the filter's on-error
// verdict, its withdrawals kept, and the prefixes held for the readmitter,
// which asks the peer for them again once the reader publishes the list (FR-10,
// AC-32). A rejected prefix beside an admitted one, or beside a withdrawal, is
// dropped alone by a prefix remove, which the engine applies to the body NLRI
// and to MP_REACH_NLRI (spec D-5).
func (plug *irrPlugin) handleFilterUpdate(in *sdk.FilterUpdateInput) *sdk.FilterUpdateOutput {
	fields, err := decodeFields(in.Fields)
	if err != nil {
		return plug.refuseFields(in, err)
	}
	inst := plug.lookupInstanceFast(in.NetworkInstance)
	var snap *irrSnapshot
	if inst != nil {
		snap = inst.snapshot.Load()
	}
	from := newSession(fields.PeerName, fields.PeerGroup, in.PeerAS)
	// While a commit applies, every configuration in play that has the reference
	// must accept (rulingOf). With none under way there is one.
	ruled := snap.rulingOf(from, in.PeerAS, in.Filter)
	standing := plug.meetSessionInInstance(inst, snap, from, in.Peer)

	reason := rejectNoList
	switch {
	case !ruled.known:
		if err := declaredName(in.Filter); err != nil {
			return plug.refuseName(in)
		}
		// No policy: no config in play knows this session, or not under this
		// reference, or not with this AS number. Nothing admits its routes.
		reason = rejectNoPolicy
	case !ruled.judged:
		// The operator took this session out of IRR filtering: the rest of the
		// chain decides, and nothing is judged or held.
		logger().Info("irr filter accept", "filter", in.Filter, "peer", in.Peer, "reason", "opted-out")
		return &sdk.FilterUpdateOutput{Action: sdk.FilterAccept}
	}

	judged, err := fields.judge(ruled.stored.list)
	if err != nil {
		return plug.refuseFields(in, err)
	}
	for _, list := range ruled.also {
		judged.narrow(list)
	}
	var out *sdk.FilterUpdateOutput
	if ruled.stored.list == nil {
		out = judgeUnlisted(in, &judged, reason, ruled.stored.failed)
	} else {
		out = judgeListed(in, &judged)
	}
	// A whole reject admits no announced prefix (judgeUnlisted admits none,
	// judgeListed rejects whole only when none is in list), so the per-prefix
	// verdicts are the whole account of what the update held.
	holds := judged.rejected > 0 && snap.mayHold(from, in.PeerAS, standing)
	plug.trackVerdictInInstance(inst, in, from, holds, &judged)
	if holds {
		plug.readmitIfRepublishedInInstance(inst, snap)
	}
	return out
}

// Why judgeUnlisted had no list to judge by, for the log line.
const (
	rejectNoList   = "no-prefix-list"
	rejectNoPolicy = "no-policy"
)

// declaredName refuses a filter name filterDecls does not declare.
func declaredName(filter string) error {
	if filter == filterDefault {
		return nil
	}
	_, err := store.ReferenceASSet(filter)
	return err
}

// refuseName rejects an UPDATE the engine sent under a filter name this plugin
// does not declare, which config load refuses, and holds nothing.
func (plug *irrPlugin) refuseName(in *sdk.FilterUpdateInput) *sdk.FilterUpdateOutput {
	reportErr, raised := plug.raiseInternalDefect(&plug.filterNameDefectRaised, "filter-name",
		"irr filter: asked for a filter it does not declare")
	if raised {
		logger().Warn("irr filter: asked for a filter it does not declare",
			"code", diagnostic.CodeDoctorInternalDefect, "fix", exampleShowErrors,
			"filter", in.Filter, "peer", in.Peer, issuequeue.Outcome(reportErr))
	} else {
		logger().Warn("irr filter: asked for a filter it does not declare",
			"code", diagnostic.CodeDoctorInternalDefect, "fix", exampleShowErrors,
			"filter", in.Filter, "peer", in.Peer)
	}
	return &sdk.FilterUpdateOutput{Action: sdk.FilterReject}
}

// refuseFields rejects an UPDATE whose route fields do not read. It fails
// closed and holds nothing: nothing in the route can be judged again.
func (plug *irrPlugin) refuseFields(in *sdk.FilterUpdateInput, err error) *sdk.FilterUpdateOutput {
	reportErr, raised := plug.raiseInternalDefect(&plug.fieldsDefectRaised, "filter-fields",
		"irr filter reject: unreadable route fields")
	if raised {
		logger().Warn("irr filter reject",
			"code", diagnostic.CodeDoctorInternalDefect, "fix", exampleShowErrors,
			"filter", in.Filter, "peer", in.Peer, "reason", "fields", "error", err,
			issuequeue.Outcome(reportErr))
	} else {
		logger().Warn("irr filter reject",
			"code", diagnostic.CodeDoctorInternalDefect, "fix", exampleShowErrors,
			"filter", in.Filter, "peer", in.Peer, "reason", "fields", "error", err)
	}
	return &sdk.FilterUpdateOutput{Action: sdk.FilterReject}
}

// trackVerdict tells the re-admission worker what one UPDATE's verdict did to
// the prefixes it holds. A withdrawal drops them, an accepted prefix is no
// longer held, and a rejected one is held when holds says a list of the session
// may still admit it: any other hold could only leak.
func (plug *irrPlugin) trackVerdict(in *sdk.FilterUpdateInput, from session, holds bool, judged *routeNLRI) { //nolint:unparam // default-instance test wrapper mirroring trackVerdictInInstance; callers pass holds explicitly
	plug.trackVerdictInInstance(&plug.irrInstanceState, in, from, holds, judged)
}

func (plug *irrPlugin) trackVerdictInInstance(inst *irrInstanceState, in *sdk.FilterUpdateInput, from session, holds bool, judged *routeNLRI) {
	if inst == nil {
		return
	}
	if inst.readmit == nil {
		return
	}
	// The path almost every UPDATE takes: nothing to hold and nothing held. The
	// count is atomic, so this path takes no lock.
	if !holds && inst.readmit.heldCount() == 0 {
		return
	}
	peer, err := netip.ParseAddr(in.Peer)
	if err != nil {
		// The engine names the peer by its address; a name that is not one
		// identifies nothing the worker could ask a ROUTE-REFRESH of.
		plug.reportInvalidPeer(in.Peer, in.PeerAS, err)
		return
	}
	for i := range judged.families {
		inst.readmit.track(peer, from, holds, &judged.families[i])
	}
}

// judgeUnlisted decides an UPDATE no list judges: every announced prefix is
// rejected, and the withdrawals still go through.
func judgeUnlisted(in *sdk.FilterUpdateInput, judged *routeNLRI, reason string, lookupFailed bool) *sdk.FilterUpdateOutput {
	if out, kept := keepWithdrawals(judged); kept {
		logger().Info("irr filter keeps the withdrawals", "filter", in.Filter, "peer", in.Peer,
			"verdict", out.Action, "rejected", judged.rejected, "reason", reason, "lookup-failed", lookupFailed)
		return out
	}
	logger().Info("irr filter reject", "filter", in.Filter, "peer", in.Peer, "rejected", judged.rejected,
		"reason", reason, "lookup-failed", lookupFailed)
	return &sdk.FilterUpdateOutput{Action: sdk.FilterReject}
}

// judgeListed decides an UPDATE against its session's list.
func judgeListed(in *sdk.FilterUpdateInput, judged *routeNLRI) *sdk.FilterUpdateOutput {
	// Every judged prefix in list, or none to judge: accept unmodified.
	if judged.rejected == 0 {
		logger().Info("irr filter accept", "filter", in.Filter, "peer", in.Peer, "accepted", judged.accepted)
		return &sdk.FilterUpdateOutput{Action: sdk.FilterAccept}
	}

	// Every announced prefix out of list: drop the announcements and keep the
	// withdrawals, else reject the whole update.
	if judged.accepted == 0 {
		if out, kept := keepWithdrawals(judged); kept {
			logger().Info("irr filter keeps the withdrawals", "filter", in.Filter, "peer", in.Peer,
				"verdict", out.Action, "rejected", judged.rejected)
			return out
		}
		logger().Info("irr filter reject", "filter", in.Filter, "peer", in.Peer, "rejected", judged.rejected)
		return &sdk.FilterUpdateOutput{Action: sdk.FilterReject}
	}

	// Mixed: keep the in-list prefixes and drop the unauthorized ones.
	logger().Info("irr filter modify", "filter", in.Filter, "peer", in.Peer,
		"accepted", judged.accepted, "rejected", judged.rejected)
	return &sdk.FilterUpdateOutput{Action: sdk.FilterModify, Sets: judged.rejectedRemoves()}
}

// RFC 4271 Section 9: "If the UPDATE message contains a non-empty WITHDRAWN
// ROUTES field, the previously advertised routes, whose destinations
// (expressed as IP prefixes) are contained in this field, SHALL be removed
// from the Adj-RIB-In."
//
// keepWithdrawals answers an UPDATE that announces no prefix the filter
// accepts, and reports false when it carries no withdrawal to keep. The
// filter judges announcements only, so it refuses no withdrawal: a withdrawal
// alone is accepted, and beside rejected announcements the verdict is a modify
// removing every rejected prefix. The engine drops those entries, removes an
// MP_REACH_NLRI left empty, and sends the withdrawals on (policychain
// applyPrefixIntent). A reject would not lose the withdrawals: the engine
// turns a rejected UPDATE into the withdrawal of every route it names, its
// explicit withdrawals included (reactor enqueueFilteredIngress on import,
// forwardUpdateCore on export). It would deny the whole UPDATE, which a
// route-server client's Adj-RIB-In then retains whole as import-filtered,
// where the modify denies the rejected announcements alone. Callers MUST have
// ruled out an accepted prefix first.
func keepWithdrawals(judged *routeNLRI) (*sdk.FilterUpdateOutput, bool) {
	if !judged.withdraws {
		return nil, false
	}
	if judged.rejected == 0 {
		return &sdk.FilterUpdateOutput{Action: sdk.FilterAccept}, true
	}
	return &sdk.FilterUpdateOutput{Action: sdk.FilterModify, Sets: judged.rejectedRemoves()}, true
}

// raiseInternalDefect enqueues one transient error event under
// diagnostic.CodeDoctorInternalDefect the first time raised transitions from
// false to true (AC-80). Safe for concurrent use.
func (plug *irrPlugin) raiseInternalDefect(raised *atomic.Bool, subject, msg string) (error, bool) {
	if !raised.CompareAndSwap(false, true) {
		return nil, false
	}
	boundedSubject := fitReportText(subject, rpc.ReportSubjectMax)
	boundedMsg := fitReportText(msg, rpc.ReportMessageMax)
	reportErr := plug.issues.RaiseError(diagnostic.CodeDoctorInternalDefect, boundedSubject, boundedMsg, exampleShowErrors, func(cbErr error) {
		logger().Warn("irr: failed to report internal defect to daemon",
			"code", diagnostic.CodeDoctorInternalDefect,
			"fix", exampleShowErrors,
			"subject", boundedSubject,
			"error", cbErr)
	})
	return reportErr, true
}

// reportInvalidPeer counts an unparseable peer address from a filter UPDATE
// verdict and emits a rate-limited WARN plus report-bus error event under
// codeIRRInvalidPeer.
func (plug *irrPlugin) reportInvalidPeer(peerAddr string, asn uint32, err error) {
	plug.invalidPeerCount.Add(1)
	safePeer := sanitizePeerLabel(peerAddr)
	if !plug.shouldWarnInvalidPeer(safePeer, time.Now()) {
		return
	}
	// netip.ParseAddr embeds the full raw input string in err.Error(); extract
	// only the static reason suffix so logs and report-issue payloads stay
	// sanitized and within rpc.ReportMessageMax.
	reason := parseAddrReason(err)
	var msgBuf textbuf.Buffer
	msg := fitReportText(
		msgBuf.Str("irr: filter UPDATE for AS").Uint32(asn).Str(" carried invalid peer address \"").Str(safePeer).Str("\" (").Str(reason).Str("); rejected prefixes cannot be held for automatic ROUTE-REFRESH re-admission").String(),
		rpc.ReportMessageMax,
	)
	reportErr := plug.issues.RaiseError(codeIRRInvalidPeer, safePeer, msg, fixShowBGPPeerList, func(cbErr error) {
		logger().Warn("irr: failed to report invalid peer address to daemon",
			"code", codeIRRInvalidPeer,
			"fix", fixShowBGPPeerList,
			"peer", safePeer,
			"asn", asn,
			"error", cbErr)
	})
	logger().Warn(msg,
		"code", codeIRRInvalidPeer,
		"fix", fixShowBGPPeerList,
		"peer", safePeer,
		"asn", asn,
		"reason", reason,
		issuequeue.Outcome(reportErr))
}

// shouldWarnInvalidPeer enforces a 1-minute per-peer-string warn window within
// a bounded invalidPeerWarnMax-entry map.
func (plug *irrPlugin) shouldWarnInvalidPeer(peer string, now time.Time) bool {
	plug.invalidPeerMu.Lock()
	defer plug.invalidPeerMu.Unlock()
	if plug.invalidPeerWarned == nil {
		plug.invalidPeerWarned = make(map[string]time.Time)
	}
	if last, ok := plug.invalidPeerWarned[peer]; ok {
		if now.Sub(last) < invalidPeerWarnWindow {
			return false
		}
	}
	if _, exists := plug.invalidPeerWarned[peer]; !exists {
		if len(plug.invalidPeerWarned) >= invalidPeerWarnMax {
			for k, t := range plug.invalidPeerWarned {
				if now.Sub(t) >= invalidPeerWarnWindow {
					delete(plug.invalidPeerWarned, k)
				}
			}
		}
		if len(plug.invalidPeerWarned) >= invalidPeerWarnMax {
			var oldestKey string
			var oldestTime time.Time
			first := true
			for k, t := range plug.invalidPeerWarned {
				if first {
					oldestKey, oldestTime, first = k, t, false
				} else if t.Before(oldestTime) {
					oldestKey, oldestTime = k, t
				}
			}
			delete(plug.invalidPeerWarned, oldestKey)
		}
	}
	plug.invalidPeerWarned[peer] = now
	return true
}

// sanitizePeerLabel bounds and sanitizes a peer identifier from a filter
// UPDATE before logging or using it as a rate-limit key. Peer addresses are
// strictly printable ASCII, so non-ASCII and control bytes become '?'.
func sanitizePeerLabel(raw string) string {
	if raw == "" {
		return "<empty>"
	}
	limit := min(len(raw), invalidPeerLabelMax)
	var tb textbuf.Buffer
	for i := range limit {
		b := raw[i]
		if b < 0x20 || b >= 0x7f {
			tb.Byte('?')
		} else {
			tb.Byte(b)
		}
	}
	return tb.String()
}

// parseAddrReason returns the short static failure reason from a netip.ParseAddr
// error without echoing the raw input string or its trailing "(at ...)" suffix.
func parseAddrReason(err error) string {
	const fallback = "unable to parse IP"
	if err == nil {
		return fallback
	}
	msg := err.Error()
	rest, ok := strings.CutPrefix(msg, "ParseAddr(")
	if !ok {
		rest, ok = strings.CutPrefix(msg, "netip.ParseAddr(")
		if !ok {
			return fallback
		}
	}
	quoted, qErr := strconv.QuotedPrefix(rest)
	if qErr != nil {
		return fallback
	}
	reason, ok := strings.CutPrefix(rest[len(quoted):], "): ")
	if !ok {
		return fallback
	}
	if at := strings.Index(reason, " (at "); at >= 0 {
		reason = reason[:at]
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return fallback
	}
	return sanitizePeerLabel(reason)
}

// fitReportText bounds s to maxBytes on a UTF-8 rune boundary so report-issue
// payloads stay within rpc.ReportMessageMax / rpc.ReportSubjectMax.
func fitReportText(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	const suffix = "..."
	if maxBytes <= len(suffix) {
		cut := maxBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		return s[:cut]
	}
	cut := maxBytes - len(suffix)
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + suffix
}

// prefixListFromIRR builds the entries the evaluator matches from a stored
// list. Each family is bounded on its own by store.DatasetFamilyMax, the one
// declaration of the bound: the irr plugin stores no family longer and the
// firewall enforces the same per-family bound, so a list both consumers name
// is enforced by both or by neither. A combined cap here refused a list the
// store held and the firewall enforced, 400,000 IPv4 and 200,000 IPv6, and
// pointed the operator at a doctor fix no store action could satisfy.
//
// A list over the bound is refused whole, never cut. A cut fills the budget
// with IPv4 first, so the IPv6 half is lost and every IPv6 route rejected
// while the refresh reports success. The store refuses such a list before
// it is written (store.NewDataset) and when it is decoded, so this check is
// the second path of that bound.
func prefixListFromIRR(pl irr.PrefixList) ([]prefixEntry, error) {
	if len(pl.IPv4) > store.DatasetFamilyMax {
		return nil, oversizedListError("IPv4", pl)
	}
	if len(pl.IPv6) > store.DatasetFamilyMax {
		return nil, oversizedListError("IPv6", pl)
	}
	entries := make([]prefixEntry, 0, len(pl.IPv4)+len(pl.IPv6))
	for _, p := range pl.IPv4 {
		entries = append(entries, prefixEntry{
			prefix: p,
			ge:     uint8(p.Bits()),
			le:     32,
		})
	}
	for _, p := range pl.IPv6 {
		entries = append(entries, prefixEntry{
			prefix: p,
			ge:     uint8(p.Bits()),
			le:     128,
		})
	}
	return entries, nil
}

// oversizedListError names the family over the bound, both counts and the
// bound, and what stays in force.
func oversizedListError(family string, pl irr.PrefixList) error {
	return fmt.Errorf("irr: prefix list of %d IPv4 and %d IPv6 prefixes holds more %s prefixes than the "+
		"%d a family may hold, so it is refused and the previous list stays in force: narrow the AS-SET",
		len(pl.IPv4), len(pl.IPv6), family, store.DatasetFamilyMax)
}

// filterDecls is the plugin's Stage 1 filter declaration, on import, failing
// closed: `default`, which a chain entry naming the plugin alone runs, and one
// filter for each AS-SET a reference may name. Config load judges every
// reference against it. The filter reads which session the route came from, and
// the announced and the withdrawn NLRI; it answers a rejected prefix as a prefix
// remove, which needs no set declared (docs/plugin-development/protocol.md, "The
// Sets of a filter-update answer"). Both hold a peer back until its list is stored
// (answerPeerReady, readiness.go).
func filterDecls() []sdk.FilterDecl {
	reads := []string{fieldPrefix, fieldWithdrawn, fieldPeerName, fieldPeerGroup}
	return []sdk.FilterDecl{
		{Name: filterDefault, Direction: sdk.FilterImport, Reads: reads, OnError: sdk.OnErrorReject, PeersWait: true},
		{NamePattern: store.ReferenceASSetPattern, Direction: sdk.FilterImport, Reads: reads, OnError: sdk.OnErrorReject, PeersWait: true},
	}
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
			Name:     cmdShowIRR,
			Shape:    "tab",
			Columns:  irrEntryColumns,
			Instance: true,
			// One word after the command is a peer: `show bgp irr 192.0.2.1`
			// answers as `show bgp irr | limit peer 192.0.2.1`.
			DefaultSelector: limitKeyPeer,
			Examples: []sdk.CommandExampleDecl{
				{Command: cmdShowIRR, Summary: "Show which AS-SET filters each BGP session"},
				{Command: cmdShowIRR + " | status", Summary: "Show IRR filter health rollups and entries"},
				{Command: cmdShowIRR + " | summary", Summary: "Show concise IRR filter counts"},
				{Command: cmdShowIRR + " | prefixes | limit peer 192.0.2.1", Summary: "Show resolved IRR prefixes for one peer"},
				{Command: cmdShowIRR + " | limit asn 65001", Summary: "Show IRR filter status for one ASN"},
			},
		},
		{
			Name:     cmdShowIRRCheck,
			Shape:    "doc",
			Columns:  irrCheckColumns,
			Instance: true,
			Examples: []sdk.CommandExampleDecl{
				{Command: cmdShowIRRCheck + " 192.0.2.1 198.51.100.0/24", Summary: "Check whether a peer's IRR filter accepts a prefix"},
			},
		},
	}
}

// pipeDecls declares the pipe operations and aliases bgp-filter-irr owns on
// `show bgp irr`. Both registry.Registration (register.go) and sdk.Registration
// call this single helper so Stage 1 and the compiled registry agree.
func pipeDecls() []sdk.PipeDecl {
	return []sdk.PipeDecl{
		{
			Command:     cmdShowIRR,
			Name:        pipeOpStatus,
			Description: "Show IRR filter health rollups and enforcement status",
			Argument:    busKeywordNone,
		},
		{
			Command:     cmdShowIRR,
			Name:        pipeOpSummary,
			Description: "Show compact IRR filter counts",
			Argument:    busKeywordNone,
		},
		{
			Command:     cmdShowIRR,
			Name:        pipeOpLimit,
			Description: "Narrow IRR entries or prefix lists by ASN or peer",
			Argument:    "text",
			Keys:        []string{limitKeyASN, limitKeyPeer},
			// The dispatcher judges each value by its kind before the command
			// runs and hands the handler the canonical value (parseIRRLimits).
			KeyValues: []rpc.KeyValueDecl{
				{Key: limitKeyASN, Kind: valueKindNonzeroASNumber},
				{Key: limitKeyPeer, Kind: valueKindPeerSelector},
			},
		},
		{
			Command:     cmdShowIRR,
			Name:        pipeOpGet,
			Description: "Extract a nested branch or lazy IRR prefix list",
			Argument:    "text",
		},
		{
			Command:     cmdShowIRR,
			Name:        pipeOpDepth,
			Description: "Expand nested structures up to depth N",
			Argument:    "count",
		},
		{
			Command:     cmdShowIRR,
			Name:        pipeOpRecursive,
			Description: "Expand all nested structures including lazy IRR prefix lists",
			Argument:    busKeywordNone,
		},
		{
			Command:     cmdShowIRR,
			Name:        pipeOpPrefixes,
			Description: "Materialize resolved IRR prefix lists (narrow with | limit peer or | limit asn)",
			Expansion:   "get " + branchPrefixes,
		},
	}
}
