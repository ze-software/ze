// Design: docs/architecture/fleet-config.md -- the owner of the daemon's hub client: leave and rejoin with no restart
// Related: main.go -- runYANGConfig builds the owner on a managed start and joins it before it returns the store
// Related: managed.go -- wireManagedCommit, which the owner applies to each client it starts
// Related: managed_relay.go -- wireManagedRelay, what each client needs to run a command of the hub

package hub

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/managed"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// ManagedClientBuilder builds the configuration of the daemon's hub client
// from the configuration its store holds when the builder is called: the hub
// to reach, and the callbacks that read the store. It answers
// managed.ErrNoHubClient for a configuration that names no hub client block.
// The daemon calls it each time it starts a hub client, at boot and at every
// `request fleet enable`, so a client never runs on the hub block the daemon
// read at boot. A nil builder is a daemon that did not start managed.
type ManagedClientBuilder func() (*managed.ClientConfig, error)

// errManagedOwnerEnded refuses a start after the daemon began to stop: the
// store the client borrows is about to be returned. The managed flag, not this
// daemon, decides whether the next start runs a hub client.
var errManagedOwnerEnded = opererr.New(
	"the daemon is stopping, so it starts no hub client",
	"the store a hub client reads is being returned, and the managed flag decides whether the next start runs one",
	"ze start")

// noFlagWrite is the flag write of a start or stop that changes no managed
// flag: the boot's own start, which follows the flag it read.
func noFlagWrite() error { return nil }

// managedClientOwner owns the hub client of a daemon that started managed, and
// through it the client's one goroutine. It exists for the whole of a managed
// start, whether or not the configuration at boot named a hub, so a hub block
// added later is followed with no restart.
//
// startWith and stopWith are the operations of `request fleet enable` and
// `request fleet disable`. Each runs the managed flag write it is handed
// FIRST, then starts or stops the client, and holds op across both, so the
// flag stored last and the client's state always agree: two operations never
// interleave their write and their act. A start builds a client configuration,
// wires its commit, and starts the goroutine on a context of the owner's own,
// which no other worker of the daemon shares. A stop cancels that context and
// MUST return only after the goroutine ended, which it does by waiting on the
// run's done channel: a configuration the client is applying is applied, and
// its baseline stored, before the connection closes. The daemon MUST call
// shutdown before it returns the store the client borrows, and no client
// starts after it. Safe for concurrent use.
//
// Locks, taken in the order op, then mu: op serializes the operations and is
// held across a join; mu guards the slots and is never held while anything
// waits, so state answers while a stop waits for its client.
type managedClientOwner struct {
	build ManagedClientBuilder
	// wire sets what a built client needs from the running daemon
	// (CommitOver).
	wire func(*managed.ClientConfig)
	// run is the client: managed.RunManagedClient, or a test's stand-in. It
	// MUST return once its context is canceled.
	run func(context.Context, *managed.ClientConfig)

	op sync.Mutex

	mu sync.Mutex
	// wakePing is 1-buffered so onReload can wake a running client's heartbeat
	// immediately when relay-profile changes without blocking.
	wakePing chan struct{}
	// grant tracks the last known relay grant so reload knows whether a profile
	// was changed or removed. Guarded by mu alongside grantKnown and grantOrder.
	grant      managed.RelayGrant
	grantKnown bool
	grantOrder uint64
	// relayPool runs the commands the hub sends, for every client this owner
	// starts. The first start makes it, so a daemon that starts no client has no
	// worker, and a client started again gets no slot a command still holds.
	relayPool *managed.RelayPool
	running   *managedClientRun
	// stopping is the client a stop took out of running and is joining. Only
	// the operation holding op sets and clears it.
	stopping *managedClientRun
	// ended is set by shutdown. Guard: a start refuses on it, because a client
	// started then would read a store the daemon has returned.
	ended bool
}

// managedClientRun is one started client. serve is its goroutine, and it
// closes done when the client returns, so a closed done means no goroutine is
// left. The client ends on its own when the managed flag is false or when the
// configuration it applied names no hub, so a run in the slot may have ended.
type managedClientRun struct {
	cancel    context.CancelFunc
	done      chan struct{}
	connected atomic.Bool
	holding   atomic.Bool
	// hubAnswer is what the client's last answered fetch said of the hub's
	// copy of a hold; nil until the client read one.
	hubAnswer atomic.Pointer[managed.HubAnswer]
	// lastFailure is the last attempt that failed before the hub session
	// opened; cleared when a session authenticates.
	lastFailure atomic.Pointer[managed.HubSessionFailure]
	// chainStatus is the running client's last reported SHA-1 configuration
	// hash chain status; nil until the client reports one.
	chainStatus atomic.Pointer[managed.ChainStatus]
}

// storeConnection records the client's connection state and clears the last
// session failure once a session authenticates.
func (r *managedClientRun) storeConnection(connected bool) {
	r.connected.Store(connected)
	if connected {
		r.lastFailure.Store(nil)
	}
}

// storeSessionFailure keeps the client's last failed session attempt.
func (r *managedClientRun) storeSessionFailure(failure managed.HubSessionFailure) {
	r.lastFailure.Store(&failure)
}

// loadLastFailure returns the client's last failed session attempt, or the
// zero HubSessionFailure when none is recorded.
func (r *managedClientRun) loadLastFailure() managed.HubSessionFailure {
	failure := r.lastFailure.Load()
	// refuse-by-default: guards managedClientRun -- nil means no pre-auth failure is recorded
	if failure == nil {
		return managed.HubSessionFailure{}
	}
	return *failure
}

// storeHubAnswer keeps the client's last report of a fetch answer
// (managed.ClientConfig.OnHubAnswer).
func (r *managedClientRun) storeHubAnswer(answer managed.HubAnswer) {
	r.hubAnswer.Store(&answer)
}

// lastHubAnswer answers the client's last report of a fetch answer, or the
// zero HubAnswer, which says no fetch was answered, before the first one.
func (r *managedClientRun) lastHubAnswer() managed.HubAnswer {
	answer := r.hubAnswer.Load()
	// refuse-by-default: guards managedClientRun -- nil is the client before its first answered fetch, and the zero HubAnswer names that as not fetched
	if answer == nil {
		return managed.HubAnswer{}
	}
	return *answer
}

// storeChainStatus keeps the client's last reported SHA-1 hash chain status
// (managed.ClientConfig.OnChainState).
func (r *managedClientRun) storeChainStatus(status managed.ChainStatus) {
	r.chainStatus.Store(&status)
}

// loadChainStatus returns the client's last reported SHA-1 hash chain status,
// or the zero ChainStatus before any status has been reported.
func (r *managedClientRun) loadChainStatus() managed.ChainStatus {
	status := r.chainStatus.Load()
	// refuse-by-default: guards managedClientRun -- nil means no chain status has been reported yet
	if status == nil {
		return managed.ChainStatus{}
	}
	return *status
}

// finished reports whether the client's goroutine has returned, read from
// done, so an answer that says stopped states what the goroutine did.
func (r *managedClientRun) finished() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

// state answers what this client is doing. A client that returned holds no
// connection, whatever it last reported.
func (r *managedClientRun) state() managed.ClientState {
	running := !r.finished()
	if !running {
		return managed.ClientState{}
	}
	return managed.ClientState{
		Running: running, Connected: r.connected.Load(), Holding: r.holding.Load(),
		HubAnswer: r.lastHubAnswer(), LastFailure: r.loadLastFailure(),
		Chain: r.loadChainStatus(),
	}
}

// stoppingState answers what this client is doing while a stop joins it: it
// is stopping until its goroutine returns, with the connection it still holds.
func (r *managedClientRun) stoppingState() managed.ClientState {
	state := r.state()
	state.Stopping = state.Running
	state.Running = false
	return state
}

// newManagedClientOwner answers the owner of a managed daemon's hub client.
// It starts nothing: startAtBoot and startWith do.
func newManagedClientOwner(build ManagedClientBuilder, wire func(*managed.ClientConfig)) *managedClientOwner {
	return &managedClientOwner{
		build:    build,
		wire:     wire,
		run:      managed.RunManagedClient,
		wakePing: make(chan struct{}, 1),
	}
}

// target is what the fleet commands reach this owner through
// (managed.InstallFleetTarget).
func (o *managedClientOwner) target() *managed.FleetTarget {
	return &managed.FleetTarget{StartClient: o.startWith, StopClient: o.stopWith, ClientState: o.reportedState}
}

// reportedState is state with what the running configuration lets the hub run, and
// how many commands of the hub do not stop. The daemon knows both whether or not a
// client runs.
func (o *managedClientOwner) reportedState() managed.ClientState {
	state := o.state()
	state.RelayGrant = liveRelayGrant()
	o.mu.Lock()
	pool := o.relayPool
	o.mu.Unlock()
	state.RelayHeld = pool.Held()
	return state
}

// relaySlots answers the pool every client of this owner shares, and makes it for
// the first one.
func (o *managedClientOwner) relaySlots() *managed.RelayPool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.relayPool != nil {
		return o.relayPool
	}
	if reg := registry.GetMetricsRegistry(); reg != nil {
		managed.SetRelayPanicMetrics(reg)
	}
	o.relayPool = managed.NewRelayPool()
	return o.relayPool
}

// startAtBoot starts the hub client the configuration at boot asks for. A
// configuration that names no hub starts none, and neither does one whose hub
// block cannot be read: the daemon runs either way, and `request fleet enable`
// starts the client once the configuration names a hub.
func (o *managedClientOwner) startAtBoot() {
	_, err := o.startWith(noFlagWrite)
	if err == nil {
		return
	}
	if errors.Is(err, managed.ErrNoHubClient) {
		slogutil.Logger("daemon.managed").Info("the configuration names no plugin hub client block, so this managed daemon starts no hub client")
		return
	}
	slogutil.Logger("daemon.managed").Warn("the hub client could not be built from the configuration, so this daemon runs with no hub client; "+
		"correct the plugin hub block, then check it with: ze config validate",
		"code", diagnostic.CodeConfigHubInvalid, "error", err)
}

// startWith runs storeFlag, then builds a hub client from the configuration
// the store holds now and starts it, under op. When storeFlag fails it answers
// that error unchanged and touches no client. It answers false, with no error,
// when a client already runs: nothing was built and nothing was started.
func (o *managedClientOwner) startWith(storeFlag func() error) (bool, error) {
	o.op.Lock()
	defer o.op.Unlock()

	if err := storeFlag(); err != nil {
		return false, err
	}
	if !o.claimSlot() {
		return false, nil
	}
	o.mu.Lock()
	ended := o.ended
	o.mu.Unlock()
	if ended {
		return false, errManagedOwnerEnded
	}

	// The build reads the store, so it runs outside mu: op keeps every other
	// start, stop and shutdown out until the client is in the slot.
	client, err := o.build()
	if err != nil {
		return false, err
	}
	o.wire(client)
	client.RelayPool = o.relaySlots()
	// Drain any stale wakeup signal buffered before this client starts.
	select {
	case <-o.wakePing:
	default:
	}
	client.WakePing = o.wakePing
	o.mu.Lock()
	if !o.grantKnown && client.RelayGrant != nil {
		o.grant = client.RelayGrant()
		o.grantKnown = true
	}
	o.mu.Unlock()
	run := &managedClientRun{done: make(chan struct{})}
	client.OnConnection = run.storeConnection
	client.OnSessionFailure = run.storeSessionFailure
	client.OnHold = run.holding.Store
	client.OnHubAnswer = run.storeHubAnswer
	client.OnChainState = run.storeChainStatus
	ctx, cancel := context.WithCancel(context.Background())
	run.cancel = cancel
	go o.serve(ctx, run, client)

	o.mu.Lock()
	o.running = run
	o.mu.Unlock()
	return true, nil
}

// claimSlot reports whether the running slot is free for a start: a client
// that returned on its own is cleared from it, one that runs keeps it. The
// caller MUST hold op.
func (o *managedClientOwner) claimSlot() bool {
	o.mu.Lock()
	defer o.mu.Unlock()

	previous := o.running
	if previous == nil {
		return true
	}
	if !previous.finished() {
		return false
	}
	// The client returned on its own. Its goroutine is gone, so the slot is
	// free once its context is released.
	previous.cancel()
	o.running = nil
	return true
}

// serve runs one client until its context is canceled or it ends on its own,
// then closes done. It MUST be the only goroutine started for run (startWith
// does).
func (o *managedClientOwner) serve(ctx context.Context, run *managedClientRun, client *managed.ClientConfig) {
	defer close(run.done)
	o.run(ctx, client)
}

// stopWith runs storeFlag, then ends the running client and returns once its
// goroutine has ended, under op. It answers the client's state before the
// stop; with no client it answers the zero state and stops nothing. When
// storeFlag fails it answers that error unchanged and touches no client.
func (o *managedClientOwner) stopWith(storeFlag func() error) (managed.ClientState, error) {
	o.op.Lock()
	defer o.op.Unlock()

	if err := storeFlag(); err != nil {
		return managed.ClientState{}, err
	}
	return o.join(), nil
}

// initGrant records the boot configuration's relay grant so subsequent reloads
// detect grant additions, changes, and removals accurately.
func (o *managedClientOwner) initGrant(tree *zeconfig.Tree) {
	if o == nil {
		return
	}
	grant := managed.RelayGrantOf(tree)
	o.mu.Lock()
	o.grant = grant
	o.grantKnown = true
	o.mu.Unlock()
}

// onReload refreshes the cached relay grant for tree, cancels any running hub
// commands whose grant was changed or withdrawn (AC-16), and wakes the client's
// heartbeat loop immediately when the granted profile changed.
func (o *managedClientOwner) onReload(tree *zeconfig.Tree) {
	o.publishGrant(tree, 0)
}

// publishGrant records tree's relay grant if order is zero or newer than any
// already published order, cancels running hub commands whose grant was changed
// or withdrawn, and wakes the heartbeat loop immediately when the grant changed.
// Locks only o.mu so reload tail publication completes even when o.op is held.
func (o *managedClientOwner) publishGrant(tree *zeconfig.Tree, order uint64) bool {
	if o == nil {
		return false
	}
	next := managed.RelayGrantOf(tree)

	o.mu.Lock()
	if order > 0 && order <= o.grantOrder {
		o.mu.Unlock()
		return false
	}
	if order > o.grantOrder {
		o.grantOrder = order
	}
	prevProfile, prevGranted := o.grant.Profile()
	wasKnown := o.grantKnown
	o.grant = next
	o.grantKnown = true
	lastRelayGrant.Store(&resolvedRelayGrant{tree: tree, grant: next, order: o.grantOrder})
	pool := o.relayPool
	o.mu.Unlock()

	nextProfile, nextGranted := next.Profile()
	if prevGranted && (!nextGranted || prevProfile != nextProfile) && pool != nil {
		pool.CancelWithdrawn()
	}
	if (wasKnown && (prevGranted != nextGranted || prevProfile != nextProfile)) || (!wasKnown && nextGranted) {
		select {
		case o.wakePing <- struct{}{}:
		default:
		}
	}
	return true
}

// shutdown is a stop for a daemon that is stopping: the client is ended and
// joined, the workers of its relay slots end, and every later start is refused.
// The daemon MUST call it before it returns the store, and MUST withdraw the
// fleet target first.
//
// Only the wait for the commands of the hub that still run is bounded
// (managed.RelayPool.Close). Two waits around it are not. join waits for the
// client, which can be writing a configuration to the store, and the close of the
// store that follows shutdown waits for every write to it. A command that hangs
// while it holds a lock of the store therefore holds the stop too. One that hangs
// without it is left to the end of the process, and the closed store refuses each
// access it makes (fs.ErrClosed).
func (o *managedClientOwner) shutdown() {
	o.op.Lock()
	defer o.op.Unlock()

	o.mu.Lock()
	o.ended = true
	pool := o.relayPool
	o.mu.Unlock()
	o.join()
	if pool != nil {
		pool.Close()
	}
}

// join takes the running client out of its slot under mu and marks it
// stopping, then cancels it and waits for its goroutine with mu released, so
// state answers during the wait. It answers the client's state before the
// cancel. The caller MUST hold op.
func (o *managedClientOwner) join() managed.ClientState {
	o.mu.Lock()
	run := o.running
	if run == nil {
		o.mu.Unlock()
		return managed.ClientState{}
	}
	before := run.state()
	o.running = nil
	o.stopping = run
	o.mu.Unlock()

	run.cancel()
	<-run.done

	o.mu.Lock()
	o.stopping = nil
	o.mu.Unlock()
	return before
}

// state answers what the hub client is doing now. It never waits on a client:
// a client being stopped answers Stopping, with the connection it still holds.
func (o *managedClientOwner) state() managed.ClientState {
	o.mu.Lock()
	defer o.mu.Unlock()

	if run := o.stopping; run != nil {
		return run.stoppingState()
	}
	run := o.running
	// refuse-by-default: guards managedClientOwner -- a nil running slot is the no-client state a stop and a boot with no hub block leave, and the answer names it as not running
	if run == nil {
		return managed.ClientState{}
	}
	return run.state()
}
