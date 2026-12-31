// Design: docs/architecture/firewall/README.md -- Runtime consumer of sourced policy address-group datasets
// Related: sourced_group.go -- interval-level lowering and mixed live list merging
// Related: sourced_doctor.go -- runtime doctor check and report-bus warnings
// Related: applied_destinations.go -- read-only applied destination snapshot and commands
// Related: sourced_restore.go -- live configuration restore fencing for sourced tables

package firewall

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// sourcedNoticeGenerationsMax bounds queued notice generations between two
	// passes; exceeding it forces a full re-read of all referenced pointers.
	sourcedNoticeGenerationsMax = 4096

	// retryBackoffInitial and retryBackoffMax bound automatic retry backoff
	// when a sourced-group refresh fails to read, lower, validate, or apply.
	retryBackoffInitial = 1 * time.Second
	retryBackoffMax     = 60 * time.Second
)

type sourcedPassReq struct {
	readAll      bool
	forceReapply bool
	groups       map[string]struct{}
	generations  []uint32
}

type sourcedGroupReadOutcome struct {
	unchanged bool
	notStored bool
	stored    policygroup.StoredDataset
	err       error
}

type sourcedSnapshot struct {
	cfg                   *firewallConfig
	enforcedDatasets      map[string]policygroup.StoredDataset
	enforcedSourcedTables map[string]Table
	heldTables            map[string][]string
	unreadableGroups      map[string]string
	applyErrors           map[string]string
	destTermsByTable      map[string][]AppliedDestTerm
	appliedGen            uint32
}

// sourcedReader follows address-group/dataset-stored notices on one long-lived
// worker goroutine, reads verified datasets from the daemon state store under
// firewall's read-only grant, re-lowers affected firewall tables, reconciles
// them via applyEngineTables, and serves clear-barrier, doctor, and
// applied-destination queries.
//
// Lifecycle: newSourcedReader builds it; setInitialConfig records Stage 2
// config without reading state; bind attaches the SDK state reader in
// OnStarted; run is its one long-lived worker stopped by canceling its context.
// Safe for concurrent use.
type sourcedReader struct {
	log          *slog.Logger
	retryInitial time.Duration
	retryMax     time.Duration

	wake chan struct{}

	// mu guards queued notice state read by the worker.
	mu          sync.Mutex
	readAll     bool
	reapply     bool
	groups      map[string]struct{}
	generations []uint32

	// passMu serializes every state-reading and table-applying pass: initial
	// reconcile, notice passes, clear-barrier calls, live reload installs, and
	// live restore cutover.
	passMu sync.Mutex

	// stateMu guards runtime snapshots read concurrently by doctor checks and
	// `show firewall applied-destinations`. Never held across StateGet or ApplyAll.
	stateMu               sync.RWMutex
	state                 policygroup.StateReader
	reporter              issueReporter
	cfg                   *firewallConfig
	enforcedDatasets      map[string]policygroup.StoredDataset
	enforcedSourcedTables map[string]Table
	heldTables            map[string][]string
	unreadableGroups      map[string]string
	applyErrors           map[string]string
	destTermsByTable      map[string][]AppliedDestTerm
	appliedGen            uint32
	restoreFenced         bool

	// retryBackoff is owned by the worker goroutine under passMu.
	retryBackoff time.Duration

	// issueMu guards the report-bus reconciliation ledger (sourced_doctor.go).
	issueMu      sync.Mutex
	raisedIssues map[sourcedIssueKey]sourcedIssueEntry

	// restore holds staged live-restore state (sourced_restore.go).
	restore *sourcedRestore

	// workerMu guards the single worker goroutine lifecycle.
	workerMu     sync.Mutex
	workerCancel context.CancelFunc
	workerDone   chan struct{}
}

func newSourcedReader(log *slog.Logger) *sourcedReader {
	if log == nil {
		log = slogutil.DiscardLogger()
	}
	return &sourcedReader{
		log:                   log,
		retryInitial:          retryBackoffInitial,
		retryMax:              retryBackoffMax,
		wake:                  make(chan struct{}, 1),
		groups:                make(map[string]struct{}),
		enforcedDatasets:      make(map[string]policygroup.StoredDataset),
		enforcedSourcedTables: make(map[string]Table),
		heldTables:            make(map[string][]string),
		unreadableGroups:      make(map[string]string),
		applyErrors:           make(map[string]string),
		destTermsByTable:      make(map[string][]AppliedDestTerm),
		raisedIssues:          make(map[sourcedIssueKey]sourcedIssueEntry),
	}
}

func (r *sourcedReader) bind(state policygroup.StateReader, reporter issueReporter) {
	r.stateMu.Lock()
	r.state = state
	r.reporter = reporter
	r.stateMu.Unlock()
}

func (r *sourcedReader) isBound() bool {
	r.stateMu.RLock()
	bound := r.state != nil
	r.stateMu.RUnlock()
	return bound
}

func (r *sourcedReader) stateReader() policygroup.StateReader {
	r.stateMu.RLock()
	sr := r.state
	r.stateMu.RUnlock()
	return sr
}

// setInitialConfig records the Step A (OnConfigure) configuration without
// making any state RPC calls.
func (r *sourcedReader) setInitialConfig(cfg *firewallConfig) {
	r.stateMu.Lock()
	r.cfg = cfg
	r.stateMu.Unlock()
}

// onNotice enqueues an address-group:dataset-stored event payload for the
// worker goroutine. Never blocks and never reads state on the caller goroutine.
func (r *sourcedReader) onNotice(event string) {
	decoded, err := policygroup.DecodeDatasetNotice(event)
	r.mu.Lock()
	switch {
	case err != nil:
		r.readAll = true
	case len(r.generations) >= sourcedNoticeGenerationsMax:
		r.readAll = true
	default:
		r.groups[decoded.Group] = struct{}{}
		r.generations = append(r.generations, decoded.Generation)
	}
	r.mu.Unlock()
	if err != nil {
		r.log.Warn("firewall: unreadable address-group dataset notice, reading all referenced pointers",
			"code", codeSourcedGroupUnreadable, "error", err, "fix", "show policy address-group")
	}
	r.poke()
}

func (r *sourcedReader) requestReadAll() {
	r.mu.Lock()
	r.readAll = true
	r.mu.Unlock()
	r.poke()
}

func (r *sourcedReader) poke() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *sourcedReader) takeQueued() sourcedPassReq {
	r.mu.Lock()
	defer r.mu.Unlock()
	req := sourcedPassReq{
		readAll:      r.readAll,
		forceReapply: r.reapply,
		groups:       r.groups,
		generations:  r.generations,
	}
	r.readAll = false
	r.reapply = false
	r.groups = make(map[string]struct{})
	r.generations = nil
	return req
}

// start launches the single long-lived worker goroutine if it has not already
// been started. Call stop before process shutdown to wait for it to exit.
func (r *sourcedReader) start() {
	r.workerMu.Lock()
	defer r.workerMu.Unlock()
	if r.workerDone != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	r.workerCancel = cancel
	r.workerDone = done
	go r.runWorker(ctx, done)
}

// stop cancels the worker goroutine and waits for it to finish. Safe to call
// even if start was never called.
func (r *sourcedReader) stop() {
	r.workerMu.Lock()
	cancel := r.workerCancel
	done := r.workerDone
	r.workerCancel = nil
	r.workerDone = nil
	r.workerMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

func (r *sourcedReader) runWorker(ctx context.Context, done chan struct{}) {
	defer close(done)
	r.run(ctx)
}

// run is the single long-lived worker goroutine that follows notices and
// retries failed sourced-group reconciles with exponential backoff. It returns
// only when ctx is canceled.
func (r *sourcedReader) run(ctx context.Context) {
	timer := time.NewTimer(r.retryInitial)
	timer.Stop()
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-r.wake:
		case <-timer.C:
			r.mu.Lock()
			r.readAll = true
			r.mu.Unlock()
		}

		req := r.takeQueued()
		hasErr := r.executePass(ctx, req)
		if hasErr {
			delay := r.nextBackoff()
			timer.Reset(delay)
			continue
		}
		r.resetBackoff()
		timer.Stop()
	}
}

func (r *sourcedReader) nextBackoff() time.Duration {
	r.passMu.Lock()
	defer r.passMu.Unlock()
	if r.retryBackoff <= 0 {
		r.retryBackoff = r.retryInitial
		return r.retryBackoff
	}
	next := min(r.retryBackoff*2, r.retryMax)
	r.retryBackoff = next
	return r.retryBackoff
}

func (r *sourcedReader) resetBackoff() {
	r.passMu.Lock()
	r.retryBackoff = 0
	r.passMu.Unlock()
}

// reconcileInitial performs Step B of startup inside OnStarted: reads every
// sourced group's pointer and dataset from the daemon store, lowers ready
// tables, holds back pending tables with loud diagnostics, and reconciles via
// ApplyAll.
func (r *sourcedReader) reconcileInitial(ctx context.Context) bool {
	r.stateMu.RLock()
	cfg := r.cfg
	r.stateMu.RUnlock()
	if cfg == nil {
		return false
	}
	if len(cfg.SourcedTables) == 0 {
		return false
	}
	hasErr := r.executePass(ctx, sourcedPassReq{readAll: true, forceReapply: true})
	if hasErr {
		r.poke()
	}
	return hasErr
}

// verifyCandidate validates a live candidate reload against the daemon state
// store with zero network I/O (AC-12, AC-27). Every referenced sourced group
// must hold an active stored dataset matching the candidate's SourceIdentity,
// and the lowered tables must pass validation and backend verification.
func (r *sourcedReader) verifyCandidate(ctx context.Context, cfg *firewallConfig) (map[string]policygroup.StoredDataset, *ParsedFirewallConfig, error) {
	if len(cfg.AllSourcedGroups) == 0 {
		return nil, nil, nil
	}
	state := r.stateReader()
	if state == nil {
		return nil, nil, nil
	}

	datasets := make(map[string]policygroup.StoredDataset, len(cfg.AllSourcedGroups))
	for _, group := range cfg.AllSourcedGroups {
		expectedID, ok := cfg.SourcedIdentities[group]
		if !ok {
			return nil, nil, missingSourcedDatasetError(group)
		}
		stored, err := readVerifiedGroupForCandidate(ctx, state, group, expectedID)
		if err != nil {
			return nil, nil, err
		}
		datasets[group] = stored
	}

	parsed, err := ParseFirewallConfigWithDatasets(cfg.RawData, cfg.policyLookup(), sourcedDatasetMap(datasets))
	if err != nil {
		return nil, nil, err
	}
	candidate := *cfg
	candidate.Tables = attachTopologyToTables(parsed.Tables, cfg.Topology)
	if err := validateConfiguredFirewallTables(&candidate); err != nil {
		return nil, nil, err
	}
	if err := RunVerifier(candidate.Backend, candidate.desiredTables()); err != nil {
		return nil, nil, err
	}
	return datasets, parsed, nil
}

func readVerifiedGroupForCandidate(ctx context.Context, state policygroup.StateReader, group string, want policygroup.SourceIdentity) (policygroup.StoredDataset, error) {
	ptr, err := policygroup.ReadPointer(ctx, state, group)
	if errors.Is(err, policygroup.ErrNotStored) {
		return policygroup.StoredDataset{}, sourcedGroupNotStoredError(group)
	}
	if err != nil {
		return policygroup.StoredDataset{}, sourcedGroupUnreadableError(group, err)
	}
	if !policygroup.PointerMatchesSource(group, &ptr, want, policygroup.MatchModeStrict) {
		return policygroup.StoredDataset{}, sourcedGroupSourceChangedError(group)
	}
	stored, err := policygroup.ReadDataset(ctx, state, group, &ptr)
	if errors.Is(err, policygroup.ErrNotStored) {
		return policygroup.StoredDataset{}, sourcedGroupNotStoredError(group)
	}
	if err != nil {
		return policygroup.StoredDataset{}, sourcedGroupUnreadableError(group, err)
	}
	if !policygroup.PointerMatchesSource(group, &stored.Pointer, want, policygroup.MatchModeStrict) {
		return policygroup.StoredDataset{}, sourcedGroupSourceChangedError(group)
	}
	return stored, nil
}

// applyAndInstallVerifiedConfig serializes the apply of a live reload and the
// sourcedReader snapshot installation under r.passMu so a concurrent notice pass
// cannot overwrite the reloaded config in the kernel or table registry.
//
// After an error the registry and the reader are as they were before the call, so
// the next reconcile of any owner does not bring the refused tables in, and the
// caller has nothing to restore in either. The error says what the dataplane holds
// (Backend.Apply).
func (r *sourcedReader) applyAndInstallVerifiedConfig(ctx context.Context, cfg *firewallConfig) (sourcedSnapshot, error) {
	r.passMu.Lock()
	defer r.passMu.Unlock()

	if err := registerConfigTables(cfg); err != nil {
		return sourcedSnapshot{}, err
	}
	snap := r.installVerifiedConfigLocked(ctx, cfg)
	if len(cfg.AllSourcedGroups) > 0 {
		// cfg holds the datasets that the verify read. A notice pass can have
		// enforced a newer one since, and its notice does not come again.
		r.requestReadAll()
	}
	return snap, nil
}

// rollbackAndRestoreSnapshot serializes the apply of a reload rollback and the
// sourcedReader snapshot restoration under r.passMu so a concurrent notice pass
// cannot interleave with the rolled-back ruleset.
//
// The registry and the reader go back also when the apply fails, and the caller MUST
// call it also when the previous backend did not load: the config rolled back is not
// the running one, and neither the next reconcile nor a later notice pass may bring its
// tables in. Only a filter restore that decides these tables keeps the registry as it is.
func (r *sourcedReader) rollbackAndRestoreSnapshot(ctx context.Context, previous *firewallConfig, snap sourcedSnapshot) error {
	r.passMu.Lock()
	defer r.passMu.Unlock()

	prevTables := assembleDesiredFirewallTables(previous.StaticTables, snap.enforcedSourcedTables)
	isConfigApply := previous.Configured || len(prevTables) > 0
	err := applyEngineTables(prevTables, previous.HelperTables, previous.VRFConntrackTables, previous.Helpers, keepAlways, isConfigApply)
	r.restoreSnapshotLocked(ctx, snap)
	return err
}

func (r *sourcedReader) installVerifiedConfigLocked(ctx context.Context, cfg *firewallConfig) sourcedSnapshot {
	prev := r.captureSnapshot()

	nextDatasets := make(map[string]policygroup.StoredDataset, len(cfg.VerifiedDatasets))
	maps.Copy(nextDatasets, cfg.VerifiedDatasets)

	nextSourcedTables := make(map[string]Table, len(cfg.SourcedByTable))
	maps.Copy(nextSourcedTables, cfg.SourcedByTable)

	nextDestTerms := make(map[string][]AppliedDestTerm, len(cfg.DestTermsByTable))
	for k, v := range cfg.DestTermsByTable {
		nextDestTerms[k] = slices.Clone(v)
	}

	nextGen := prev.appliedGen
	for k := range nextDatasets {
		if gen := nextDatasets[k].Pointer.Generation; gen > nextGen {
			nextGen = gen
		}
	}

	r.stateMu.Lock()
	r.cfg = cfg
	r.enforcedDatasets = nextDatasets
	r.enforcedSourcedTables = nextSourcedTables
	r.heldTables = make(map[string][]string)
	r.unreadableGroups = make(map[string]string)
	r.applyErrors = make(map[string]string)
	r.destTermsByTable = nextDestTerms
	r.appliedGen = nextGen
	r.stateMu.Unlock()

	r.syncReportIssues(ctx)
	return prev
}

func (r *sourcedReader) restoreSnapshotLocked(ctx context.Context, snap sourcedSnapshot) {
	r.stateMu.Lock()
	r.cfg = snap.cfg
	r.enforcedDatasets = snap.enforcedDatasets
	r.enforcedSourcedTables = snap.enforcedSourcedTables
	r.heldTables = snap.heldTables
	r.unreadableGroups = snap.unreadableGroups
	r.applyErrors = snap.applyErrors
	r.destTermsByTable = snap.destTermsByTable
	r.appliedGen = snap.appliedGen
	r.stateMu.Unlock()

	r.syncReportIssues(ctx)
}

func (r *sourcedReader) captureSnapshot() sourcedSnapshot {
	r.stateMu.RLock()
	defer r.stateMu.RUnlock()

	snap := sourcedSnapshot{
		cfg:                   r.cfg,
		enforcedDatasets:      maps.Clone(r.enforcedDatasets),
		enforcedSourcedTables: maps.Clone(r.enforcedSourcedTables),
		heldTables:            make(map[string][]string, len(r.heldTables)),
		unreadableGroups:      maps.Clone(r.unreadableGroups),
		applyErrors:           maps.Clone(r.applyErrors),
		destTermsByTable:      make(map[string][]AppliedDestTerm, len(r.destTermsByTable)),
		appliedGen:            r.appliedGen,
	}
	for k, v := range r.heldTables {
		snap.heldTables[k] = slices.Clone(v)
	}
	for k, v := range r.destTermsByTable {
		snap.destTermsByTable[k] = slices.Clone(v)
	}
	return snap
}

func (r *sourcedReader) appliedGeneration() uint32 {
	r.stateMu.RLock()
	gen := r.appliedGen
	r.stateMu.RUnlock()
	return gen
}

func (r *sourcedReader) executePass(ctx context.Context, req sourcedPassReq) bool {
	r.passMu.Lock()
	defer r.passMu.Unlock()
	hasErr, _ := r.runPassLocked(ctx, req)
	return hasErr
}

// runPassLocked executes one complete read-lower-apply reconcile pass. Caller
// MUST hold r.passMu. Returns hasErr when any read, lowering, validation, or
// apply error occurred (so appliedGen does not advance and backoff retry arms)
// and applyErr for synchronous callers such as clear-barrier.
func (r *sourcedReader) runPassLocked(ctx context.Context, req sourcedPassReq) (hasErr bool, applyErr error) {
	r.stateMu.RLock()
	state := r.state
	cfg := r.cfg
	fenced := r.restoreFenced
	appliedGen := r.appliedGen
	enforcedCopy := maps.Clone(r.enforcedDatasets)
	prevTables := maps.Clone(r.enforcedSourcedTables)
	prevHeld := make(map[string][]string, len(r.heldTables))
	for k, v := range r.heldTables {
		prevHeld[k] = slices.Clone(v)
	}
	prevUnreadable := maps.Clone(r.unreadableGroups)
	prevApplyErrs := maps.Clone(r.applyErrors)
	prevDestTerms := make(map[string][]AppliedDestTerm, len(r.destTermsByTable))
	for k, v := range r.destTermsByTable {
		prevDestTerms[k] = slices.Clone(v)
	}
	r.stateMu.RUnlock()

	if fenced {
		return false, nil
	}
	if state == nil {
		return false, nil
	}
	if cfg == nil {
		return false, nil
	}
	if len(cfg.SourcedTables) == 0 {
		return false, nil
	}

	readAll := req.readAll
	var maxNoticeGen uint32
	if len(req.generations) > 0 {
		sortedGens := slices.Clone(req.generations)
		slices.Sort(sortedGens)
		seen := appliedGen
		for _, g := range sortedGens {
			if g > seen+1 {
				readAll = true
			}
			if g > seen {
				seen = g
			}
		}
		maxNoticeGen = sortedGens[len(sortedGens)-1]
	}

	targetGroups := selectTargetGroups(cfg, readAll, req.groups, prevHeld, prevUnreadable, prevApplyErrs)
	if len(targetGroups) == 0 {
		if !req.forceReapply {
			return false, nil
		}
	}

	outcomes, observedGen, genReadErr := r.readGroupsStable(ctx, state, cfg, targetGroups, enforcedCopy)
	if genReadErr != nil {
		hasErr = true
		r.log.Warn("firewall: failed to read address-group generation counter; retrying",
			"code", codeSourcedGroupUnreadable, "error", genReadErr, "fix", "show policy address-group")
	}
	if maxNoticeGen > observedGen {
		observedGen = maxNoticeGen
	}

	// Build candidate dataset view and record per-group read outcomes without
	// mutating enforcedCopy yet.
	candidateDatasets := maps.Clone(enforcedCopy)
	nextUnreadable := maps.Clone(prevUnreadable)
	changedGroups := make(map[string]struct{})
	notStoredGroups := make(map[string]struct{})
	failedReadGroups := make(map[string]string)

	for _, group := range targetGroups {
		out := outcomes[group]
		switch {
		case out.err != nil:
			hasErr = true
			failedReadGroups[group] = out.err.Error()
			nextUnreadable[group] = out.err.Error()
			r.log.Warn("firewall: stored sourced address-group dataset is unreadable; keeping previously enforced rules",
				"group", group, "error", out.err, "code", codeSourcedGroupUnreadable, "fix", unreadableGroupFix(group))
		case out.notStored:
			delete(nextUnreadable, group)
			notStoredGroups[group] = struct{}{}
			if _, had := candidateDatasets[group]; had {
				delete(candidateDatasets, group)
				changedGroups[group] = struct{}{}
			}
		case out.unchanged:
			delete(nextUnreadable, group)
			candidateDatasets[group] = out.stored
			if out.stored.Pointer.Generation > observedGen {
				observedGen = out.stored.Pointer.Generation
			}
		default:
			delete(nextUnreadable, group)
			candidateDatasets[group] = out.stored
			changedGroups[group] = struct{}{}
			if out.stored.Pointer.Generation > observedGen {
				observedGen = out.stored.Pointer.Generation
			}
		}
	}

	nextTables := maps.Clone(prevTables)
	nextHeld := maps.Clone(prevHeld)
	nextApplyErrs := maps.Clone(prevApplyErrs)
	nextDestTerms := maps.Clone(prevDestTerms)

	needsApply := req.forceReapply
	lookup := cfg.policyLookup()

	for _, meta := range cfg.SourcedTables {
		if !tableNeedsEvaluation(meta, changedGroups, notStoredGroups, failedReadGroups, prevHeld, prevApplyErrs, req.forceReapply) {
			continue
		}

		// Check if any group of this table had an unreadable read failure.
		var tableReadErr string
		for _, g := range meta.SourcedGroups {
			if msg, bad := failedReadGroups[g]; bad {
				tableReadErr = msg
				break
			}
		}
		if tableReadErr != "" {
			// Keep previously enforced table untouched on read error; on cold
			// start with no enforced table, leave it out of nextTables.
			if _, hadEnforced := prevTables[meta.BareName]; !hadEnforced {
				delete(nextTables, meta.BareName)
				delete(nextDestTerms, meta.BareName)
			}
			continue
		}

		// Collect any missing / notStored groups for this table.
		var missing []string
		for _, g := range meta.SourcedGroups {
			if _, ok := candidateDatasets[g]; !ok {
				missing = append(missing, g)
			}
		}
		if len(missing) > 0 {
			if _, hadEnforced := nextTables[meta.BareName]; hadEnforced {
				delete(nextTables, meta.BareName)
				delete(nextDestTerms, meta.BareName)
				needsApply = true
			}
			nextHeld[meta.BareName] = missing
			delete(nextApplyErrs, meta.BareName)
			r.log.Warn("firewall: table held back because sourced policy address-group has no stored members yet",
				"table", meta.BareName, "groups", missing, "code", codeSourcedGroupPending, "fix", pendingTableFix(missing, cfg.SourcedIdentities))
			continue
		}

		// All groups for this table have verified datasets: re-lower this table alone (R-8).
		tbl, _, destTerms, exists, lowerErr := parseSingleTableFromData(cfg.RawData, meta.BareName, lookup, sourcedDatasetMap(candidateDatasets))
		if lowerErr == nil && exists {
			tbl.Topology = cloneNetworkTopology(cfg.Topology)
			lowerErr = validateSingleSourcedTable(cfg.Backend, tbl)
		}
		if lowerErr != nil {
			hasErr = true
			nextApplyErrs[meta.BareName] = lowerErr.Error()
			r.log.Warn("firewall: failed to lower or verify table for sourced address-group refresh; keeping previous rules",
				"table", meta.BareName, "error", lowerErr, "code", codeSourcedGroupApplyFailed, "fix", applyFailedFix(meta.BareName))
			continue
		}

		nextTables[meta.BareName] = tbl
		if len(destTerms) > 0 {
			nextDestTerms[meta.BareName] = destTerms
		} else {
			delete(nextDestTerms, meta.BareName)
		}
		delete(nextHeld, meta.BareName)
		delete(nextApplyErrs, meta.BareName)
		needsApply = true
	}

	if needsApply {
		desiredTables := assembleDesiredFirewallTables(cfg.StaticTables, nextTables)
		err := applyEngineTables(desiredTables, cfg.HelperTables, cfg.VRFConntrackTables, cfg.Helpers, keepAccepted, false)
		if errors.Is(err, errTableRestoreOwnsBackend) {
			// Not a failure of these tables, so nothing is reported. The caller
			// tries again: the restore can go back to the tables from before this
			// pass, and this dataset is not enforced then.
			r.log.Debug("firewall: a filter restore holds the firewall tables; the address-group refresh waits for it")
			return true, err
		}
		if err != nil {
			for _, meta := range cfg.SourcedTables {
				nextApplyErrs[meta.BareName] = err.Error()
			}
			active := "the previous rules"
			if !keptTablesAfterRefusal(err, false) {
				active = "the previous rules or the new ones, until the next apply that succeeds"
			}
			r.log.Warn("firewall: failed to apply refreshed sourced address-group tables; retrying",
				"error", err, "active", active, "code", codeSourcedGroupApplyFailed, "fix", "show firewall ruleset")
			r.stateMu.Lock()
			r.unreadableGroups = nextUnreadable
			r.applyErrors = nextApplyErrs
			r.stateMu.Unlock()
			r.syncReportIssues(ctx)
			return true, err
		}
	}

	// Commit enforced datasets ONLY for groups whose tables did NOT fail lowering.
	finalEnforced := maps.Clone(enforcedCopy)
	failedGroups := groupsOfFailedTables(cfg.SourcedTables, nextApplyErrs)
	for _, group := range targetGroups {
		if _, badRead := failedReadGroups[group]; badRead {
			continue
		}
		if _, tableFailed := failedGroups[group]; tableFailed {
			continue
		}
		if _, cleared := notStoredGroups[group]; cleared {
			delete(finalEnforced, group)
			continue
		}
		if ds, ok := candidateDatasets[group]; ok {
			finalEnforced[group] = ds
		}
	}

	nextAppliedGen := appliedGen
	if !hasErr && observedGen > nextAppliedGen {
		nextAppliedGen = observedGen
	}

	r.stateMu.Lock()
	r.enforcedDatasets = finalEnforced
	r.enforcedSourcedTables = nextTables
	r.heldTables = nextHeld
	r.unreadableGroups = nextUnreadable
	r.applyErrors = nextApplyErrs
	r.destTermsByTable = nextDestTerms
	r.appliedGen = nextAppliedGen
	r.stateMu.Unlock()

	r.syncReportIssues(ctx)
	return hasErr, nil
}

func selectTargetGroups(
	cfg *firewallConfig,
	readAll bool,
	noticed map[string]struct{},
	held map[string][]string,
	unreadable map[string]string,
	applyErrs map[string]string,
) []string {
	if readAll {
		return slices.Clone(cfg.AllSourcedGroups)
	}
	wanted := make(map[string]struct{})
	for _, g := range cfg.AllSourcedGroups {
		if _, hit := noticed[g]; hit {
			wanted[g] = struct{}{}
			continue
		}
		if _, bad := unreadable[g]; bad {
			wanted[g] = struct{}{}
		}
	}
	for _, meta := range cfg.SourcedTables {
		if _, isHeld := held[meta.BareName]; isHeld {
			for _, g := range meta.SourcedGroups {
				if _, hit := noticed[g]; hit {
					wanted[g] = struct{}{}
				}
			}
		}
		if _, failed := applyErrs[meta.BareName]; failed {
			for _, g := range meta.SourcedGroups {
				wanted[g] = struct{}{}
			}
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	return slices.Sorted(maps.Keys(wanted))
}

func tableNeedsEvaluation(
	meta SourcedTableMeta,
	changed map[string]struct{},
	notStored map[string]struct{},
	failedRead map[string]string,
	prevHeld map[string][]string,
	prevApplyErrs map[string]string,
	forceReapply bool,
) bool {
	if forceReapply {
		return true
	}
	if _, isHeld := prevHeld[meta.BareName]; isHeld {
		return true
	}
	if _, failed := prevApplyErrs[meta.BareName]; failed {
		return true
	}
	for _, g := range meta.SourcedGroups {
		if _, ok := changed[g]; ok {
			return true
		}
		if _, ok := notStored[g]; ok {
			return true
		}
		if _, ok := failedRead[g]; ok {
			return true
		}
	}
	return false
}

// readGroupsStable reads targetGroups from one stable generation, retrying once
// if the generation advances mid-read when any table spans multiple sourced
// groups.
func (r *sourcedReader) readGroupsStable(
	ctx context.Context,
	state policygroup.StateReader,
	cfg *firewallConfig,
	targetGroups []string,
	enforced map[string]policygroup.StoredDataset,
) (map[string]sourcedGroupReadOutcome, uint32, error) {
	multiGroup := hasMultiGroupTable(cfg.SourcedTables)
	genBefore, genErr := policygroup.ReadGeneration(ctx, state)
	outcomes := r.readGroupsOnce(ctx, state, cfg, targetGroups, enforced)
	if !multiGroup {
		return outcomes, genBefore, genErr
	}
	if genErr != nil {
		return outcomes, genBefore, genErr
	}
	genAfter, afterErr := policygroup.ReadGeneration(ctx, state)
	if afterErr != nil {
		return outcomes, genBefore, afterErr
	}
	if genAfter == genBefore {
		return outcomes, genAfter, nil
	}
	// Generation moved during multi-group read: retry once at the newer generation.
	outcomes = r.readGroupsOnce(ctx, state, cfg, targetGroups, enforced)
	return outcomes, genAfter, nil
}

func (r *sourcedReader) readGroupsOnce(
	ctx context.Context,
	state policygroup.StateReader,
	cfg *firewallConfig,
	targetGroups []string,
	enforced map[string]policygroup.StoredDataset,
) map[string]sourcedGroupReadOutcome {
	outcomes := make(map[string]sourcedGroupReadOutcome, len(targetGroups))
	for _, group := range targetGroups {
		want, ok := cfg.SourcedIdentities[group]
		if !ok {
			outcomes[group] = sourcedGroupReadOutcome{notStored: true}
			continue
		}
		var currentPtr *policygroup.StoredDataset
		if cur, hasCur := enforced[group]; hasCur {
			currentPtr = &cur
		}
		outcomes[group] = readOneSourcedGroup(ctx, state, group, want, currentPtr)
	}
	return outcomes
}

func readOneSourcedGroup(
	ctx context.Context,
	state policygroup.StateReader,
	group string,
	want policygroup.SourceIdentity,
	current *policygroup.StoredDataset,
) sourcedGroupReadOutcome {
	ptr, err := policygroup.ReadPointerForSourceMode(ctx, state, group, want, policygroup.MatchModeStart)
	if errors.Is(err, policygroup.ErrNotStored) {
		return sourcedGroupReadOutcome{notStored: true}
	}
	if err != nil {
		return sourcedGroupReadOutcome{err: err}
	}
	// Skip dataset read when digest and source identity match the enforced copy (R-8).
	if current != nil && current.Pointer.Digest != "" && current.Pointer.Digest == ptr.Digest &&
		policygroup.PointerMatchesSource(group, &current.Pointer, ptr.Source, policygroup.MatchModeStrict) {
		updated := *current
		updated.Pointer = ptr
		return sourcedGroupReadOutcome{unchanged: true, stored: updated}
	}
	stored, err := policygroup.ReadDataset(ctx, state, group, &ptr)
	if errors.Is(err, policygroup.ErrNotStored) {
		return sourcedGroupReadOutcome{notStored: true}
	}
	if err != nil {
		return sourcedGroupReadOutcome{err: err}
	}
	if !policygroup.PointerMatchesSource(group, &stored.Pointer, want, policygroup.MatchModeStart) {
		return sourcedGroupReadOutcome{notStored: true}
	}
	return sourcedGroupReadOutcome{stored: stored}
}

func hasMultiGroupTable(tables []SourcedTableMeta) bool {
	for _, meta := range tables {
		if len(meta.SourcedGroups) > 1 {
			return true
		}
	}
	return false
}

func validateSingleSourcedTable(backend string, tbl Table) error {
	single := []Table{tbl}
	if err := refuseReservedTableNames(single); err != nil {
		return err
	}
	if err := validateTables(single, backend == "kernel"); err != nil {
		return err
	}
	if backend != "" {
		if err := RunVerifier(backend, single); err != nil {
			return err
		}
	}
	return nil
}

func assembleDesiredFirewallTables(staticTables []Table, sourcedByBare map[string]Table) []Table {
	desired := slices.Clone(staticTables)
	for _, name := range slices.Sorted(maps.Keys(sourcedByBare)) {
		desired = append(desired, sourcedByBare[name])
	}
	return desired
}

func groupsOfFailedTables(metas []SourcedTableMeta, applyErrs map[string]string) map[string]struct{} {
	if len(applyErrs) == 0 {
		return nil
	}
	failed := make(map[string]struct{})
	for _, meta := range metas {
		if _, bad := applyErrs[meta.BareName]; !bad {
			continue
		}
		for _, g := range meta.SourcedGroups {
			failed[g] = struct{}{}
		}
	}
	return failed
}

// reconcileClearBarrier handles the internal `request firewall address-group
// clear-barrier` command synchronously. It ensures generation has been
// observed even if the notice was missed, re-reads group's pointer, withdraws
// every firewall table referencing group via ApplyAll, and returns success
// only once withdrawal (or absence of affected tables) is confirmed.
func (r *sourcedReader) reconcileClearBarrier(ctx context.Context, group string, generation uint32) ([]string, uint32, error) {
	if !policygroup.ValidName(group) {
		var tb textbuf.Buffer
		return nil, 0, opererr.New(
			tb.Str("clear-barrier: invalid address-group name ").Quoted(group).String(),
			"A policy address-group name must match the policy naming rules.",
			"clear policy address-group <name>",
		)
	}
	if generation == 0 {
		return nil, 0, opererr.New(
			"clear-barrier: generation must be greater than zero",
			"A clear barrier must name the nonzero removal generation recorded by the address-group owner.",
			"clear policy address-group "+group,
		)
	}

	r.passMu.Lock()
	defer r.passMu.Unlock()

	r.stateMu.RLock()
	state := r.state
	cfg := r.cfg
	appliedGen := r.appliedGen
	r.stateMu.RUnlock()

	if state == nil {
		return nil, 0, opererr.New(
			"firewall sourced-group reader is not started yet",
			"The firewall plugin cannot confirm clear withdrawal before OnStarted binds its state reader.",
			"show doctor",
		)
	}
	// refuse-by-default: guards handleFirewallPluginCommand -- nil cfg means no firewall tables are configured, so none reference group
	if cfg == nil {
		return nil, appliedGen, nil
	}

	var affectedTables []string
	for _, meta := range cfg.SourcedTables {
		if slices.Contains(meta.SourcedGroups, group) {
			affectedTables = append(affectedTables, meta.BareName)
		}
	}

	req := sourcedPassReq{
		readAll:      generation > appliedGen+1 || appliedGen < generation,
		forceReapply: len(affectedTables) > 0,
		groups:       map[string]struct{}{group: {}},
		generations:  []uint32{generation},
	}
	_, applyErr := r.runPassLocked(ctx, req)
	if applyErr != nil {
		var tb textbuf.Buffer
		return nil, r.appliedGeneration(), opererr.Wrap(applyErr,
			tb.Str("firewall failed to withdraw tables referencing cleared address-group ").Str(group).String(),
			"The kernel ruleset could not be reconciled after clearing the address group; withdrawal remains pending.",
			tb.Reset().Str("clear policy address-group ").Str(group).String(),
		)
	}

	// Verify whether any affected table is still enforced without a newer repopulation.
	r.stateMu.RLock()
	var stillEnforced []string
	var withdrawn []string
	for _, tableName := range affectedTables {
		if _, active := r.enforcedSourcedTables[tableName]; active {
			ds, hasDS := r.enforcedDatasets[group]
			if !hasDS || ds.Pointer.Generation <= generation {
				stillEnforced = append(stillEnforced, tableName)
			}
		} else {
			withdrawn = append(withdrawn, tableName)
		}
	}
	finalGen := r.appliedGen
	r.stateMu.RUnlock()

	if len(stillEnforced) > 0 {
		var tb textbuf.Buffer
		return nil, finalGen, opererr.New(
			tb.Str("firewall tables ").Join(stillEnforced, ", ").Str(" still enforce address-group ").Str(group).Str(" at or before generation ").Uint(uint64(generation)).String(),
			"Withdrawal could not be confirmed for all tables referencing the cleared address group.",
			tb.Reset().Str("clear policy address-group ").Str(group).String(),
		)
	}

	return withdrawn, finalGen, nil
}
