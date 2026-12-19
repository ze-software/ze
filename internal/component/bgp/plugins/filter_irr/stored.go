// Design: docs/architecture/bgp/filter-irr.md -- reading the stored lists the irr plugin writes
// Overview: filter_irr.go -- publishLocked, the one publish path the reader feeds
// Related: doctor.go -- what the reader reports when a stored value cannot be used
//
// The filter fetches nothing. The irr plugin (internal/plugins/irr) fetches,
// schedules and stores every AS-SET a consumer enforces; the filter tells it
// which ones through its interest key, and reads what it stored through the
// shared reader in internal/component/resolve/irr/store (consumer.go).

package filter_irr

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// noticeGenerationsMax bounds the notice generations queued between two
// passes. A burst past it is read as a gap: every pointer is read again.
const noticeGenerationsMax = 4096

// interestRetryInterval is how long the reader waits before writing again an
// interest key the store refused.
const interestRetryInterval = time.Minute

// startupListMissingSubject is the report-bus subject raised when the initial
// startup store read exceeds its wait budget, and cleared once the first read
// publishes or a live restore takes over.
const startupListMissingSubject = "startup"

// consumerState is what the reader needs of the SDK: reads of the irr
// plugin's keys, and the write and notice of its own interest key.
type consumerState interface {
	store.StateReader
	store.InterestPublisher
}

// storeReader reads the stored lists into the filter's states and publishes
// them, and writes the filter's interest key. Reads and writes run on its one
// worker, never on the configure path or under plug.mu, so a slow store never
// delays a publish or a filter verdict (AC-18).
//
// Lifecycle: newStoreReader builds it; run is its one long-lived worker,
// started by OnStarted, and returns when its context is canceled. readAll and
// notice are safe for concurrent use with each other and with run, and never
// block.
type storeReader struct {
	plug  *irrPlugin
	state consumerState

	// wake has depth 1: requests that arrive during a pass collapse into the
	// next one.
	wake chan struct{}

	mu          sync.Mutex
	all         bool                // read every enforced list again
	interest    bool                // write the interest key again
	sets        map[string]struct{} // AS-SETs a notice named since the last pass
	generations []uint32            // the generations those notices carried

	// seen is the highest generation the reader has applied. Written by the
	// worker only; read by the doctor callback.
	seen atomic.Uint32
	// written is the interest value last stored; worker only.
	written []byte
	// firstRead, firstReadDone, and startupWarningRaised coordinate start()'s
	// bounded wait with publication or live-restore takeover. Guarded by mu.
	firstRead            chan struct{}
	firstReadDone        bool
	startupWarningRaised bool
}

func newStoreReader(plug *irrPlugin, state consumerState) *storeReader {
	return &storeReader{
		plug:  plug,
		state: state,
		wake:  make(chan struct{}, 1),
		sets:  make(map[string]struct{}),
	}
}

// start lets the first UPDATE use the stored lists. Queue the full pass before
// the worker can take a notice. A private restore supplies its own lists.
func (r *storeReader) start(ctx context.Context, workers *sync.WaitGroup) {
	var published chan struct{}
	if _, available := r.plug.restore.Generation(); available {
		published = make(chan struct{})
		r.mu.Lock()
		r.firstRead = published
		r.firstReadDone = false
		r.mu.Unlock()
		r.readAll()
	}
	workers.Go(func() { r.run(ctx) })
	if published == nil {
		return
	}
	if _, available := r.plug.restore.Generation(); !available {
		r.closeFirstRead()
		return
	}

	// Leave half the stage for the SDK to answer runtime-ready, clamped so
	// extreme ze.plugin.stage.timeout settings neither truncate to zero nor
	// stall BGP startup for minutes. The wait ends at publication, before the
	// interest write. A slow read continues in the background.
	const (
		defaultStage   = 5 * time.Second
		startupWaitMin = time.Millisecond
		startupWaitMax = 30 * time.Second
	)
	stage := env.GetDuration("ze.plugin.stage.timeout", defaultStage)
	if stage <= 0 {
		// Disabling the engine deadline still leaves the reader a finite wait.
		stage = defaultStage
	}
	wait := min(max(stage/2, startupWaitMin), startupWaitMax)
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-published:
	case <-ctx.Done():
	case <-timer.C:
		r.noteStartupTimeout(wait)
	}
}

// closeFirstRead ends start()'s initial wait and clears any startup timeout
// state or report-bus warning once the first full read publishes or a live
// restore takes ownership. Safe for concurrent use; idempotent.
func (r *storeReader) closeFirstRead() {
	r.mu.Lock()
	if r.firstReadDone {
		r.mu.Unlock()
		return
	}
	r.firstReadDone = true
	if r.firstRead != nil {
		close(r.firstRead)
		r.firstRead = nil
	}
	clearWarning := r.startupWarningRaised
	r.startupWarningRaised = false
	r.plug.startupTimedOut.Store(false)
	var clearErr error
	if clearWarning {
		clearErr = r.plug.issues.ClearWarning(codeIRRListMissing, startupListMissingSubject, func(cbErr error) {
			logger().Warn("irr: failed to clear startup IRR list timeout warning on daemon",
				"code", codeIRRListMissing, "fix", fixShowBGPIRR, "error", cbErr)
		})
	}
	r.mu.Unlock()
	if clearErr != nil && !errors.Is(clearErr, issuequeue.ErrNotStarted) {
		logger().Warn("irr: could not enqueue clear of startup IRR list timeout warning",
			"code", codeIRRListMissing, "fix", fixShowBGPIRR, "error", clearErr)
	}
}

// noteStartupTimeout marks the initial read overdue, raises codeIRRListMissing
// on the report bus while holding r.mu so any subsequent ClearWarning orders
// after it in issuequeue, and logs the startup warning.
func (r *storeReader) noteStartupTimeout(wait time.Duration) {
	var msg textbuf.Buffer
	msg.Str("irr: the first read of stored IRR lists is still running after ").Str(wait.String()).
		Str("; startup continues and announcements without a list are rejected until it arrives")
	message := fitReportText(msg.String(), rpc.ReportMessageMax)

	r.mu.Lock()
	if r.firstReadDone {
		r.mu.Unlock()
		return
	}
	r.startupWarningRaised = true
	r.plug.startupTimedOut.Store(true)
	reportErr := r.plug.issues.RaiseWarning(codeIRRListMissing, startupListMissingSubject, message, fixShowBGPIRR, func(cbErr error) {
		logger().Warn("irr: failed to report startup IRR list timeout to daemon",
			"code", codeIRRListMissing, "fix", fixShowBGPIRR, "error", cbErr)
	})
	r.mu.Unlock()

	logger().Warn("irr: the first read of stored IRR lists is still running. Startup continues and announcements without a list are rejected until it arrives",
		"wait", wait, "code", codeIRRListMissing, "fix", fixShowBGPIRR, issuequeue.Outcome(reportErr))
}

// readAll asks for every enforced list to be read again and the interest key to
// be written at startup and after every configure.
func (r *storeReader) readAll() {
	r.mu.Lock()
	r.all, r.interest = true, true
	r.mu.Unlock()
	r.poke()
}

// notice queues the AS-SET an irr/dataset-stored notice names. A notice that
// cannot be read is answered by reading everything again: it said something
// changed, and not what.
func (r *storeReader) notice(event string) {
	decoded, err := store.DecodeDatasetNotice(event)
	r.mu.Lock()
	switch {
	case err != nil:
		r.all = true
	case len(r.generations) >= noticeGenerationsMax:
		r.all = true
	default:
		r.sets[decoded.ASSet] = struct{}{}
		r.generations = append(r.generations, decoded.Generation)
	}
	r.mu.Unlock()
	// refuse-by-default: guards readEvery -- unreadable notice already sets r.all so pass runs readEvery to reconcile every stored list and report any unreadable store copy
	if err != nil {
		logger().Debug("irr: a dataset notice could not be read, every stored list is read again", "error", err)
	}
	r.poke()
}

func (r *storeReader) poke() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// readerRequest is what one pass takes from the queue.
type readerRequest struct {
	all         bool
	interest    bool
	sets        map[string]struct{}
	generations []uint32
}

func (r *storeReader) take() readerRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	request := readerRequest{all: r.all, interest: r.interest, sets: r.sets, generations: r.generations}
	r.all, r.interest = false, false
	r.sets = make(map[string]struct{})
	r.generations = nil
	return request
}

// run is the worker. It returns when ctx is canceled: the loop has no other
// end, by design, as it lives as long as the filter.
func (r *storeReader) run(ctx context.Context) {
	retry := time.NewTimer(interestRetryInterval)
	retry.Stop()
	defer retry.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.wake:
		case <-retry.C:
			r.mu.Lock()
			r.interest = true
			r.mu.Unlock()
		}
		if !r.pass(ctx) {
			retry.Reset(interestRetryInterval)
		}
	}
}

// pass serves one request. It reports false when the interest key could not
// be written, so the worker tries again later.
func (r *storeReader) pass(ctx context.Context) bool {
	epoch, available := r.plug.restore.Generation()
	// refuse-by-default: guards run -- a held pass does no work and remains queued for outer completion
	if !available {
		r.closeFirstRead()
		return true
	}
	request := r.take()
	switch {
	case request.all:
		r.readEvery(ctx)
		r.advance(request.generations)
	case r.advance(request.generations):
		// A generation was skipped: a notice was lost, so any pointer may have
		// moved (R-3).
		r.readEvery(ctx)
	case len(request.sets) > 0:
		r.readNamed(ctx, request.sets)
	}
	if !request.interest {
		return true
	}
	// A restore holds back the capture and not the write: every config-complete takes
	// the gate, and a state RPC can take the SDK's whole timeout. This worker is the
	// key's one writer, so interests are stored in the order they were captured. No
	// backup holds the key, and the end of a restore asks for another write.
	var interest store.Interest
	if !r.plug.restore.Publish(epoch, func() { interest = r.plug.interest() }) {
		return true
	}
	return r.writeInterest(ctx, interest)
}

// advance applies the generations of the notices in hand and reports whether
// one skipped a generation the reader has not seen.
func (r *storeReader) advance(generations []uint32) bool {
	slices.Sort(generations)
	seen := r.seen.Load()
	gap := false
	for _, generation := range generations {
		if generation > seen+1 {
			gap = true
		}
		seen = max(seen, generation)
	}
	r.seen.Store(seen)
	return gap
}

// readEvery reads every enforced list. The generation is read first, so a
// pointer written while the pass runs carries a generation above it and its
// notice is no gap.
func (r *storeReader) readEvery(ctx context.Context) {
	generation, err := store.ReadGeneration(ctx, r.state)
	if err != nil {
		logger().Warn("irr: the irr plugin's generation cannot be read, the stored lists are read anyway",
			"error", err, "code", codeIRRStoredCopyBehind, "fix", fixFetchAll)
	} else {
		r.seen.Store(max(r.seen.Load(), generation))
	}
	published := r.read(ctx, func(datasetRef) bool { return true })
	if published {
		r.closeFirstRead()
	}
}

// readNamed reads the lists of the sets the notices named, and every list whose
// set PeeringDB chooses: a binding that moved is announced only by the notice of
// the set it moved to.
func (r *storeReader) readNamed(ctx context.Context, sets map[string]struct{}) {
	r.read(ctx, func(ref datasetRef) bool {
		if ref.asSet == "" {
			return true
		}
		_, named := sets[ref.asSet]
		return named
	})
}

// readOutcome is what reading one list left to apply: a stored copy, or one of
// the two ways there is none.
type readOutcome struct {
	asSet       string // empty when no binding names a set
	unconfirmed bool   // the binding was made without PeeringDB's answer
	stored      storedCopy
	notStored   bool  // nothing is stored: enforce no list
	err         error // a stored value could not be used: keep what is enforced
}

// read reads every list wanted selects and applies what it found. One set is
// read once per pass, and compiled once for as long as any session enforces it.
// It reports whether the restore gate admitted publication.
func (r *storeReader) read(ctx context.Context, wanted func(datasetRef) bool) bool {
	epoch, available := r.plug.restore.Generation()
	if !available {
		r.closeFirstRead()
		return false
	}
	targets, copies := r.plug.readTargets(wanted)
	outcomes := make(map[datasetRef]readOutcome, len(targets))
	bySet := make(map[string]readOutcome)
	for _, ref := range targets {
		asSet, unconfirmed := ref.asSet, false
		if asSet == "" {
			binding, err := store.ReadBinding(ctx, r.state, ref.asn)
			if err != nil {
				outcomes[ref] = readOutcome{notStored: errors.Is(err, store.ErrNotStored), err: answerOf(err)}
				continue
			}
			asSet, unconfirmed = binding.ASSet, binding.Unconfirmed
		}
		outcome, done := bySet[asSet]
		if !done {
			outcome = readSet(ctx, r.state, asSet, copies)
			bySet[asSet] = outcome
		}
		outcome.unconfirmed = unconfirmed
		outcomes[ref] = outcome
	}
	published := r.plug.restore.Publish(epoch, func() {
		if r.plug.apply(outcomes) {
			r.plug.readmitAfterPublish()
		}
	})
	if !published {
		r.closeFirstRead()
	}
	return published
}

// answerOf maps "nothing stored" to no error, because it is an answer: the
// owner holds nothing for the name. Every other error is returned.
func answerOf(err error) error {
	if errors.Is(err, store.ErrNotStored) {
		return nil
	}
	return err
}

// readSet reads asSet's pointer, and its dataset unless copies holds the one the
// pointer names: an equal digest says the content is the same, so the list
// compiled from it is too.
func readSet(ctx context.Context, state store.StateReader, asSet string, copies map[copyKey]storedCopy) readOutcome {
	pointer, err := store.ReadPointer(ctx, state, asSet)
	if err != nil {
		return readOutcome{asSet: asSet, notStored: errors.Is(err, store.ErrNotStored), err: answerOf(err)}
	}
	if held, compiled := copies[copyKeyOf(asSet, pointer)]; compiled {
		held.pointer = pointer
		return readOutcome{asSet: asSet, stored: held}
	}
	stored, err := store.ReadDataset(ctx, state, asSet, pointer)
	if err != nil {
		return readOutcome{asSet: asSet, err: err}
	}
	dataset := stored.Dataset
	entries, err := prefixListFromIRR(irr.PrefixList{IPv4: dataset.IPv4(), IPv6: dataset.IPv6()})
	if err != nil {
		return readOutcome{asSet: asSet, err: err}
	}
	return readOutcome{asSet: asSet, stored: storedCopy{
		list: &irrPrefixList{entries: entries}, pointer: stored.Pointer,
		checkedAt: dataset.CheckedAt(), refreshedAt: dataset.RefreshedAt(),
		v4Count: len(dataset.IPv4()), v6Count: len(dataset.IPv6()),
	}}
}

// writeInterest stores interest, the sets and bare AS numbers the filter enforces,
// when it changed, and tells the irr plugin. It reports false when the store or the
// notice refused it. The caller MUST NOT hold the restore gate.
func (r *storeReader) writeInterest(ctx context.Context, interest store.Interest) bool {
	encoded, err := store.EncodeInterest(interest)
	if err == nil && slices.Equal(encoded, r.written) {
		return true
	}
	if err == nil {
		err = store.PublishInterest(ctx, r.state, pluginName, interest)
	}
	// refuse-by-default: guards run -- false records the failure and arms the worker's retry timer
	if err != nil {
		r.plug.interestErr.Store(&interestFailure{err: err.Error(), since: time.Now()})
		logger().Warn("irr: the AS-SETs this filter enforces were not saved, so the irr plugin may not fetch a newly configured one; retried in a minute",
			"error", err, "code", codeIRRInterestUnsaved, "fix", fixFetchAll)
		return false
	}
	r.written = encoded
	r.plug.interestErr.Store(nil)
	return true
}
