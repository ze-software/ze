// Design: docs/architecture/address-group-owner.md -- single-worker address-group owner lifecycle
// Related: datasets.go -- Step 9 store writes, notices, and clear tombstones
// Related: fetch.go -- hardened URL fetcher
// Related: dns_cache.go -- per-(group, name, family) DNS answer cache
// Related: schedule.go -- unified refresh and retry schedule

package addressgroup

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/component/resolve/dns"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

var logger = slogutil.LazyLogger("address-group")

const (
	// dnsResolveTimeout bounds one resolve:dns RPC call.
	dnsResolveTimeout = 30 * time.Second

	// clearBarrierCommand is the hidden firewall command that confirms table
	// withdrawal for a cleared sourced address-group.
	clearBarrierCommand = "request firewall address-group clear-barrier"
	clearBarrierTimeout = 30 * time.Second
)

// barrierCaller dispatches the hidden firewall clear-barrier command outside
// store locks (wired to sdk.Plugin.DispatchCommandArgs in production).
type barrierCaller interface {
	DispatchCommandArgs(ctx context.Context, command string, args []string, peer string) (status string, data json.RawMessage, err error)
}

// groupRuntimeStatus tracks in-memory outcome details for groups that have not
// yet persisted an active pointer (e.g. initial fetch failed).
type groupRuntimeStatus struct {
	lastOutcome   string
	lastError     string
	staleSince    time.Time
	unparsedLines int
	firstBadLine  string
}

// ownerView is the immutable snapshot published by the worker after each pass
// so `show policy address-group` and `answerDoctorCheck` never block on network I/O.
type ownerView struct {
	published bool
	rows      []showGroupRow
	findings  []sdk.DoctorCheckDiagnostic
}

// ownerRequest is one serialized command or restore fence executed on the
// single worker goroutine.
type ownerRequest struct {
	cutover bool
	run     func(ctx context.Context) commandAnswer
	reply   chan commandAnswer
}

type commandAnswer struct {
	status string
	data   any
	err    error
}

// owner runs the address-group plugin's single long-lived schedule worker.
// All mutations of cfg, pointers, datasets, lastStatus, problems, and schedule
// run exclusively on the worker goroutine; mu guards only the published view,
// config handoff, per-group cancel handles, and restore fencing state.
type owner struct {
	state   stateIO
	notices noticeSink
	resolve resolveFunc
	fetcher *urlFetcher
	barrier barrierCaller
	issues  issueReporter
	clock   func() time.Time

	dns     *dnsStore
	history *historyStore
	sched   *schedule
	dnsSch  dnsSchedule

	// Worker-owned state (touched only on run goroutine after start).
	cfg        ownerConfig
	pointers   map[string]policygroup.Pointer
	datasets   map[string]policygroup.Dataset
	lastStatus map[string]groupRuntimeStatus
	problems   map[string]runtimeProblem
	raisedProb map[string]string // subject -> code raised on report bus

	// Cross-goroutine handoff state guarded by mu.
	mu            sync.Mutex
	snapshotCfg   ownerConfig
	pendingConfig *ownerConfig
	view          ownerView
	workerStarted bool
	inFlight      map[string]context.CancelFunc // group -> cancel active fetch/resolve
	cancelSource  context.CancelFunc            // cancels any in-flight source I/O on restore fence
	privateStart  bool
	restore       *ownerRestore

	wake     chan struct{}
	requests chan ownerRequest
	stopCh   chan struct{}
	stopOnce sync.Once
	done     chan struct{}
}

func newOwner(state stateIO, notices noticeSink, resolve resolveFunc, barrier barrierCaller, issues issueReporter) *owner {
	sched := newSchedule(nil)
	o := &owner{
		state:      state,
		notices:    notices,
		resolve:    resolve,
		fetcher:    newURLFetcher(resolve, nil),
		barrier:    barrier,
		issues:     issues,
		clock:      time.Now,
		dns:        newDNSStore(state),
		history:    newHistoryStore(state),
		sched:      sched,
		dnsSch:     newDNSSchedule(sched),
		cfg:        defaultOwnerConfig(),
		pointers:   make(map[string]policygroup.Pointer),
		datasets:   make(map[string]policygroup.Dataset),
		lastStatus: make(map[string]groupRuntimeStatus),
		problems:   make(map[string]runtimeProblem),
		raisedProb: make(map[string]string),
		inFlight:   make(map[string]context.CancelFunc),
		wake:       make(chan struct{}, 1),
		requests:   make(chan ownerRequest, 8),
		stopCh:     make(chan struct{}),
		done:       make(chan struct{}),
	}
	o.dns.setIssues(issues)
	o.history.setIssues(issues)
	return o
}

// runAddressGroup is the plugin's registered RunEngine entry point.
func runAddressGroup(conn net.Conn) int {
	p := sdk.NewWithConn(policygroup.OwnerPlugin, conn)
	defer func() { _ = p.Close() }()

	o := newOwner(
		p,
		p,
		func(ctx context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
			return p.ResolveDNS(ctx, name, qtype)
		},
		p,
		p,
	)

	cfgTx := sdk.NewConfigTx(defaultOwnerConfig(),
		func(sections []sdk.ConfigSection) (ownerConfig, bool, error) {
			if transaction.HasFilterRestoreStartup(sections) {
				o.mu.Lock()
				o.privateStart = true
				o.mu.Unlock()
				return defaultOwnerConfig(), false, nil
			}
			cfg, err := parseOwnerConfig(sections)
			if err != nil {
				return ownerConfig{}, false, err
			}
			return cfg, true, nil
		},
		func(cfg ownerConfig) error {
			o.enqueueConfig(cfg)
			return nil
		},
	)
	cfgTx.Register(p)
	o.registerRestore(p, cfgTx)

	p.OnExecuteCommand(func(_, command string, args []string, _ string, pipe []sdk.PipeOperation) (string, any, error) {
		return o.handleCommand(command, args, pipe)
	})
	p.OnEnrichShow(o.enrichShow)
	p.OnDoctorCheck(o.answerDoctorCheck)

	p.OnStarted(func(ctx context.Context) error {
		o.start(ctx)
		return nil
	})

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	defer o.stop()

	if err := p.Run(ctx, &sdk.Registration{
		Commands:         commandDecls(),
		Pipes:            pipeDecls(),
		Enrichers:        []sdk.EnricherDecl{{Command: enrichCommand, Key: enrichKey}},
		WantsConfig:      []string{configPathSystem, policy.RootName},
		ConfigOperations: transaction.FilterRestoreOperations(policy.RootName),
		DoctorChecks:     []sdk.DoctorCheckDecl{runtimeDoctorCheckDecl},
		Sends:            addressGroupSends(),
		FailurePolicy:    sdk.FailureRestart,
	}); err != nil {
		logger().Error("address-group plugin failed", "error", err, "code", codeAddressGroupUnsaved)
		return 1
	}
	return 0
}

// start launches the single long-lived schedule worker goroutine once.
// MUST be called after the plugin handshake completes (OnStarted).
func (o *owner) start(ctx context.Context) {
	o.mu.Lock()
	if o.workerStarted {
		o.mu.Unlock()
		return
	}
	o.workerStarted = true
	o.mu.Unlock()
	go o.run(ctx)
}

// stop cancels the worker goroutine and waits for it to finish.
func (o *owner) stop() {
	o.stopOnce.Do(func() {
		o.cancelAllInFlight()
		close(o.stopCh)
		o.mu.Lock()
		started := o.workerStarted
		o.mu.Unlock()
		if started {
			<-o.done
		}
		o.fetcher.closeIdleConnections()
	})
}

func (o *owner) enqueueConfig(cfg ownerConfig) {
	o.mu.Lock()
	copyCfg := cfg
	o.pendingConfig = &copyCfg
	o.snapshotCfg = cfg
	o.mu.Unlock()
	o.poke()
}

func (o *owner) poke() {
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

func (o *owner) request(ctx context.Context, req ownerRequest) commandAnswer {
	req.reply = make(chan commandAnswer, 1)
	select {
	case o.requests <- req:
	case <-o.stopCh:
		return commandAnswer{status: statusError, err: errors.New("address-group plugin is stopping")}
	case <-ctx.Done():
		return commandAnswer{status: statusError, err: ctx.Err()}
	}
	select {
	case ans := <-req.reply:
		return ans
	case <-o.stopCh:
		return commandAnswer{status: statusError, err: errors.New("address-group plugin stopped")}
	case <-ctx.Done():
		return commandAnswer{status: statusError, err: ctx.Err()}
	}
}

// run is the owner's single long-lived worker goroutine. It loads stored state
// first (before any network fetch), publishes the initial view, then loops
// servicing config updates, operator commands, restore barriers, and the
// earliest due URL/DNS refresh unit.
func (o *owner) run(parentCtx context.Context) {
	defer close(o.done)

	workerCtx, cancelWorker := context.WithCancel(parentCtx)
	defer cancelWorker()

	o.absorbPendingConfig(workerCtx)
	o.loadStored(workerCtx)
	o.publishView(workerCtx)

	timer := time.NewTimer(time.Hour)
	stopTimer(timer)
	defer timer.Stop()

	for {
		o.absorbPendingConfig(workerCtx)

		if o.drainRequests(workerCtx) {
			o.publishView(workerCtx)
			continue
		}

		unit, due, found := o.sched.nextDue()
		if o.restoreHeld() {
			found = false
		}
		if !found {
			select {
			case <-o.wake:
			case req := <-o.requests:
				o.handleRequest(workerCtx, req)
				o.publishView(workerCtx)
			case <-o.stopCh:
				return
			case <-workerCtx.Done():
				return
			}
			continue
		}

		wait := max(due.Sub(o.clock()), 0)
		timer.Reset(wait)

		select {
		case <-timer.C:
			o.refreshDueUnit(workerCtx, unit)
			o.publishView(workerCtx)
		case <-o.wake:
			stopTimer(timer)
		case req := <-o.requests:
			stopTimer(timer)
			o.handleRequest(workerCtx, req)
			o.publishView(workerCtx)
		case <-o.stopCh:
			stopTimer(timer)
			return
		case <-workerCtx.Done():
			stopTimer(timer)
			return
		}
	}
}

func stopTimer(t *time.Timer) {
	if t.Stop() {
		return
	}
	select {
	case <-t.C:
	default:
	}
}

func (o *owner) drainRequests(ctx context.Context) bool {
	handled := false
	for {
		select {
		case req := <-o.requests:
			o.handleRequest(ctx, req)
			handled = true
		default:
			return handled
		}
	}
}

func (o *owner) handleRequest(ctx context.Context, req ownerRequest) {
	if !req.cutover && o.restoreHeld() {
		req.reply <- commandAnswer{status: statusError, err: errRestoreHoldingAddressGroup}
		return
	}
	req.reply <- req.run(ctx)
}

func (o *owner) absorbPendingConfig(ctx context.Context) {
	o.mu.Lock()
	pending := o.pendingConfig
	o.pendingConfig = nil
	o.mu.Unlock()
	if pending == nil {
		return
	}
	o.installConfig(ctx, *pending)
}

func (o *owner) installConfig(ctx context.Context, next ownerConfig) {
	prev := o.cfg
	if prev.equal(next) {
		return
	}

	// Cancel in-flight fetches for groups removed or whose source changed.
	nextByName := make(map[string]groupConfig, len(next.groups))
	for _, g := range next.groups {
		nextByName[g.Name] = g
	}
	for _, old := range prev.groups {
		updated, exists := nextByName[old.Name]
		if !exists || !updated.Source.Equal(old.Source) {
			o.cancelGroupInFlight(old.Name)
			o.sched.dropGroup(old.Name)
			// Changing a group's source identity releases any prior tombstone
			// pause for the old source so the new source fetches right away.
			if exists && !updated.Source.Equal(old.Source) {
				o.sched.resumeGroup(old.Name)
			}
		}
	}

	o.cfg = next
	o.mu.Lock()
	o.snapshotCfg = next
	o.mu.Unlock()

	o.dns.open(ctx, next.groups)
	o.rearmSchedule()
}

func (o *owner) rearmSchedule() {
	now := o.clock()
	o.sched.reset(o.cfg, o.urlNextDueFromStore, o.dns.expiry, now)
}

func (o *owner) urlNextDueFromStore(g groupConfig) (time.Time, bool) {
	ptr, ok := o.pointers[g.Name]
	if !ok {
		return time.Time{}, false
	}
	if ptr.Removed {
		return time.Time{}, false
	}
	if !ptr.Source.Equal(g.Source) {
		return time.Time{}, false
	}
	if _, hasDS := o.datasets[g.Name]; !hasDS {
		return time.Time{}, false
	}
	base := ptr.ValidatedAt
	if base.IsZero() {
		base = ptr.FetchedAt
	}
	if base.IsZero() {
		return time.Time{}, false
	}
	return base.Add(o.cfg.effectiveRefresh(g)), true
}

// refreshDueUnit runs one scheduled URL or DNS unit with panic recovery so a
// hostile upstream payload can never crash the owner process (R-6).
func (o *owner) refreshDueUnit(ctx context.Context, unit schedUnit) {
	g, ok := o.cfg.groupByName(unit.group)
	if !ok {
		o.sched.dropGroup(unit.group)
		return
	}
	if o.sched.isPaused(unit.group) {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			countOutcome(g.Source.Kind, outcomePanic)
			logger().Error("address-group: panic during refresh, keeping stored dataset",
				"group", g.Name, "source", g.Source.Kind, "panic", r, "stack", string(debug.Stack()),
				"code", codeAddressGroupFetchFailed, "fix", updateFix(g.Name))
			now := o.clock()
			if unit.kind == schedKindURL {
				o.sched.armURLFailure(g.Name, o.cfg.effectiveRetry(g), o.cfg.effectiveRefresh(g), now)
			} else {
				o.dnsSch.arm(unit.dnsKey(), 0, g.effectiveTTLFloor(), now)
			}
		}
	}()

	switch unit.kind {
	case schedKindUnspecified:
		return
	case schedKindURL:
		_, _ = o.refreshURLGroup(ctx, g)
	case schedKindDNS:
		_, _ = o.refreshDNSUnit(ctx, g, unit.dnsKey())
	}
}

// refreshURLGroup fetches, classifies, parses, validates, and stores one URL group.
func (o *owner) refreshURLGroup(ctx context.Context, g groupConfig) (changed bool, err error) {
	vals := o.validatorsFor(g)

	reqCtx, cancel := o.beginGroupWork(ctx, g.Name)
	defer cancel()

	resp := o.fetcher.fetch(reqCtx, g.URL, vals)
	now := o.clock()

	if o.restoreHeld() {
		return false, reqCtx.Err()
	}
	if reqCtx.Err() != nil {
		return false, reqCtx.Err()
	}

	if resp.revalidateMismatch {
		countOutcome(sourceKindURL, outcomeRevalidateMismatch)
	}

	if resp.err != nil {
		countOutcome(sourceKindURL, resp.outcome)
		o.recordURLFailure(ctx, g, resp.outcome, resp.err, now)
		o.sched.armURLFailure(g.Name, o.cfg.effectiveRetry(g), o.cfg.effectiveRefresh(g), now)
		return false, resp.err
	}

	if resp.notModified {
		countOutcome(sourceKindURL, outcomeUnchanged)
		if err := o.updatePointerMetadata(ctx, g, resp.etag, resp.lastModified, outcomeUnchanged, now); err != nil {
			o.sched.armURLFailure(g.Name, o.cfg.effectiveRetry(g), o.cfg.effectiveRefresh(g), now)
			return false, err
		}
		o.sched.armURLSuccess(g.Name, o.cfg.effectiveRefresh(g), now)
		return false, nil
	}

	parsed, parseErr := parseAddressList(g.Name, resp.body)
	if parseErr != nil {
		outcome := outcomeFailedEmpty
		if errors.Is(parseErr, errListOversize) {
			outcome = outcomeFailedOversize
		}
		countOutcome(sourceKindURL, outcome)
		o.recordURLFailure(ctx, g, outcome, parseErr, now)
		o.sched.armURLFailure(g.Name, o.cfg.effectiveRetry(g), o.cfg.effectiveRefresh(g), now)
		return false, parseErr
	}

	if parsed.unparsedLines > 0 {
		logger().Warn("address-group: skipped invalid lines in downloaded list",
			"group", g.Name, "url", g.URL,
			"unparsed-lines", parsed.unparsedLines, "first-bad-line", parsed.firstBadLine,
			"code", codeAddressGroupFetchFailed, "fix", updateFix(g.Name))
	}

	var rawFamilies uint8
	if len(parsed.ipv4) > 0 {
		rawFamilies |= policygroup.FamilyBitIPv4
	}
	if len(parsed.ipv6) > 0 {
		rawFamilies |= policygroup.FamilyBitIPv6
	}

	outcome := outcomeUpdated
	if resp.revalidateMismatch {
		outcome = outcomeRevalidateMismatch
	}
	meta := publishMeta{
		etag:          resp.etag,
		lastModified:  resp.lastModified,
		unparsedLines: parsed.unparsedLines,
		firstBadLine:  parsed.firstBadLine,
		outcome:       outcome,
		changeName:    g.URL,
		changeStatus:  outcome,
	}
	didChange, pubErr := o.publishDataset(ctx, g, parsed.ipv4, parsed.ipv6, rawFamilies, meta, now)
	if pubErr != nil {
		storeOutcome := outcomeFailedStore
		if errors.Is(pubErr, policygroup.ErrDatasetTooLarge) {
			storeOutcome = outcomeFailedOversize
		}
		countOutcome(sourceKindURL, storeOutcome)
		o.sched.armURLFailure(g.Name, o.cfg.effectiveRetry(g), o.cfg.effectiveRefresh(g), now)
		return false, pubErr
	}

	if didChange {
		countOutcome(sourceKindURL, outcomeUpdated)
	} else {
		countOutcome(sourceKindURL, outcomeUnchanged)
	}
	delete(o.lastStatus, g.Name)
	o.sched.armURLSuccess(g.Name, o.cfg.effectiveRefresh(g), now)
	return didChange, nil
}

func (o *owner) validatorsFor(g groupConfig) storedValidators {
	ptr, hasPtr := o.pointers[g.Name]
	// refuse-by-default: guards refreshURLGroup -- absent pointer means unconditional GET with no validators
	if !hasPtr {
		return storedValidators{}
	}
	if ptr.Removed {
		return storedValidators{}
	}
	if !ptr.Source.Equal(g.Source) {
		return storedValidators{}
	}
	// refuse-by-default: guards refreshURLGroup -- missing dataset means unconditional GET with no validators
	if _, hasDS := o.datasets[g.Name]; !hasDS {
		return storedValidators{}
	}
	return storedValidators{
		hasDataset:   true,
		etag:         ptr.ETag,
		lastModified: ptr.LastModified,
	}
}

// refreshDNSUnit resolves one DNS (group, name, family) unit via resolve:dns,
// persists the per-unit answer, and publishes the group's aggregated raw
// dataset when enforceable (including the final negative answer of a complete
// empty group).
func (o *owner) refreshDNSUnit(ctx context.Context, g groupConfig, key dnsNameKey) (changed bool, err error) {
	floor := g.effectiveTTLFloor()
	reqCtx, cancel := o.beginGroupWork(ctx, g.Name)
	defer cancel()

	lookupCtx, lookupCancel := context.WithTimeout(reqCtx, dnsResolveTimeout)
	defer lookupCancel()

	if o.resolve == nil {
		return false, errors.New("address-group: DNS resolver is not wired")
	}
	records, ttl, statusText, resolveErr := o.resolve(lookupCtx, key.name, key.family.qtype)
	now := o.clock()

	if o.restoreHeld() {
		return false, reqCtx.Err()
	}
	if reqCtx.Err() != nil {
		return false, reqCtx.Err()
	}

	previous, seen := o.dns.get(key)

	if resolveErr != nil {
		countOutcome(sourceKindDNS, outcomeFailedTransport)
		o.dnsSch.arm(key, 0, floor, now)
		o.markDNSFailing(ctx, g, key, previous, seen, dns.StatusUnspecified, now)
		o.recordProblem(g.Name, codeAddressGroupFetchFailed, resolveErr, updateFix(g.Name))
		logger().Warn("address-group: DNS lookup failed, keeping last good answer",
			"group", g.Name, "name", key.name, "family", key.family.label, "error", resolveErr,
			"code", codeAddressGroupFetchFailed, "fix", updateFix(g.Name))
		return false, resolveErr
	}

	status := dns.ParseStatus(statusText)
	if !status.Authoritative() {
		var tb textbuf.Buffer
		nonAuthErr := errors.New(tb.Str("address-group: ").Str(key.name).Byte(' ').Str(key.family.label).Str(" answered ").Str(status.String()).String())
		countOutcome(sourceKindDNS, outcomeFailedStatus)
		o.dnsSch.arm(key, ttl, floor, now)
		o.markDNSFailing(ctx, g, key, previous, seen, status, now)
		o.recordProblem(g.Name, codeAddressGroupFetchFailed, nonAuthErr, updateFix(g.Name))
		logger().Warn("address-group: DNS server returned non-authoritative status, keeping last good answer",
			"group", g.Name, "name", key.name, "family", key.family.label, "status", status.String(),
			"code", codeAddressGroupFetchFailed, "fix", updateFix(g.Name))
		return false, nonAuthErr
	}

	var addresses []string
	if status == dns.StatusSuccess {
		var truncated bool
		addresses, truncated = addressesFromRecords(records, key.family)
		if truncated {
			logger().Warn("address-group: DNS answer exceeded per-name address cap, dropping excess addresses",
				"group", g.Name, "name", key.name, "family", key.family.label,
				"answered", len(records), "cap", maxAddressesPerName,
				"code", codeAddressGroupOversize, "fix", updateFix(g.Name))
		}
	}

	due := o.dnsSch.arm(key, ttl, floor, now)
	answered := resolvedName{
		Addresses:  addresses,
		ResolvedAt: now.UTC().Truncate(time.Second),
		Status:     status.String(),
		ExpiresAt:  due.UTC().Truncate(time.Second),
	}

	addressesChanged := !sameStrings(previous.Addresses, addresses)
	if !addressesChanged && seen && !previous.failing() {
		answered.ResolvedAt = previous.ResolvedAt
	}

	if writeErr := o.dns.put(ctx, key, answered, now); writeErr != nil {
		countOutcome(sourceKindDNS, outcomeFailedStore)
		logger().Warn("address-group: DNS answer could not be saved; previous answer stays enforced",
			"group", g.Name, "name", key.name, "family", key.family.label, "error", writeErr,
			"code", codeAddressGroupUnsaved, "fix", updateFix(g.Name))
		return false, writeErr
	}

	outcome := outcomeUnchanged
	if addressesChanged {
		if status == dns.StatusNameError {
			outcome = outcomeNXDomain
		} else {
			outcome = outcomeUpdated
		}
	}
	countOutcome(sourceKindDNS, outcome)

	v4, v6, rawFamilies, enforceable := o.dns.groupPrefixes(g)
	// refuse-by-default: guards refreshGroupNow -- partial DNS group waits until every unit has answered before publishing
	if !enforceable {
		return addressesChanged, nil
	}

	meta := publishMeta{
		outcome:      outcome,
		changeName:   key.name,
		changeFamily: key.family.label,
		changeStatus: status.String(),
		changeOld:    nonNilStrings(previous.Addresses),
		changeNew:    nonNilStrings(addresses),
	}
	didPublish, pubErr := o.publishDataset(ctx, g, v4, v6, rawFamilies, meta, now)
	if pubErr != nil {
		return false, pubErr
	}
	return didPublish || addressesChanged, nil
}

func (o *owner) markDNSFailing(ctx context.Context, g groupConfig, key dnsNameKey, previous resolvedName, seen bool, status dns.Status, now time.Time) {
	if !seen {
		return
	}
	if previous.failing() {
		return
	}
	if status == dns.StatusUnspecified {
		previous.Status = savedOutageWithoutReply
	} else {
		previous.Status = status.String()
	}
	previous.FailingSince = now.UTC().Truncate(time.Second)
	if err := o.dns.put(ctx, key, previous, now); err != nil {
		logger().Warn("address-group: DNS outage marker could not be saved",
			"group", g.Name, "name", key.name, "family", key.family.label, "error", err,
			"code", codeAddressGroupUnsaved, "fix", updateFix(g.Name))
	}
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

// refreshGroupNow executes an explicit `update policy address-group <name>` on
// the worker goroutine, lifting any clear pause and refreshing immediately.
func (o *owner) refreshGroupNow(ctx context.Context, groupName string) (changed int, err error) {
	g, ok := o.cfg.groupByName(groupName)
	if !ok {
		return 0, unknownGroupError(o.cfg, groupName)
	}
	o.sched.resumeGroup(g.Name)

	switch g.Source.Kind {
	case sourceKindURL:
		didChange, fetchErr := o.refreshURLGroup(ctx, g)
		if didChange {
			changed = 1
		}
		return changed, fetchErr
	case sourceKindDNS:
		if len(g.DNSNames) == 0 {
			var tb, fixBuf textbuf.Buffer
			return 0, opererr.New(
				tb.Str("policy address-group ").Str(g.Name).Str(" has no DNS names configured").String(),
				"A DNS-sourced address group requires at least one DNS name to refresh.",
				fixBuf.Str("set policy address-group ").Str(g.Name).Str(" dns [ example.net ]").String(),
			)
		}
		var firstErr error
		for _, name := range g.DNSNames {
			for _, fam := range dnsFamilies {
				key := dnsNameKey{group: g.Name, name: name, family: fam}
				didChange, resErr := o.refreshDNSUnit(ctx, g, key)
				if resErr != nil && firstErr == nil {
					firstErr = resErr
				}
				if didChange {
					changed++
				}
			}
		}
		return changed, firstErr
	default:
		var tb textbuf.Buffer
		return 0, opererr.New(
			tb.Str("policy address-group ").Str(g.Name).Str(" uses unsupported source ").Str(g.Source.Kind).String(),
			"Only url and dns address groups can be updated.",
			cmdShowAddressGroup,
		)
	}
}

// beginGroupWork registers a cancelable context for groupName so clear,
// config removal, shutdown, or restore fencing can cancel in-flight network I/O.
func (o *owner) beginGroupWork(ctx context.Context, groupName string) (context.Context, context.CancelFunc) {
	workCtx, cancel := context.WithCancel(ctx)
	o.mu.Lock()
	if o.restoreHeldLocked() {
		cancel()
	} else {
		o.inFlight[groupName] = cancel
		o.cancelSource = cancel
	}
	o.mu.Unlock()
	return workCtx, func() {
		o.mu.Lock()
		delete(o.inFlight, groupName)
		o.cancelSource = nil
		o.mu.Unlock()
		cancel()
	}
}

func (o *owner) cancelGroupInFlight(groupName string) {
	o.mu.Lock()
	cancel := o.inFlight[groupName]
	delete(o.inFlight, groupName)
	o.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (o *owner) cancelAllInFlight() {
	o.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(o.inFlight)+1)
	for name, cancel := range o.inFlight {
		cancels = append(cancels, cancel)
		delete(o.inFlight, name)
	}
	if o.cancelSource != nil {
		cancels = append(cancels, o.cancelSource)
		o.cancelSource = nil
	}
	o.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

func (o *owner) recordProblem(subject, code string, err error, fix string) {
	now := o.clock()
	if prev, ok := o.problems[subject]; ok && prev.code == code {
		prev.err = err
		prev.fix = fix
		o.problems[subject] = prev
		return
	}
	o.problems[subject] = runtimeProblem{
		code:  code,
		since: now,
		err:   err,
		fix:   fix,
	}
	if o.issues == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), issueReportTimeout)
	defer cancel()
	trimmedSubject := cutAtRune(subject, rpc.ReportSubjectMax)
	if prevCode, hadRaised := o.raisedProb[subject]; hadRaised && prevCode != code {
		_ = o.issues.ClearIssue(ctx, prevCode, trimmedSubject) //nolint:errcheck // best-effort clear before raising replacement code
		delete(o.raisedProb, subject)
	}
	var msg textbuf.Buffer
	msg.Str("address-group: ").Str(subject).Str(": ").Err(err)
	if raiseErr := o.issues.RaiseIssue(ctx, sdk.Issue{
		Severity: rpc.ReportWarning,
		Code:     code,
		Subject:  trimmedSubject,
		Message:  cutAtRune(msg.String(), rpc.ReportMessageMax),
		Fix:      fix,
	}); raiseErr == nil {
		o.raisedProb[subject] = code
	}
}

func (o *owner) clearProblem(subject, code string) {
	prob, ok := o.problems[subject]
	if ok && (code == "" || prob.code == code) {
		delete(o.problems, subject)
	}
	raisedCode, wasRaised := o.raisedProb[subject]
	if !wasRaised {
		return
	}
	if code != "" && raisedCode != code {
		return
	}
	if o.issues != nil {
		ctx, cancel := context.WithTimeout(context.Background(), issueReportTimeout)
		defer cancel()
		_ = o.issues.ClearIssue(ctx, raisedCode, cutAtRune(subject, rpc.ReportSubjectMax)) //nolint:errcheck // best-effort clear
	}
	delete(o.raisedProb, subject)
}

func (o *owner) clearGroupProblems(group string) {
	o.clearProblem(group, "")
	o.clearProblem(policygroup.PointerKey(group), "")
}

// publishView rebuilds the immutable snapshot read by show and doctor callbacks.
func (o *owner) publishView(ctx context.Context) {
	now := o.clock()
	rows := make([]showGroupRow, 0, len(o.cfg.groups))
	for _, g := range o.cfg.groups {
		rows = append(rows, o.buildShowRow(ctx, g, now))
	}
	slices.SortFunc(rows, func(a, b showGroupRow) int {
		if a.Name < b.Name {
			return -1
		}
		if a.Name > b.Name {
			return 1
		}
		return 0
	})
	findings := o.buildRuntimeFindings()
	o.mu.Lock()
	o.view = ownerView{
		published: true,
		rows:      rows,
		findings:  findings,
	}
	o.mu.Unlock()
}
