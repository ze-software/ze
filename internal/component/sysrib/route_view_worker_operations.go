// Design: docs/architecture/rib/unified-locrib.md -- serialized routing-view operations.
// Related: route_view_worker.go -- the joined worker owns all lease mutations.

package sysrib

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const routeViewTasksMax = 16

// A task owns its inputs and one buffered result. Only the worker admits its
// mutation; callers MUST keep waiting for an admitted install's final verdict.
type routeViewTask interface {
	perform(*routeViewWorker) error
}

type routeViewConfigurationTask struct {
	ctx           context.Context
	configuration routeViewConfiguration
	done          chan error
}

type routeViewCandidatesTask struct {
	ctx   context.Context
	input rpc.RouteViewCandidatesInput
	done  chan routeViewCandidatesResult
}

type routeViewCandidatesResult struct {
	scan candidateScan
	err  error
}

// candidateQuery selects what a candidate scan reads: one table, and in it one
// prefix or, for the invalid prefix, every prefix.
type candidateQuery struct {
	table uint32
	exact netip.Prefix
}

// candidateScan is a complete candidate scan of one table: one rendered
// candidateEntry per prefix, and how many other tables hold a route.
type candidateScan struct {
	rows        []json.RawMessage
	otherTables uint32
}

func (client *routeViewClient) applyConfiguration(ctx context.Context, distances map[string]int, permitted map[string]bool) error {
	ctx, cancel := context.WithTimeout(ctx, routeViewConfigurationTimeout)
	defer cancel()
	if _, err := routeViewClientDistances(distances); err != nil {
		return err
	}
	task := &routeViewConfigurationTask{ctx: ctx, configuration: routeViewConfiguration{distances: maps.Clone(distances), permitted: maps.Clone(permitted)}, done: make(chan error, 1)}
	worker, err := client.enqueue(ctx, task)
	if err != nil {
		return err
	}
	// Cancellation after admission still owes the compensation verdict. The
	// worker context also cancels every RPC, so Close can always join it.
	select {
	case err := <-task.done:
		return err
	case <-worker.done:
		select {
		case err := <-task.done:
			return err
		default:
			return client.stoppedError()
		}
	}
}

// Candidates pages the daemon's scan of the Loc-RIB candidate paths query
// selects, one rendered candidateEntry per prefix, sorted by family then
// prefix. show rib (ShowRIB) is its one caller.
func (client *routeViewClient) Candidates(ctx context.Context, query candidateQuery) (candidateScan, error) {
	ctx, cancel := context.WithTimeout(ctx, routeViewSnapshotLifetime)
	defer cancel()
	input := rpc.RouteViewCandidatesInput{Limit: rpc.RouteViewRecordsMax, TableID: query.table, Prefix: query.exact}
	task := &routeViewCandidatesTask{ctx: ctx, input: input, done: make(chan routeViewCandidatesResult, 1)}
	worker, err := client.enqueue(ctx, task)
	if err != nil {
		return candidateScan{}, err
	}
	select {
	case answer := <-task.done:
		return answer.scan, answer.err
	case <-ctx.Done():
		return candidateScan{}, ctx.Err()
	case <-worker.done:
		select {
		case answer := <-task.done:
			return answer.scan, answer.err
		default:
			return candidateScan{}, client.stoppedError()
		}
	}
}

// enqueue admits a task to the worker. A handler built before the consumer
// opened holds no client, and its operations are refused here rather than
// read through a nil pointer.
func (client *routeViewClient) enqueue(ctx context.Context, task routeViewTask) (*routeViewWorker, error) {
	if client == nil {
		return nil, routeViewNotStarted()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	if client.failure != nil {
		return nil, client.failure
	}
	worker := client.worker
	if worker == nil {
		return nil, routeViewNotStarted()
	}
	if err := worker.ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case worker.tasks <- task:
		return worker, nil
	default:
		return nil, routeViewRefusal("The system routing-view operation queue is full", "At most sixteen commands or configuration requests can wait for the worker", "Retry after the pending operations complete")
	}
}

// routeViewNotStarted refuses an operation that reaches a consumer with no
// running worker: none opened yet, or one that never started. Its callers (show
// rib's scan and the configuration requests) hold no line the operator typed.
func routeViewNotStarted() error {
	return routeViewRefusal(routeViewNotStartedProblem, routeViewNotStartedWhy, "Retry after the system RIB starts")
}

// routeViewNotStartedRetry is the not-started refusal of a command that holds
// the line the operator typed: retry is that line, which answers once the
// system RIB starts.
func routeViewNotStartedRetry(retry string) error {
	return routeViewRefusal(routeViewNotStartedProblem, routeViewNotStartedWhy, retry)
}

// The problem and why of every not-started refusal, whatever its fix.
const (
	routeViewNotStartedProblem = "The system routing-view worker has not started"
	routeViewNotStartedWhy     = "Runtime commands require an active consumer"
)

func (client *routeViewClient) stoppedError() error {
	if err := client.Failure(); err != nil {
		return err
	}
	return routeViewRefusal("The system routing-view worker stopped", "No runtime operation can be admitted after shutdown", "ze request reload")
}

func (worker *routeViewWorker) serveTask() error {
	select {
	case task := <-worker.tasks:
		return task.perform(worker)
	default:
		return nil
	}
}

func (task *routeViewCandidatesTask) perform(worker *routeViewWorker) error {
	operation, cancel := worker.operation(task.ctx)
	defer cancel()
	scan, err := worker.candidates(operation, task.input)
	task.done <- routeViewCandidatesResult{scan: scan, err: err}
	return nil
}

func (task *routeViewConfigurationTask) perform(worker *routeViewWorker) error {
	if err := task.ctx.Err(); err != nil {
		task.done <- err
		return nil //nolint:nilerr // the requester's own stop is its answer on task.done; the worker keeps serving
	}
	operation, cancel := worker.operation(task.ctx)
	previous := worker.client.configuration
	err := worker.configure(operation, task.configuration)
	if errors.Is(err, errRouteViewReset) {
		err = worker.reopen(operation, task.configuration)
	}
	callerErr := task.ctx.Err()
	cancel()
	if err != nil {
		// Preserve the caller's cancellation sentinel when the peer answered the
		// canceled RPC with a plain wire error string before the local transport
		// observed ctx.Done().
		if callerErr != nil {
			if !errors.Is(err, callerErr) {
				err = errors.Join(callerErr, err)
			}
		}
		// An RPC refusal can follow uncertain publication. Rebuilding a fresh
		// old-configuration lease also replaces a possibly fenced output lease.
		restore, stop := context.WithTimeout(worker.ctx, routeViewConfigurationCompensationTimeout)
		restoreErr := worker.reopen(restore, previous)
		stop()
		if restoreErr != nil {
			err = sdk.RunningConfigLost(errors.Join(err, restoreErr), "The system RIB could not restore its running configuration", "")
			worker.fail(err)
			task.done <- err
			return err
		}
	}
	task.done <- err
	return nil
}

// operation ties a finite request to both its caller and worker stop. A fresh
// restoration uses the worker context, independently of caller cancellation.
func (worker *routeViewWorker) operation(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(parent, routeViewConfigurationTimeout)
	stop := context.AfterFunc(worker.ctx, cancel)
	return ctx, func() { stop(); cancel() }
}

func (worker *routeViewWorker) candidates(ctx context.Context, input rpc.RouteViewCandidatesInput) (candidateScan, error) {
	if err := ctx.Err(); err != nil {
		return candidateScan{}, err
	}
	input.Session = worker.client.view.Session
	rows := make([]json.RawMessage, 0)
	for {
		if err := ctx.Err(); err != nil {
			return candidateScan{}, err
		}
		page, err := worker.client.plugin.RouteViewCandidates(ctx, &input)
		if err != nil {
			return candidateScan{}, err
		}
		if page.Session != input.Session {
			return candidateScan{}, routeViewRefusal("The candidate page belongs to another session", "The scan cannot mix authenticated consumer leases", "Retry show rib")
		}
		if page.Epoch != worker.client.view.Epoch {
			return candidateScan{}, routeViewRefusal("The candidate page belongs to another daemon epoch", "The scan cannot mix authority generations", "Retry show rib")
		}
		if page.Snapshot == "" {
			return candidateScan{}, routeViewRefusal("The candidate page has no snapshot identity", "The scan cannot prove its immutable pin", "Retry show rib")
		}
		if input.Snapshot != "" {
			if page.Snapshot != input.Snapshot {
				return candidateScan{}, routeViewRefusal("The candidate snapshot changed during its scan", "The scan cannot combine rows from different pins", "Retry show rib")
			}
		}
		if len(page.Entries) > rpc.RouteViewRecordsMax {
			return candidateScan{}, routeViewRefusal("The candidate page exceeds its record bound", "One reply can contain at most 4096 prefixes", "Retry show rib")
		}
		if uint64(len(page.Entries)) > math.MaxUint64-input.Cursor {
			return candidateScan{}, routeViewRefusal("The candidate cursor is exhausted", "The scan cannot advance safely", "Retry show rib")
		}
		if page.Cursor != input.Cursor+uint64(len(page.Entries)) {
			return candidateScan{}, routeViewRefusal("The candidate page has an invalid cursor", "The cursor must advance by the exact number of complete prefix rows", "Retry show rib")
		}
		if !page.Complete {
			if len(page.Entries) == 0 {
				return candidateScan{}, routeViewRefusal("The candidate scan made no progress", "An incomplete page must advance its immutable pin", "Retry show rib")
			}
		}
		for _, row := range page.Entries {
			if !json.Valid(row) {
				return candidateScan{}, routeViewRefusal("The candidate page contains an invalid row", "The rendered prefix must remain valid owned JSON", "Retry show rib")
			}
			rows = append(rows, slices.Clone(row))
		}
		if page.Complete {
			return candidateScan{rows: rows, otherTables: page.OtherTablesTotal}, nil
		}
		input.Snapshot, input.Cursor = page.Snapshot, page.Cursor
	}
}

func (worker *routeViewWorker) configure(ctx context.Context, configuration routeViewConfiguration) error {
	worker.desired = configuration
	worker.pending = make(map[prefixKey]outgoingChange)
	worker.client.health.setPending(0)
	defer func() { worker.pending = nil }()
	rows, err := routeViewClientDistances(configuration.distances)
	if err != nil {
		return err
	}
	if worker.client.distanceOp == math.MaxUint64 {
		return routeViewRefusal("The distance operation identity is exhausted", "A fresh system routing-view session is required", "ze request reload")
	}
	// Reserve before sending: even an uncertain failed call consumes its identity.
	worker.client.distanceOp++
	operation := worker.client.distanceOp
	ack, err := worker.client.plugin.RouteViewDistances(ctx, &rpc.RouteViewDistancesInput{Session: worker.client.view.Session, Operation: operation, Distances: rows})
	if err != nil {
		return fmt.Errorf("apply authoritative system routing distances: %w", err)
	}
	if ack.Session != worker.client.view.Session {
		return routeViewRefusal("The distance acknowledgment belongs to another session", "The applied declaration is uncertain", "ze request reload")
	}
	if ack.Operation != operation {
		return routeViewRefusal("The distance acknowledgment has another operation", "The applied declaration is uncertain", "ze request reload")
	}
	switch {
	case worker.projection != nil:
		for !worker.projection.projection.Synchronized() || worker.projection.projection.Cursor() < ack.Cursor {
			if err := ctx.Err(); err != nil {
				return err
			}
			if _, err := worker.readSelected(ctx, rpc.RouteViewWaitMillisMax); err != nil {
				return err
			}
		}
		if !worker.projection.projection.Synchronized() {
			return routeViewRefusal("The selected view is incomplete after distance application", "Forwarding cannot acknowledge a partial authoritative snapshot", "ze request reload")
		}
	case ack.Cursor != 0:
		return routeViewRefusal("The local distance acknowledgment has a stream cursor", "The local authority is synchronized at cursor zero", "ze request reload")
	default:
		changes, err := worker.local.scan(ctx, worker.client.rib)
		if err != nil {
			return err
		}
		if err := worker.apply(ctx, changes, nil); err != nil {
			return err
		}
	}
	for fam, entries := range worker.client.rib.applyFIBImport(configuration.permitted) {
		worker.collect(fam, entries)
	}
	if err := worker.flush(ctx); err != nil {
		return err
	}
	worker.client.rib.mu.Lock()
	worker.client.rib.adminDist = configuration.distances
	worker.client.rib.mu.Unlock()
	worker.client.configuration = configuration
	worker.client.health.markSynchronized()
	return nil
}

// reopen MUST discard the fenced lease's consumer state before reconstructing
// authority. Its caller MUST provide the desired declaration for this attempt,
// which can differ from the last successfully committed configuration.
func (worker *routeViewWorker) reopen(ctx context.Context, configuration routeViewConfiguration) error {
	for {
		worker.client.health.beginResync()
		err := worker.reopenOnce(ctx, configuration)
		if !errors.Is(err, errRouteViewReset) {
			return err
		}
	}
}

func (worker *routeViewWorker) reopenOnce(ctx context.Context, configuration routeViewConfiguration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	old := worker.client.view.Session
	ack, err := worker.client.plugin.RouteViewClose(ctx, &rpc.RouteViewCloseInput{Session: old})
	if err != nil {
		return fmt.Errorf("close fenced system routing view: %w", err)
	}
	if ack.Session != old {
		return routeViewRefusal("The fenced routing-view cleanup belongs to another session", "Reconstruction cannot prove that the old output was withdrawn", "ze request reload")
	}
	input := rpc.RouteViewOpenInput{}
	if worker.local != nil {
		input.Reader = rpc.RouteViewReaderLocalAuthority
	}
	opened, err := worker.client.plugin.RouteViewOpen(ctx, &input)
	if err != nil {
		return fmt.Errorf("reopen authoritative system routing view: %w", err)
	}
	projection, err := newSelectedProjection(*opened)
	if err != nil {
		return err
	}
	// The daemon has withdrawn this lease's complete ledger. Clearing the
	// caches forces the replacement snapshot to emit owned initial installs.
	worker.client.rib.resolvers.Store(nil)
	worker.client.rib.mu.Lock()
	clear(worker.client.rib.routes)
	clear(worker.client.rib.best)
	clear(worker.client.rib.installed)
	clear(worker.client.rib.lastECMP)
	clear(worker.client.rib.ldpBindings)
	worker.client.rib.mu.Unlock()
	worker.client.mu.Lock()
	worker.client.labelBindings = nil
	worker.client.mu.Unlock()
	worker.client.view = *opened
	worker.client.distanceOp, worker.outputOp = 0, 0
	if worker.pending != nil {
		clear(worker.pending)
	}
	if worker.local != nil {
		worker.client.rib.resolvers.Store(localNHResolvers(worker.local.tables))
	} else {
		worker.projection = &routeViewProjectionReader{projection: projection}
	}
	if err := worker.configure(ctx, configuration); err != nil {
		return err
	}
	worker.emitBindingReplayRequest(ctx)
	return nil
}

func (worker *routeViewWorker) collect(fam family.Family, entries []outgoingChange) {
	for i := range entries {
		worker.pending[prefixKey{table: entries[i].TableID, family: fam, prefix: entries[i].Prefix}] = entries[i]
	}
	worker.client.health.setPending(len(worker.pending))
}

func (worker *routeViewWorker) flush(ctx context.Context) error {
	batches := make(map[family.Family][]outgoingChange)
	for key := range worker.pending {
		batches[key.family] = append(batches[key.family], worker.pending[key])
	}
	return worker.publish(ctx, batches, 0)
}
