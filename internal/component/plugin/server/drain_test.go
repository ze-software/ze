// Tests for the stop drain fan-out (drain.go) and the Stage 1 drain
// declaration check (startup.go validateDrainDecl).
// VALIDATES: spec-daemon-drain-before-stop AC-2, AC-3, AC-4, AC-6 (abort),
// AC-8 (live generations only), AC-13 (b), AC-35 (e), Data Flow step 4.2, and
// spec-vrf-5-dynamic AC-5 / R-1 (repeatable BeginInstanceDrain with zero
// shutdown side effects and immediate preemption of an in-flight scoped call by
// BeginDrain).
// PREVENTS: a sequential fan-out, a late plugin blocking its caller or the
// stop, a call dropped at the deadline, a budget the daemon cannot honor, and
// live instance drains latching daemon shutdown or blocking whole-daemon stop.

package server

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// startTestCaller builds and starts one drain caller over call, and returns it
// with the function that ends its generation (cancel, then wait for run).
func startTestCaller(t *testing.T, plugin string, budget time.Duration, call drainCallFunc) (*drainCaller, func()) {
	t.Helper()
	caller := newDrainCaller(plugin, budget, call)
	ctx, cancel := context.WithCancel(context.Background())
	go caller.run(ctx)
	stop := func() {
		cancel()
		<-caller.done
	}
	t.Cleanup(stop)
	return caller, stop
}

func holdCall(hold time.Duration) drainCallFunc {
	return func(ctx context.Context, _ *rpc.DrainInput) error {
		select {
		case <-time.After(hold):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func stopInput(deadline time.Time) rpc.DrainInput {
	return rpc.DrainInput{Kind: rpc.DrainKindStop, Deadline: deadline}
}

// TestDrainCallersOverlap proves AC-2: two plugins each holding their drain
// 2 s are drained in parallel, through their two callers, so the round ends
// in under 3 s rather than 4 s.
func TestDrainCallersOverlap(t *testing.T) {
	first, _ := startTestCaller(t, "first", 5*time.Second, holdCall(2*time.Second))
	second, _ := startTestCaller(t, "second", 5*time.Second, holdCall(2*time.Second))
	round := &DrainRound{callers: []*drainCaller{first, second}}

	deadline := time.Now().Add(5 * time.Second)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()

	start := time.Now()
	result := round.Run(ctx, stopInput(deadline))
	elapsed := time.Since(start)

	if elapsed >= 3*time.Second {
		t.Fatalf("two 2 s drains took %v: the callers did not overlap", elapsed)
	}
	if !slices.Equal(result.Answered, []string{"first", "second"}) {
		t.Fatalf("answered %v, want both plugins", result.Answered)
	}
}

// TestDrainCollectDeadlineNamesLatePlugin proves AC-3: a plugin that never
// answers is named late at the deadline; one that answers after the deadline
// posts into its abandoned reply channel without blocking, and its caller
// then serves a next request.
func TestDrainCollectDeadlineNamesLatePlugin(t *testing.T) {
	never := make(chan struct{})
	silent, _ := startTestCaller(t, "silent", time.Second, func(ctx context.Context, _ *rpc.DrainInput) error {
		select {
		case <-never:
		case <-ctx.Done():
		}
		return ctx.Err()
	})
	answeredLate := make(chan struct{})
	calls := 0
	tardy, _ := startTestCaller(t, "tardy", time.Second, func(_ context.Context, _ *rpc.DrainInput) error {
		calls++
		if calls == 1 {
			time.Sleep(600 * time.Millisecond)
			close(answeredLate)
		}
		return nil
	})
	round := &DrainRound{callers: []*drainCaller{silent, tardy}}

	deadline := time.Now().Add(300 * time.Millisecond)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()

	result := round.Run(ctx, stopInput(deadline))
	if result.Aborted {
		t.Fatal("a deadline was reported as an abort")
	}
	if !slices.Equal(result.Late, []string{"silent", "tardy"}) {
		t.Fatalf("late %v, want silent and tardy", result.Late)
	}

	select {
	case <-answeredLate:
	case <-time.After(5 * time.Second):
		t.Fatal("the late answer never completed")
	}

	// The caller is free again: its late post did not block it.
	next := &DrainRound{callers: []*drainCaller{tardy}}
	nextDeadline := time.Now().Add(2 * time.Second)
	nextCtx, nextCancel := context.WithDeadline(context.Background(), nextDeadline)
	defer nextCancel()
	if got := next.Run(nextCtx, stopInput(nextDeadline)); !slices.Equal(got.Answered, []string{"tardy"}) {
		t.Fatalf("after a late answer the caller served %+v, want an answer", got)
	}
}

// silentCall never answers its drain: it returns only when its caller's
// generation ends.
func silentCall(ctx context.Context, _ *rpc.DrainInput) error {
	<-ctx.Done()
	return ctx.Err()
}

// TestDrainLatePluginCutAtItsOwnBudget proves AC-3 on a daemon running BGP:
// with a 60 s plugin that answers at once (BGP's budget, which sets the round's
// deadline at 60 s) and a 2 s plugin that never answers, the round ends about
// 2 s after it started, not at the 60 s round deadline, and names the silent
// plugin late.
// PREVENTS: one plugin's long budget holding the stop for a plugin that never
// answers (drain-plugin-never-replies.ci timing out at 60 s).
func TestDrainLatePluginCutAtItsOwnBudget(t *testing.T) {
	bgp, _ := startTestCaller(t, "bgp", 60*time.Second, holdCall(0))
	silent, _ := startTestCaller(t, "silent", 2*time.Second, silentCall)
	round := &DrainRound{callers: []*drainCaller{bgp, silent}}

	deadline := time.Now().Add(60 * time.Second)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()

	start := time.Now()
	result := round.Run(ctx, stopInput(deadline))
	elapsed := time.Since(start)

	if elapsed < 2*time.Second {
		t.Fatalf("the round ended after %v, before the silent plugin's 2 s budget", elapsed)
	}
	if elapsed >= 3*time.Second {
		t.Fatalf("the round took %v: the silent plugin was not cut at its 2 s budget", elapsed)
	}
	if result.Aborted {
		t.Fatal("a plugin deadline was reported as an abort")
	}
	if !slices.Equal(result.Late, []string{"silent"}) {
		t.Fatalf("late %v, want silent", result.Late)
	}
	if !slices.Equal(result.Answered, []string{"bgp"}) {
		t.Fatalf("answered %v, want bgp", result.Answered)
	}
}

// TestDrainSlowPluginWithinItsBudgetNotCut proves the other half of AC-3: a
// plugin still draining within its own budget is waited for, although a
// plugin with a shorter budget was already cut, and a quick plugin read after
// it is still counted as answered.
// PREVENTS: one deadline for the whole round, taken from the shortest budget.
func TestDrainSlowPluginWithinItsBudgetNotCut(t *testing.T) {
	slow, _ := startTestCaller(t, "a-slow", 2*time.Second, holdCall(600*time.Millisecond))
	quick, _ := startTestCaller(t, "b-quick", 200*time.Millisecond, holdCall(0))
	silent, _ := startTestCaller(t, "c-silent", 300*time.Millisecond, silentCall)
	round := &DrainRound{callers: []*drainCaller{slow, quick, silent}}

	deadline := time.Now().Add(5 * time.Second)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()

	start := time.Now()
	result := round.Run(ctx, stopInput(deadline))
	elapsed := time.Since(start)

	if !slices.Equal(result.Answered, []string{"a-slow", "b-quick"}) {
		t.Fatalf("answered %v, want a-slow and b-quick", result.Answered)
	}
	if !slices.Equal(result.Late, []string{"c-silent"}) {
		t.Fatalf("late %v, want c-silent", result.Late)
	}
	if elapsed < 600*time.Millisecond {
		t.Fatalf("the round ended after %v, before the slow plugin answered", elapsed)
	}
	if elapsed >= 2*time.Second {
		t.Fatalf("the round took %v, past the slow plugin's answer", elapsed)
	}
}

// TestDrainAnswerAfterItsDeadlineIsLate proves AC-3's late reply: a plugin that
// answers after its own deadline, while the round still waits for a plugin
// with a longer budget, is named late and not counted as an answer.
// PREVENTS: judging an answer by the moment the round reads it: after the
// longer wait the late answer is waiting in its channel and would count as in
// time.
func TestDrainAnswerAfterItsDeadlineIsLate(t *testing.T) {
	slow, _ := startTestCaller(t, "a-slow", 2*time.Second, holdCall(800*time.Millisecond))
	tardy, _ := startTestCaller(t, "b-tardy", 200*time.Millisecond, holdCall(400*time.Millisecond))
	round := &DrainRound{callers: []*drainCaller{slow, tardy}}

	deadline := time.Now().Add(5 * time.Second)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()

	result := round.Run(ctx, stopInput(deadline))
	if !slices.Equal(result.Answered, []string{"a-slow"}) {
		t.Fatalf("answered %v, want a-slow alone", result.Answered)
	}
	if !slices.Equal(result.Late, []string{"b-tardy"}) {
		t.Fatalf("late %v, want b-tardy", result.Late)
	}
}

// TestDrainRequestCarriesPluginDeadline proves each plugin's request carries
// its own deadline: its budget counted from the drain start, never later than
// the round's deadline.
func TestDrainRequestCarriesPluginDeadline(t *testing.T) {
	recordDeadline := func(got chan<- time.Time) drainCallFunc {
		return func(_ context.Context, input *rpc.DrainInput) error {
			got <- input.Deadline
			return nil
		}
	}
	shortGot := make(chan time.Time, 1)
	longGot := make(chan time.Time, 1)
	short, _ := startTestCaller(t, "short", 300*time.Millisecond, recordDeadline(shortGot))
	long, _ := startTestCaller(t, "long", 10*time.Second, recordDeadline(longGot))
	round := &DrainRound{callers: []*drainCaller{long, short}}

	deadline := time.Now().Add(time.Second)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()

	before := time.Now()
	round.Run(ctx, stopInput(deadline))
	after := time.Now()

	shortDeadline := <-shortGot
	if earliest := before.Add(300 * time.Millisecond); shortDeadline.Before(earliest) {
		t.Fatalf("short plugin's deadline %v is before its 300 ms budget from the drain start, %v", shortDeadline, earliest)
	}
	if latest := after.Add(300 * time.Millisecond); shortDeadline.After(latest) {
		t.Fatalf("short plugin's deadline %v is after its 300 ms budget from the drain start, %v", shortDeadline, latest)
	}
	if longDeadline := <-longGot; !longDeadline.Equal(deadline) {
		t.Fatalf("long plugin's deadline %v, want the round's deadline %v", longDeadline, deadline)
	}
}

// TestDrainCallerCallOutlivesDeadline proves Data Flow step 4.2: the call
// runs under the caller's context, so it is still running after the drain
// deadline passed and is not canceled by it.
func TestDrainCallerCallOutlivesDeadline(t *testing.T) {
	callCtxErr := make(chan error, 1)
	caller, _ := startTestCaller(t, "slow", time.Second, func(ctx context.Context, _ *rpc.DrainInput) error {
		time.Sleep(300 * time.Millisecond)
		callCtxErr <- ctx.Err()
		return nil
	})
	round := &DrainRound{callers: []*drainCaller{caller}}

	deadline := time.Now().Add(50 * time.Millisecond)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	round.Run(ctx, stopInput(deadline))

	select {
	case err := <-callCtxErr:
		if err != nil {
			t.Fatalf("the call's context ended with the drain deadline: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the call never finished")
	}
}

// TestDrainCollectCancelAborts proves the abort half of AC-6: canceling the
// drain context (a signal) stops the reading at once and reports an abort.
func TestDrainCollectCancelAborts(t *testing.T) {
	caller, _ := startTestCaller(t, "held", 30*time.Second, holdCall(30*time.Second))
	round := &DrainRound{callers: []*drainCaller{caller}}

	deadline := time.Now().Add(30 * time.Second)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	time.AfterFunc(100*time.Millisecond, cancel)

	start := time.Now()
	result := round.Run(ctx, stopInput(deadline))
	if !result.Aborted {
		t.Fatalf("cancel was not reported as an abort: %+v", result)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("the abort took %v", elapsed)
	}
}

// TestDrainAllZeroWaitsUnderBound proves AC-13 (b): plugins whose drain
// answers at once leave the stop as fast as before the drain existed.
func TestDrainAllZeroWaitsUnderBound(t *testing.T) {
	first, _ := startTestCaller(t, "first", time.Second, holdCall(0))
	second, _ := startTestCaller(t, "second", time.Second, holdCall(0))
	round := &DrainRound{callers: []*drainCaller{first, second}}

	deadline := time.Now().Add(time.Second)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()

	start := time.Now()
	round.Run(ctx, stopInput(deadline))
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("zero-wait drain took %v", elapsed)
	}
}

// TestDrainCallerSetLiveGenerationsOnly proves the AC-8 failure case: a
// plugin whose generation ended is not in the snapshot; a caller that ended
// after the snapshot is reported failed by name, never late, and its send
// does not block.
func TestDrainCallerSetLiveGenerationsOnly(t *testing.T) {
	s := &Server{}
	live, _ := startTestCaller(t, "live", time.Second, holdCall(0))
	gone, stopGone := startTestCaller(t, "gone", time.Second, holdCall(0))
	s.addDrainCaller(nil, live)

	if got := s.BeginDrain().Plugins(); got != 1 {
		t.Fatalf("snapshot holds %d plugins, want 1", got)
	}

	// The control's caller ends between the snapshot and the send.
	stopGone()
	round := &DrainRound{callers: []*drainCaller{live, gone}}
	deadline := time.Now().Add(2 * time.Second)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()

	result := round.Run(ctx, stopInput(deadline))
	if !slices.Equal(result.Failed, []string{"gone"}) {
		t.Fatalf("failed %v, want gone", result.Failed)
	}
	if len(result.Late) != 0 {
		t.Fatalf("a returned caller was named late: %v", result.Late)
	}
	if !slices.Equal(result.Answered, []string{"live"}) {
		t.Fatalf("answered %v, want live", result.Answered)
	}
}

// TestDrainStartsNoGoroutine proves AC-35 (e): the round starts no goroutine,
// because the callers are already running; and none runs after its
// generation ends.
func TestDrainStartsNoGoroutine(t *testing.T) {
	gate := make(chan struct{})
	call := func(context.Context, *rpc.DrainInput) error {
		<-gate
		return nil
	}
	first, stopFirst := startTestCaller(t, "first", time.Second, call)
	second, stopSecond := startTestCaller(t, "second", time.Second, call)
	round := &DrainRound{callers: []*drainCaller{first, second}}

	before := runtime.NumGoroutine()
	deadline := time.Now().Add(5 * time.Second)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()

	during := make(chan int, 1)
	time.AfterFunc(100*time.Millisecond, func() {
		during <- runtime.NumGoroutine()
		close(gate)
	})
	round.Run(ctx, stopInput(deadline))

	// The AfterFunc timer runs on its own goroutine for the sample.
	if got := <-during; got > before+1 {
		t.Fatalf("goroutines during the drain %d, before %d", got, before)
	}

	stopFirst()
	stopSecond()
	for _, caller := range []*drainCaller{first, second} {
		select {
		case <-caller.done:
		default:
			t.Fatalf("caller %s still running after its generation ended", caller.plugin)
		}
	}
}

// TestDrainRoundBudgetMax checks the hub's deadline input: the largest budget.
func TestDrainRoundBudgetMax(t *testing.T) {
	round := &DrainRound{callers: []*drainCaller{
		newDrainCaller("a", 2*time.Second, holdCall(0)),
		newDrainCaller("b", 7*time.Second, holdCall(0)),
	}}
	if got := round.BudgetMax(); got != 7*time.Second {
		t.Fatalf("budget max %v, want 7s", got)
	}
	if got := (&DrainRound{}).BudgetMax(); got != 0 {
		t.Fatalf("empty round budget max %v, want 0", got)
	}
}

// TestDrainBudgetAboveCeilingRefused proves AC-4: a Stage 1 budget above the
// ceiling is refused, naming the plugin, the budget and the ceiling; the
// ceiling itself is accepted.
func TestDrainBudgetAboveCeilingRefused(t *testing.T) {
	err := stage1.ValidateDrainDecl("p1", rpc.DrainCeilingSeconds+1, true)
	if err == nil {
		t.Fatal("a budget above the ceiling was accepted")
	}
	want := `plugin "p1" declares drain-budget 61 s, above the daemon drain ceiling of 60 s`
	if err.Error() != want {
		t.Fatalf("refusal %q, want %q", err, want)
	}
	if err := stage1.ValidateDrainDecl("p1", rpc.DrainCeilingSeconds, true); err != nil {
		t.Fatalf("the ceiling itself was refused: %v", err)
	}
	if err := stage1.ValidateDrainDecl("p1", -1, true); err == nil {
		t.Fatal("a negative budget was accepted")
	}
}

// TestDrainBudgetWithoutHandlerRefused proves AC-4's second half: a budget
// with no drain handler is refused; no budget needs no handler.
func TestDrainBudgetWithoutHandlerRefused(t *testing.T) {
	err := stage1.ValidateDrainDecl("p2", 5, false)
	if err == nil {
		t.Fatal("a budget with no handler was accepted")
	}
	want := `plugin "p2" declares drain-budget 5 s (daemon drain ceiling 60 s) and no drain handler`
	if err.Error() != want {
		t.Fatalf("refusal %q, want %q", err, want)
	}
	if err := stage1.ValidateDrainDecl("p2", 0, false); err != nil {
		t.Fatalf("no budget and no handler was refused: %v", err)
	}
}

// TestBeginInstanceDrainAndPreemptByStop proves AC-5 and R-1: repeated
// BeginInstanceDrain rounds pass scoped NetworkInstances without triggering
// Server shutdown state (stopUnderWay, drainBegan, reload admission closure),
// empty instance slices return empty rounds, and BeginDrain immediately
// cancels an in-flight scoped call so drainCaller.run unblocks and dispatches
// the whole-daemon stop drain.
func TestBeginInstanceDrainAndPreemptByStop(t *testing.T) {
	s := &Server{shutdownRequested: make(chan struct{})}

	scopedEntered := make(chan []string, 4)
	scopedCanceled := make(chan struct{}, 1)
	stopCalled := make(chan rpc.DrainInput, 1)
	stopCtxErr := make(chan error, 1)

	caller, _ := startTestCaller(t, "bgp", 30*time.Second, func(ctx context.Context, input *rpc.DrainInput) error {
		if input.IsInstanceScoped() {
			scopedEntered <- slices.Clone(input.NetworkInstances)
			if slices.Equal(input.NetworkInstances, []string{"vrf-c"}) {
				<-ctx.Done()
				scopedCanceled <- struct{}{}
				return ctx.Err()
			}
			return nil
		}
		stopCtxErr <- ctx.Err()
		stopCalled <- *input
		return nil
	})
	caller.instanceAware = true
	s.addDrainCaller(&process.Process{}, caller)

	// Empty instance list yields an empty round without touching server state.
	if empty := s.BeginInstanceDrain(context.Background(), nil); empty.Plugins() != 0 {
		t.Fatalf("empty instances returned %d plugins, want 0", empty.Plugins())
	}

	// 1. Two sequential scoped instance drains succeed with zero shutdown side effects.
	for _, vrf := range []string{"vrf-a", "vrf-b"} {
		round := s.BeginInstanceDrain(context.Background(), []string{vrf})
		if round.Plugins() != 1 {
			t.Fatalf("scoped round for %s got %d plugins, want 1", vrf, round.Plugins())
		}
		deadline := time.Now().Add(2 * time.Second)
		ctx, cancel := context.WithDeadline(context.Background(), deadline)
		res := round.Run(ctx, rpc.DrainInput{Kind: rpc.DrainKindStop, Deadline: deadline})
		cancel()

		if !slices.Equal(res.Answered, []string{"bgp"}) || res.Aborted || len(res.Failed) != 0 || len(res.Late) != 0 {
			t.Fatalf("scoped round %s unexpected result: %+v", vrf, res)
		}
		got := <-scopedEntered
		if !slices.Equal(got, []string{vrf}) {
			t.Fatalf("call saw instances %v, want [%s]", got, vrf)
		}
		if s.stopUnderWay() {
			t.Fatalf("BeginInstanceDrain(%s) triggered stopUnderWay", vrf)
		}
		if s.drainBegan.Load() {
			t.Fatalf("BeginInstanceDrain(%s) set drainBegan", vrf)
		}
		if !s.reload.tryAcquire() {
			t.Fatalf("BeginInstanceDrain(%s) closed reload admission: %v", vrf, s.reload.admissionError())
		}
		s.reload.release()
	}

	// 2. Start a held scoped drain (vrf-c), then preempt it with BeginDrain.
	heldRound := s.BeginInstanceDrain(context.Background(), []string{"vrf-c"})
	if heldRound.Plugins() != 1 {
		t.Fatalf("held scoped round got %d plugins, want 1", heldRound.Plugins())
	}
	heldDeadline := time.Now().Add(20 * time.Second)
	heldCtx, heldCancel := context.WithDeadline(context.Background(), heldDeadline)
	defer heldCancel()
	heldResCh := make(chan DrainResult, 1)
	go func() {
		heldResCh <- heldRound.Run(heldCtx, rpc.DrainInput{Kind: rpc.DrainKindStop, Deadline: heldDeadline})
	}()

	got := <-scopedEntered
	if !slices.Equal(got, []string{"vrf-c"}) {
		t.Fatalf("held call saw %v, want [vrf-c]", got)
	}

	stopStart := time.Now()
	stopRound := s.BeginDrain()
	if stopRound.Plugins() != 1 {
		t.Fatalf("BeginDrain got %d plugins, want 1", stopRound.Plugins())
	}
	if !s.stopUnderWay() || !s.drainBegan.Load() || s.reload.tryAcquire() || !errors.Is(s.reload.admissionError(), transaction.ErrShutdown) {
		t.Fatal("BeginDrain did not seal server shutdown state")
	}

	select {
	case <-scopedCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("BeginDrain did not cancel in-flight scoped call context")
	}

	select {
	case heldRes := <-heldResCh:
		if !heldRes.Aborted {
			t.Fatalf("preempted scoped round expected Aborted=true, got %+v", heldRes)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("preempted scoped round did not return promptly")
	}

	stopDeadline := time.Now().Add(5 * time.Second)
	stopCtx, stopCancel := context.WithDeadline(context.Background(), stopDeadline)
	defer stopCancel()
	stopRes := stopRound.Run(stopCtx, stopInput(stopDeadline))
	if elapsed := time.Since(stopStart); elapsed > 2*time.Second {
		t.Fatalf("BeginDrain took %v after preempting scoped drain", elapsed)
	}
	if !slices.Equal(stopRes.Answered, []string{"bgp"}) || stopRes.Aborted || len(stopRes.Failed) != 0 || len(stopRes.Late) != 0 {
		t.Fatalf("stop round unexpected result: %+v", stopRes)
	}
	if err := <-stopCtxErr; err != nil {
		t.Fatalf("stop call context ended unexpectedly: %v", err)
	}
	if stopIn := <-stopCalled; stopIn.IsInstanceScoped() {
		t.Fatalf("stop call carried NetworkInstances %v", stopIn.NetworkInstances)
	}

	// 3. BeginInstanceDrain after BeginDrain returns an empty round.
	if after := s.BeginInstanceDrain(context.Background(), []string{"vrf-d"}); after.Plugins() != 0 {
		t.Fatalf("BeginInstanceDrain after BeginDrain returned %d plugins, want 0", after.Plugins())
	}
}

// TestBeginInstanceDrainSkipsNonInstanceCallers proves A-2: host-only and
// unscoped external plugins without a `network/instance/*/` owned root are
// skipped by BeginInstanceDrain while still drained by whole-daemon BeginDrain.
func TestBeginInstanceDrainSkipsNonInstanceCallers(t *testing.T) {
	if !hasInstanceConfigRoot([]string{"bgp", "network/instance/*/bgp"}, nil) {
		t.Fatal("hasInstanceConfigRoot missed network/instance/*/bgp")
	}
	if hasInstanceConfigRoot([]string{"interface", "network/instance/*/read"}, []string{"network/instance/*/read"}) {
		t.Fatal("hasInstanceConfigRoot matched read-only ConfigReads root")
	}
	if hasInstanceConfigRoot([]string{"ddos", "container", "environment"}, nil) {
		t.Fatal("hasInstanceConfigRoot matched host-only roots")
	}

	s := &Server{shutdownRequested: make(chan struct{})}
	var hostScopedCalls, hostStopCalls int
	hostCaller, _ := startTestCaller(t, "ntp", 5*time.Second, func(_ context.Context, input *rpc.DrainInput) error {
		if input.IsInstanceScoped() {
			hostScopedCalls++
			return nil
		}
		hostStopCalls++
		return nil
	})
	// hostCaller.instanceAware intentionally remains false.
	s.addDrainCaller(&process.Process{}, hostCaller)

	bgpCaller, _ := startTestCaller(t, "bgp", 5*time.Second, func(_ context.Context, input *rpc.DrainInput) error {
		return nil
	})
	bgpCaller.instanceAware = true
	s.addDrainCaller(&process.Process{}, bgpCaller)

	scoped := s.BeginInstanceDrain(context.Background(), []string{"vrf-a"})
	if scoped.Plugins() != 1 {
		t.Fatalf("BeginInstanceDrain got %d plugins, want 1 (instance-aware only)", scoped.Plugins())
	}
	deadline := time.Now().Add(2 * time.Second)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	res := scoped.Run(ctx, rpc.DrainInput{Kind: rpc.DrainKindStop, Deadline: deadline})
	cancel()
	if !slices.Equal(res.Answered, []string{"bgp"}) {
		t.Fatalf("BeginInstanceDrain answered %v, want [bgp]", res.Answered)
	}
	if hostScopedCalls != 0 {
		t.Fatalf("host-only plugin received %d scoped drain calls, want 0", hostScopedCalls)
	}

	stop := s.BeginDrain()
	if stop.Plugins() != 2 {
		t.Fatalf("BeginDrain got %d plugins, want 2", stop.Plugins())
	}
	stopDeadline := time.Now().Add(2 * time.Second)
	stopCtx, stopCancel := context.WithDeadline(context.Background(), stopDeadline)
	stopRes := stop.Run(stopCtx, stopInput(stopDeadline))
	stopCancel()
	if !slices.Equal(stopRes.Answered, []string{"bgp", "ntp"}) || hostStopCalls != 1 {
		t.Fatalf("BeginDrain result %+v hostStopCalls=%d, want [bgp ntp] and 1", stopRes, hostStopCalls)
	}
}
