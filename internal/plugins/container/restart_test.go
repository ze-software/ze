// Design: docs/architecture/container/runtime.md -- restart policy, backoff, reload diffing, restart command

package container

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// fakeTimer records scheduled timers without sleeping so restart backoff tests
// run instantaneously and deterministically.
type fakeTimer struct {
	mu      sync.Mutex
	delay   time.Duration
	stopped bool
}

func (ft *fakeTimer) Stop() bool {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	wasActive := !ft.stopped
	ft.stopped = true
	return wasActive
}

type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakeTimer
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) current() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func (c *fakeClock) after(d time.Duration, _ func()) timerHandle {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeTimer{delay: d}
	c.timers = append(c.timers, t)
	return t
}

func (c *fakeClock) delays() []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]time.Duration, len(c.timers))
	for i, t := range c.timers {
		out[i] = t.delay
	}
	return out
}

// TestRestartDelayDoublesAndResets proves the exponential backoff sequence
// 1s, 2s, 4s, 8s, 16s, 30s (capped at 30s), and that a continuous run of at
// least 60 seconds resets the delay back to 1s (AC-10).
func TestRestartDelayDoublesAndResets(t *testing.T) {
	// Pure sequence check.
	want := []time.Duration{
		1 * time.Second,
		2 * time.Second,
		4 * time.Second,
		8 * time.Second,
		16 * time.Second,
		30 * time.Second,
		30 * time.Second,
	}
	var current time.Duration
	for i, w := range want {
		current = nextRestartDelay(current)
		if current != w {
			t.Fatalf("step %d: nextRestartDelay = %s, want %s", i, current, w)
		}
	}

	// Driven through supervisor watch with injectable clock and timer.
	clock := newFakeClock()
	lib := &talkingLibrary{}
	store := &fakeStore{}
	store.setAnswer(readyImage())
	sup := newSupervisor(slogutil.DiscardLogger(), lib, storeFactoryOf(store), nil)
	sup.now = clock.current
	sup.afterFunc = clock.after
	t.Cleanup(sup.close)

	if err := sup.install(configOf(instanceConfig{name: "flapper", enabled: true, restart: restartPolicyOnFailure})); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	ctx := context.Background()
	for range 6 {
		if _, err := sup.start(ctx, "flapper"); err != nil {
			t.Fatalf("start failed: %v", err)
		}
		clock.advance(5 * time.Second)
		endWithin(t, sup, "flapper", lib.last(), 1)
		if state, known := sup.state("flapper"); !known || state != StateRestarting {
			t.Fatalf("expected restarting state, got %s (known=%v)", state, known)
		}
	}
	gotDelays := clock.delays()
	wantDelays := want[:6]
	if !slices.Equal(gotDelays, wantDelays) {
		t.Fatalf("recorded backoff delays = %v, want %v", gotDelays, wantDelays)
	}

	// Run continuously for >= 60s, then fail: delay must reset to 1s.
	if _, err := sup.start(ctx, "flapper"); err != nil {
		t.Fatalf("start after cap failed: %v", err)
	}
	clock.advance(restartStableRun)
	endWithin(t, sup, "flapper", lib.last(), 2)
	allDelays := clock.delays()
	if got := allDelays[len(allDelays)-1]; got != restartDelayInitial {
		t.Fatalf("after 60s run, next retry delay = %s, want %s", got, restartDelayInitial)
	}
}

// TestRestartPolicyDecidesAfterEachExitKind proves each restart policy (never,
// on-failure, always) against clean exit (0), failure exit (3), signal exit
// (137), and a config/operator stop (AC-10).
func TestRestartPolicyDecidesAfterEachExitKind(t *testing.T) {
	cases := []struct {
		name          string
		policy        restartPolicy
		exitRead      bool
		exitCode      int
		stopRequested bool
		wantRestart   bool
	}{
		{"never-clean", restartPolicyNever, true, 0, false, false},
		{"never-failure", restartPolicyNever, true, 3, false, false},
		{"never-signal", restartPolicyNever, true, 137, false, false},
		{"never-stop", restartPolicyNever, true, 0, true, false},
		{"on-failure-clean", restartPolicyOnFailure, true, 0, false, false},
		{"on-failure-exit", restartPolicyOnFailure, true, 3, false, true},
		{"on-failure-signal", restartPolicyOnFailure, true, 137, false, true},
		{"on-failure-unread", restartPolicyOnFailure, false, 0, false, true},
		{"on-failure-stop", restartPolicyOnFailure, true, 137, true, false},
		{"always-clean", restartPolicyAlways, true, 0, false, true},
		{"always-exit", restartPolicyAlways, true, 3, false, true},
		{"always-signal", restartPolicyAlways, true, 137, false, true},
		{"always-stop", restartPolicyAlways, true, 0, true, false},
	}
	for _, tc := range cases {
		if got := shouldRestartAfterExit(tc.policy, tc.exitRead, tc.exitCode, tc.stopRequested); got != tc.wantRestart {
			t.Errorf("%s: shouldRestartAfterExit = %v, want %v", tc.name, got, tc.wantRestart)
		}
	}

	// End-to-end supervisor check for clean exit under always vs on-failure vs never.
	clock := newFakeClock()
	lib := &talkingLibrary{}
	store := &fakeStore{}
	store.setAnswer(readyImage())
	sup := newSupervisor(slogutil.DiscardLogger(), lib, storeFactoryOf(store), nil)
	sup.now = clock.current
	sup.afterFunc = clock.after
	t.Cleanup(sup.close)

	if err := sup.install(configOf(
		instanceConfig{name: "p-never", enabled: true, restart: restartPolicyNever},
		instanceConfig{name: "p-onfail", enabled: true, restart: restartPolicyOnFailure},
		instanceConfig{name: "p-always", enabled: true, restart: restartPolicyAlways},
	)); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	ctx := context.Background()

	// Clean exit 0 under always -> restarts.
	if _, err := sup.start(ctx, "p-always"); err != nil {
		t.Fatalf("start p-always failed: %v", err)
	}
	endWithin(t, sup, "p-always", lib.last(), 0)
	if state, _ := sup.state("p-always"); state != StateRestarting {
		t.Errorf("p-always after exit 0: state = %s, want restarting", state)
	}

	// Clean exit 0 under on-failure -> stays stopped, halted.
	if _, err := sup.start(ctx, "p-onfail"); err != nil {
		t.Fatalf("start p-onfail failed: %v", err)
	}
	endWithin(t, sup, "p-onfail", lib.last(), 0)
	if state, _ := sup.state("p-onfail"); state != StateStopped {
		t.Errorf("p-onfail after exit 0: state = %s, want stopped", state)
	}
	if !sup.isHaltedByPolicy("p-onfail") {
		t.Error("p-onfail after exit 0 should be halted by policy")
	}

	// Failure exit 3 under never -> stays stopped, halted.
	if _, err := sup.start(ctx, "p-never"); err != nil {
		t.Fatalf("start p-never failed: %v", err)
	}
	endWithin(t, sup, "p-never", lib.last(), 3)
	if state, _ := sup.state("p-never"); state != StateStopped {
		t.Errorf("p-never after exit 3: state = %s, want stopped", state)
	}
	if !sup.isHaltedByPolicy("p-never") {
		t.Error("p-never after exit 3 should be halted by policy")
	}
}

// TestFiveFailedStartsGiveTheFailedState proves that attempts 1 through 4
// enter StateRestarting with backoff, the 5th consecutive failed start enters
// StateFailed and stops retrying, and a successful run or manual restart
// resets the counter (AC-10).
func TestFiveFailedStartsGiveTheFailedState(t *testing.T) {
	clock := newFakeClock()
	events := &eventLog{}
	store := &fakeStore{}
	store.setAnswer(readyImage())
	lib := &fakeLibrary{events: events, initProcess: 42}
	claim := &fakeClaim{events: events, refusal: errors.New("boom")}
	sup := newSupervisor(slogutil.DiscardLogger(), lib, storeFactoryOf(store), nil)
	sup.tunables = claim
	sup.now = clock.current
	sup.afterFunc = clock.after
	t.Cleanup(sup.close)

	if err := sup.install(configOf(instanceConfig{name: "broken", enabled: true})); err != nil {
		t.Fatalf("install failed: %v", err)
	}

	for attempt := 1; attempt <= 4; attempt++ {
		sup.converge("broken")
		state, known := sup.state("broken")
		if !known || state != StateRestarting {
			t.Fatalf("attempt %d: state = %s (known=%v), want restarting", attempt, state, known)
		}
		// Simulate retry timer firing (clears timer so next converge runs).
		sup.mu.Lock()
		sup.meta["broken"].retryTimer = nil
		sup.mu.Unlock()
	}

	// 5th consecutive failed start transitions to failed and schedules no timer.
	timerCountBefore := len(clock.delays())
	sup.converge("broken")
	state, known := sup.state("broken")
	if !known || state != StateFailed {
		t.Fatalf("attempt 5: state = %s (known=%v), want failed", state, known)
	}
	if len(clock.delays()) != timerCountBefore {
		t.Fatalf("attempt 5 scheduled a retry timer; expected retries to stop")
	}

	// Fix the cause and run manual restart: resets counter and starts.
	claim.refusal = nil
	newState, err := sup.restart(context.Background(), "broken")
	if err != nil {
		t.Fatalf("manual restart after failure failed: %v", err)
	}
	if newState != StateRunning {
		t.Fatalf("manual restart returned state %s, want running", newState)
	}
	sup.mu.Lock()
	failedCount := sup.meta["broken"].failedStarts
	sup.mu.Unlock()
	if failedCount != 0 {
		t.Errorf("failedStarts after successful restart = %d, want 0", failedCount)
	}
	t.Cleanup(sup.killRunning)
}

// TestReloadKeepsUnchangedContainerRunning proves AC-18: on config reload, an
// unchanged running container keeps its process undisturbed, a changed
// container is stopped and restarted, an added container starts, a removed
// container stops, and toggling enabled alone touches only that instance.
func TestReloadKeepsUnchangedContainerRunning(t *testing.T) {
	events := &eventLog{}
	store := &fakeStore{}
	store.setAnswer(readyImage())
	lib := &fakeLibrary{events: events, initProcess: 100}
	sup := newSupervisor(slogutil.DiscardLogger(), lib, storeFactoryOf(store), nil)
	t.Cleanup(sup.killRunning)
	t.Cleanup(sup.close)

	initial := configOf(
		instanceConfig{name: "keep", enabled: true, image: "probe", memoryMiB: 256, restart: restartPolicyOnFailure, log: logModeBuffer},
		instanceConfig{name: "change", enabled: true, image: "probe", memoryMiB: 256, restart: restartPolicyOnFailure, log: logModeBuffer},
		instanceConfig{name: "drop", enabled: true, image: "probe", memoryMiB: 256, restart: restartPolicyOnFailure, log: logModeBuffer},
		instanceConfig{name: "toggle", enabled: true, image: "probe", memoryMiB: 256, restart: restartPolicyOnFailure, log: logModeBuffer},
	)
	if err := sup.install(initial); err != nil {
		t.Fatalf("initial install failed: %v", err)
	}
	for _, name := range []string{"keep", "change", "drop", "toggle"} {
		sup.converge(name)
	}
	sup.mu.Lock()
	keepBefore := sup.running["keep"]
	changeBefore := sup.running["change"]
	sup.mu.Unlock()

	// Reload: keep unchanged, change memory, remove drop, disable toggle, add added.
	reloaded := configOf(
		instanceConfig{name: "keep", enabled: true, image: "probe", memoryMiB: 256, restart: restartPolicyOnFailure, log: logModeBuffer},
		instanceConfig{name: "change", enabled: true, image: "probe", memoryMiB: 512, restart: restartPolicyOnFailure, log: logModeBuffer},
		instanceConfig{name: "toggle", enabled: false, image: "probe", memoryMiB: 256, restart: restartPolicyOnFailure, log: logModeBuffer},
		instanceConfig{name: "added", enabled: true, image: "probe", memoryMiB: 256, restart: restartPolicyOnFailure, log: logModeBuffer},
	)
	if err := sup.install(reloaded); err != nil {
		t.Fatalf("reload install failed: %v", err)
	}
	for _, name := range []string{"keep", "change", "drop", "toggle", "added"} {
		sup.converge(name)
	}

	sup.mu.Lock()
	keepAfter := sup.running["keep"]
	changeAfter := sup.running["change"]
	sup.mu.Unlock()

	if keepAfter != keepBefore {
		t.Error("unchanged container keep was restarted on reload")
	}
	if changeAfter == nil || changeAfter == changeBefore {
		t.Error("changed container change was not restarted on reload")
	}
	if sup.isRunning("drop") {
		t.Error("removed container drop is still running after reload")
	}
	if sup.isRunning("toggle") {
		t.Error("disabled container toggle is still running after reload")
	}
	if st, _ := sup.state("toggle"); st != StateDisabled {
		t.Errorf("toggle state = %s, want disabled", st)
	}
	if !sup.isRunning("added") {
		t.Error("added container did not start on reload")
	}
	for _, stopEvent := range lib.stops.all() {
		if strings.Contains(stopEvent, " keep ") {
			t.Errorf("unchanged container keep received stop event: %s", stopEvent)
		}
	}
}

// TestRestartCommandAcrossAllStates proves AC-22: request container restart
// name across running, stopped, failed, disabled, waiting-image, and unknown
// container names, plus the JSON payload keys name, state, and process-id.
func TestRestartCommandAcrossAllStates(t *testing.T) {
	ctx := context.Background()
	events := &eventLog{}
	store := &fakeStore{}
	store.setAnswer(readyImage())
	lib := &fakeLibrary{events: events, initProcess: 777}
	sup := newSupervisor(slogutil.DiscardLogger(), lib, storeFactoryOf(store), nil)
	t.Cleanup(sup.killRunning)
	t.Cleanup(sup.close)

	const imgRef = "docker.io/library/probe:latest"
	if err := sup.install(configOf(
		instanceConfig{name: "run", enabled: true, image: "probe"},
		instanceConfig{name: "stop", enabled: true, image: "probe", restart: restartPolicyNever},
		instanceConfig{name: "fail", enabled: true, image: "probe"},
		instanceConfig{name: "off", enabled: false, image: "probe"},
		instanceConfig{name: "wait", enabled: true, image: "probe"},
	)); err != nil {
		t.Fatalf("install failed: %v", err)
	}

	// 1. Running: stop and start as a new process; check JSON envelope.
	if _, err := sup.start(ctx, "run"); err != nil {
		t.Fatalf("start run failed: %v", err)
	}
	sup.mu.Lock()
	runBefore := sup.running["run"]
	sup.mu.Unlock()
	status, payload, err := handleCommand(ctx, sup, cmdRequestRestart, []string{"run"})
	if err != nil {
		t.Fatalf("restart running failed: %v", err)
	}
	if status != rpc.StatusDone {
		t.Fatalf("status = %q, want done", status)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload failed: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal payload failed: %v", err)
	}
	if doc["name"] != "run" || doc["state"] != "running" || doc["process-id"] != float64(777) {
		t.Errorf("restart payload = %s, want name=run state=running process-id=777", raw)
	}
	sup.mu.Lock()
	runAfter := sup.running["run"]
	sup.mu.Unlock()
	if runAfter == runBefore {
		t.Error("restart running did not replace the running process")
	}

	// 2. Stopped: starts and clears haltedByPolicy.
	sup.setState("stop", StateStopped)
	sup.mu.Lock()
	sup.metaLocked("stop").haltedByPolicy = true
	sup.mu.Unlock()
	st, err := sup.restart(ctx, "stop")
	if err != nil || st != StateRunning {
		t.Fatalf("restart stopped = (%s, %v), want (running, nil)", st, err)
	}

	// 3. Failed: resets failedStarts and starts.
	sup.setFailed("fail", errors.New("earlier failure"))
	sup.mu.Lock()
	sup.metaLocked("fail").failedStarts = failedStartLimit
	sup.mu.Unlock()
	st, err = sup.restart(ctx, "fail")
	if err != nil || st != StateRunning {
		t.Fatalf("restart failed = (%s, %v), want (running, nil)", st, err)
	}

	// 4. Disabled: refused with exact config statement.
	_, err = sup.restart(ctx, "off")
	var refusal *opererr.Error
	if !errors.As(err, &refusal) {
		t.Fatalf("restart disabled returned %v, want *opererr.Error", err)
	}
	if refusal.Fix() != "set container instance off enabled true" {
		t.Errorf("restart disabled fix = %q, want set container instance off enabled true", refusal.Fix())
	}

	// 5. Waiting-image: refused with exact fetch command.
	store.setAnswer(Absent{Reference: imgRef, Reason: AbsentNeverFetched})
	if _, err := sup.start(ctx, "wait"); err != nil {
		t.Fatalf("start wait failed: %v", err)
	}
	_, err = sup.restart(ctx, "wait")
	refusal = nil
	if !errors.As(err, &refusal) {
		t.Fatalf("restart waiting-image returned %v, want *opererr.Error", err)
	}
	if refusal.Fix() != "ze create container image reference "+imgRef {
		t.Errorf("restart waiting-image fix = %q, want ze create container image reference %s", refusal.Fix(), imgRef)
	}

	// 6. Unknown container name: refused with opererr.
	_, err = sup.restart(ctx, "nosuch")
	refusal = nil
	if !errors.As(err, &refusal) {
		t.Fatalf("restart unknown returned %v, want *opererr.Error", err)
	}
}
