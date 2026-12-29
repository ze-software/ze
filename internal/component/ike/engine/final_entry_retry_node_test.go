// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- the address worker that owns this timer
// Related: final_entry_retry.go -- the timer and the timed pass under test
// Related: final_entry_retry_test.go -- the hand-driven timer and the start-to-recovery test
// Related: final_entry_retry_interface_test.go -- the cases of a bound XFRM interface
// Related: final_entry_retry_operator_test.go -- the cases of a refused operator entry

package engine

import (
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/core/opererr"
)

// noOverlapWait is how long a test watches for something that must not happen. A machine
// too slow to show it in this time makes the test miss a defect, never fail without one.
const noOverlapWait = 100 * time.Millisecond

// retryClause is what a refusal says on a backend the timer serves.
const retryClause = "Ze tries again every 10 seconds, and installs the catch-all once the cause is gone"

// restartClause is what a refusal says on a backend that binds one interface.
const restartClause = "Once it is gone, a restart of Ze installs the catch-all"

// finalEntryRefusal is the switch of a dataplane that refuses the inbound node-wide final
// entries: it answers the stored error, and accepts them while none is stored.
type finalEntryRefusal struct {
	cause atomic.Pointer[error]
}

func (r *finalEntryRefusal) refuse(err error) { r.cause.Store(&err) }
func (r *finalEntryRefusal) accept()          { r.cause.Store(nil) }

func (r *finalEntryRefusal) answer(p dataplane.SPParams) error {
	if p.Role != dataplane.PolicyRoleCatchAll || p.Dir != dataplane.SADirIn {
		return nil
	}
	if err := r.cause.Load(); err != nil {
		return *err
	}
	return nil
}

// finalEntryWorker is an engine state with its address worker running, a timer the test
// fires, and a `vpn ipsec interface` whose every read the test sees.
type finalEntryWorker struct {
	state   *ikeEngineState
	logged  *ikeGuardLog
	armed   <-chan struct{}
	fire    chan<- time.Time
	changes chan<- struct{}
	reads   <-chan struct{}
}

func startFinalEntryWorker(t *testing.T, dp dataplane.Dataplane) *finalEntryWorker {
	t.Helper()
	resetSPDLeft(t)
	loadFailClosedBackend(t, dp)
	w := &finalEntryWorker{logged: &ikeGuardLog{}, state: applyTestState(t)}
	w.state.log = slog.New(slog.NewTextHandler(w.logged, nil))
	w.changes = installAddressTableWatch(t)
	w.armed, w.fire = handFinalEntryTimer(t)
	reads := make(chan struct{}, 64)
	w.reads = reads
	previous := resolveInterfaceAddrFn
	resolveInterfaceAddrFn = func(string) (string, error) {
		select {
		case reads <- struct{}{}:
		default:
		}
		return "127.0.0.1", nil
	}
	t.Cleanup(func() { resolveInterfaceAddrFn = previous })
	w.state.worker = startAddressWorker(w.state, nil)
	t.Cleanup(func() {
		if w.state.worker == nil {
			return
		}
		w.state.worker.Stop()
		w.state.worker = nil
	})
	return w
}

// finalEntryConfig is a `vpn ipsec` block with `interface wan0`, `unmatched` written as
// action, and the given operator entries.
func finalEntryConfig(t *testing.T, action dataplane.SPAction, entries ...ipsec.SPDPolicy) *ipsec.IPsecConfig {
	t.Helper()
	cfg := lifecycleConfig(t)
	cfg.Interface = "wan0"
	cfg.Unmatched = action
	cfg.UnmatchedByDefault = false
	cfg.Policies = make(map[string]ipsec.SPDPolicy, len(entries))
	for i := range entries {
		cfg.Policies[entries[i].Name] = entries[i]
	}
	return cfg
}

func (w *finalEntryWorker) start(t *testing.T, cfg *ipsec.IPsecConfig) {
	t.Helper()
	if err := w.state.applyConfig(cfg, applyStartup); err != nil {
		t.Fatalf("the start refused the IPsec block: %v", err)
	}
}

func (w *finalEntryWorker) waitArmed(t *testing.T) {
	t.Helper()
	select {
	case <-w.armed:
	case <-time.After(finalEntryWait):
		t.Fatal("the worker did not arm the timer while the final entry is refused")
	}
}

func (w *finalEntryWorker) fireTimer(t *testing.T) {
	t.Helper()
	select {
	case w.fire <- time.Now():
	case <-time.After(finalEntryWait):
		t.Fatal("no armed timer took the end of its wait")
	}
}

// refusedPass runs one timed pass that leaves the refusal recorded: the timer armed again
// is the proof that the pass ended.
func (w *finalEntryWorker) refusedPass(t *testing.T) {
	t.Helper()
	w.fireTimer(t)
	w.waitArmed(t)
}

// addressEvent reports one change of the address table and waits until the worker reads
// the interface.
func (w *finalEntryWorker) addressEvent(t *testing.T) {
	t.Helper()
	w.changes <- struct{}{}
	select {
	case <-w.reads:
	case <-time.After(finalEntryWait):
		t.Fatal("the worker did not read the interface after an address event")
	}
}

// settle returns once the worker has served, to its end, a trigger it took after the call
// began. The second read is of a later trigger than the first, and one goroutine serves
// them in turn.
func (w *finalEntryWorker) settle(t *testing.T) {
	t.Helper()
	for len(w.reads) > 0 {
		<-w.reads
	}
	w.addressEvent(t)
	w.addressEvent(t)
}

// locked runs read under applyMu, which every writer of the state and of the fake
// dataplane holds.
func (w *finalEntryWorker) locked(read func()) {
	w.state.applyMu.Lock()
	defer w.state.applyMu.Unlock()
	read()
}

// oneFinding answers the message of the one doctor finding, which must be the missing
// catch-all with the restart as its fix.
func oneFinding(t *testing.T, state *ikeEngineState) string {
	t.Helper()
	findings := answerSPDInstall(state)
	if len(findings) != 1 {
		t.Fatalf("the doctor check answered %d findings, want 1 for the catch-all: %+v", len(findings), findings)
	}
	if findings[0].Code != codeDoctorIPsecSPDCatchAllMissing {
		t.Fatalf("the finding is %s, want %s", findings[0].Code, codeDoctorIPsecSPDCatchAllMissing)
	}
	if findings[0].Fix != spdInstallFixRestart() {
		t.Fatalf("the finding's fix is %q, want %q", findings[0].Fix, spdInstallFixRestart())
	}
	return findings[0].Message
}

// linesWith counts the lines of out that hold every one of parts.
func linesWith(out string, parts ...string) int {
	count := 0
	for line := range strings.SplitSeq(out, "\n") {
		holds := line != ""
		for _, part := range parts {
			holds = holds && strings.Contains(line, part)
		}
		if holds {
			count++
		}
	}
	return count
}

func notInbound(dir dataplane.SADir) bool { return dir != dataplane.SADirIn }
func anyDirection(dataplane.SADir) bool   { return true }

// VALIDATES: AC-2 for the node-wide final entry and for a bound XFRM interface's own. A
// dataplane that keeps refusing for one cause, over timed retries and address events, makes
// one Error line and one finding. The entries it accepted stay in, and so do the Child SA
// policies of a peer, whose tunnel stays up. A changed cause makes a second line, and the finding then names it. A recorded interface that cannot be
// read makes one Warn line for each cause, under the doctor code, and keeps its finding.
// METHOD: start under one refusal, run three timed passes and two address events, change
// the refusal, run two passes, and count the Error lines after each half.
// PREVENTS: a log that grows by one line every 10 seconds, and a changed cause nobody is
// told of.
func TestFinalEntryRefusalLoggedOncePerCause(t *testing.T) {
	t.Run("node-wide", func(t *testing.T) {
		var refusal finalEntryRefusal
		refusal.refuse(errSPDRefusedByTest)
		dp := &refusingSPDDP{refuse: refusal.answer}
		w := startFinalEntryWorker(t, dp)
		keep := failClosedBypassEntry(t, "keep", "192.0.2.0/24")
		w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard, keep))
		w.waitArmed(t)
		var child *ChildSA
		w.locked(func() { child = lifecyclePeer(t, w.state, dp) })

		for range 3 {
			w.refusedPass(t)
		}
		w.settle(t)
		if got := linesWith(w.logged.String(), "level=ERROR", "NOT in force"); got != 1 {
			t.Fatalf("one cause made %d Error lines over three retries, want 1:\n%s", got, w.logged.String())
		}
		if message := oneFinding(t, w.state); !strings.Contains(message, errSPDRefusedByTest.Error()) {
			t.Fatalf("the finding does not carry the dataplane's answer: %q", message)
		}

		changed := errors.New("netlink error: device or resource busy")
		refusal.refuse(changed)
		w.refusedPass(t)
		w.refusedPass(t)
		if got := linesWith(w.logged.String(), "level=ERROR", "NOT in force"); got != 2 {
			t.Fatalf("after one change of cause the log holds %d Error lines, want 2:\n%s", got, w.logged.String())
		}
		if message := oneFinding(t, w.state); !strings.Contains(message, changed.Error()) {
			t.Fatalf("the finding does not carry the dataplane's latest answer: %q", message)
		}
		wantCatchAllLocked(t, w.state, dp, dataplane.SPActionDiscard, notInbound)
		w.locked(func() {
			wantEntryHeld(t, dp, keep)
			for key := range childKeys(child) {
				if _, held := dp.live[key]; !held {
					t.Fatalf("a retry took the peer's Child SA policy %+v out of the dataplane", key)
				}
			}
		})
	})

	// Each entry of vti0's final entry is refused for a cause of its own, so a pass that
	// met them in map order would keep another cause on some passes and log it as a change.
	t.Run("interface", func(t *testing.T) {
		answer := "no buffer space available"
		dp := &refusingSPDDP{refuse: func(p dataplane.SPParams) error {
			if p.Role != dataplane.PolicyRoleInterfaceCatchAll {
				return nil
			}
			return errors.New("netlink error: " + dirLabel(p.Dir) + " " + p.Src.String() + ": " + answer)
		}}
		stubBoundInterfaces(t)
		w := startFinalEntryWorker(t, dp)
		w.startBound(t, "vti0")
		w.waitArmed(t)
		for range 12 {
			w.refusedPass(t)
		}
		w.settle(t)
		if got := linesWith(w.logged.String(), "level=ERROR", "vti0 is NOT in force"); got != 1 {
			t.Fatalf("one set of causes made %d Error lines over retries and address events, want 1:\n%s", got, w.logged.String())
		}
		if message := oneFinding(t, w.state); !strings.Contains(message, answer) {
			t.Fatalf("the finding does not carry the dataplane's answer: %q", message)
		}

		w.locked(func() { answer = "device or resource busy" })
		w.refusedPass(t)
		w.refusedPass(t)
		if got := linesWith(w.logged.String(), "level=ERROR", "vti0 is NOT in force"); got != 2 {
			t.Fatalf("after one change of cause the log holds %d Error lines, want 2:\n%s", got, w.logged.String())
		}
		if message := oneFinding(t, w.state); !strings.Contains(message, "device or resource busy") {
			t.Fatalf("the finding does not carry the dataplane's latest answer: %q", message)
		}
	})

	t.Run("failed read", func(t *testing.T) {
		const failedRead = "cannot read a bound XFRM interface"
		refused := interfaceRefusals{vti0IfID: errSPDRefusedByTest}
		dp := &refusingSPDDP{refuse: refused.answer}
		stub := stubBoundInterfaces(t)
		w := startFinalEntryWorker(t, dp)
		w.startBound(t, "vti0")
		w.waitArmed(t)
		w.locked(func() { stub.err["vti0"] = errors.New("test: the link table did not answer") })
		for range 3 {
			w.refusedPass(t)
		}
		w.settle(t)
		if got := linesWith(w.logged.String(), "level=WARN", failedRead, "code="+codeDoctorIPsecSPDCatchAllMissing); got != 1 {
			t.Fatalf("one failed read made %d Warn lines over retries and address events, want 1:\n%s", got, w.logged.String())
		}

		w.locked(func() { stub.err["vti0"] = errors.New("test: the interface does not exist") })
		w.refusedPass(t)
		w.refusedPass(t)
		if got := linesWith(w.logged.String(), "level=WARN", failedRead); got != 2 {
			t.Fatalf("after one change of cause the log holds %d Warn lines, want 2:\n%s", got, w.logged.String())
		}
		if message := oneFinding(t, w.state); !strings.Contains(message, "XFRM interface vti0") {
			t.Fatalf("the finding left is not vti0's: %q", message)
		}
	})
}

// VALIDATES: AC-4. A timed retry never runs beside an apply: one that comes due during a
// commit waits, and then finds the record the commit left, so an accepted commit is
// followed by no install. The engine's stop waits for a retry that already runs, and
// releases the SPD after it.
// METHOD: block the commit inside a dataplane install, fire the timer, and watch for a
// second install inside the first; then block a timed pass the same way and stop the
// engine.
// PREVENTS: two writers of one SPD, and a final entry installed after the release, which
// outlives the daemon.
func TestFinalEntryRetryWaitsForTheApplyAndTheStop(t *testing.T) {
	// gatedDP blocks the first install gate names after arm, and reports an install that
	// starts while another has not returned.
	type gatedDP struct {
		*refusingSPDDP
		refusal finalEntryRefusal
		arm     atomic.Bool
		entered chan struct{}
		overlap chan struct{}
		release func()
	}
	newGatedDP := func(t *testing.T, gate func(dataplane.SPParams) bool) *gatedDP {
		t.Helper()
		opened := make(chan struct{})
		d := &gatedDP{entered: make(chan struct{}, 1), overlap: make(chan struct{}, 1), release: sync.OnceFunc(func() { close(opened) })}
		d.refusal.refuse(errSPDRefusedByTest)
		var inside atomic.Int32
		d.refusingSPDDP = &refusingSPDDP{refuse: func(p dataplane.SPParams) error {
			if inside.Add(1) > 1 {
				select {
				case d.overlap <- struct{}{}:
				default:
				}
			}
			defer inside.Add(-1)
			if gate(p) && d.arm.CompareAndSwap(true, false) {
				d.entered <- struct{}{}
				<-opened
			}
			return d.refusal.answer(p)
		}}
		return d
	}
	waitFor := func(t *testing.T, done <-chan struct{}, failure string) {
		t.Helper()
		select {
		case <-done:
		case <-time.After(finalEntryWait):
			t.Fatal(failure)
		}
	}

	t.Run("commit", func(t *testing.T) {
		dp := newGatedDP(t, func(p dataplane.SPParams) bool { return p.Role == dataplane.PolicyRoleOperator })
		w := startFinalEntryWorker(t, dp.refusingSPDDP)
		t.Cleanup(dp.release)
		keep := failClosedBypassEntry(t, "keep", "192.0.2.0/24")
		added := failClosedBypassEntry(t, "added", "203.0.113.0/24")
		w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard, keep))
		w.waitArmed(t)

		dp.refusal.accept()
		dp.arm.Store(true)
		next := finalEntryConfig(t, dataplane.SPActionDiscard, keep, added)
		committed := make(chan error, 1)
		go func() { committed <- w.state.applyConfig(next, applyReload) }()
		waitFor(t, dp.entered, "the commit never installed its new entry")
		w.fireTimer(t)
		select {
		case <-dp.overlap:
			t.Fatal("a timed retry wrote the SPD while a commit was writing it")
		case <-time.After(noOverlapWait):
		}
		dp.release()
		select {
		case err := <-committed:
			if err != nil {
				t.Fatalf("the commit was refused: %v", err)
			}
		case <-time.After(finalEntryWait):
			t.Fatal("the commit never returned")
		}
		w.settle(t)
		w.locked(func() {
			wantEntryHeld(t, dp.refusingSPDDP, added)
			inbound := 0
			for i := range dp.ops {
				p := &dp.ops[i].policy
				if dp.ops[i].install && p.Role == dataplane.PolicyRoleCatchAll && p.Dir == dataplane.SADirIn {
					inbound++
				}
			}
			if inbound != len(spdFamilies) {
				t.Errorf("the inbound final entries were installed %d times, want %d, by the commit alone", inbound, len(spdFamilies))
			}
		})
		if got := len(w.armed); got != 0 {
			t.Errorf("the timer was armed %d times after the commit cleared the record, want 0", got)
		}
	})

	t.Run("stop", func(t *testing.T) {
		dp := newGatedDP(t, func(p dataplane.SPParams) bool { return p.Role == dataplane.PolicyRoleCatchAll })
		w := startFinalEntryWorker(t, dp.refusingSPDDP)
		t.Cleanup(dp.release)
		w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard, failClosedBypassEntry(t, "keep", "192.0.2.0/24")))
		w.waitArmed(t)

		dp.refusal.accept()
		dp.arm.Store(true)
		w.fireTimer(t)
		waitFor(t, dp.entered, "the timed pass installed no final entry")
		stopped := make(chan struct{})
		go func() {
			w.state.shutdown(w.state.log)
			close(stopped)
		}()
		select {
		case <-stopped:
			t.Fatal("the engine stopped while a timed retry was writing the SPD")
		case <-time.After(noOverlapWait):
		}
		dp.release()
		waitFor(t, stopped, "the engine never stopped")
		if len(dp.live) != 0 {
			t.Fatalf("the dataplane holds %d entries after the stop, want none: %+v", len(dp.live), dp.live)
		}
	})
}

// VALIDATES: AC-5. A start whose every entry goes in arms no timer, so the start's
// installs are the only ones.
// METHOD: start over a dataplane that accepts everything, let the worker serve address
// events to their end, and count the timer's starts and the dataplane's writes.
// PREVENTS: a router that rewrites its final entries every 10 seconds for its whole life.
func TestNoFinalEntryRetryWhenNothingIsRefused(t *testing.T) {
	dp := &refusingSPDDP{}
	w := startFinalEntryWorker(t, dp)
	w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard, failClosedBypassEntry(t, "keep", "192.0.2.0/24")))
	writes := 0
	w.locked(func() { writes = len(dp.ops) })
	w.settle(t)
	if got := len(w.armed); got != 0 {
		t.Fatalf("the timer was armed %d times with nothing refused, want 0", got)
	}
	w.locked(func() {
		if len(dp.ops) != writes {
			t.Errorf("the dataplane was written %d times after the start, want 0", len(dp.ops)-writes)
		}
	})
}

// VALIDATES: AC-8. On a backend that binds its SPD to one interface, a refused final entry
// arms no timer and no timed pass installs it. The log line and the finding name the
// restart and promise no retry, and address events with the same refusal add no line. The
// next address event after the cause is gone installs the entry and clears the finding.
// METHOD: start over a fake that requires a policy interface and refuses the inbound final
// entry; serve address events; stop the worker, lift the refusal, call the timed pass and
// then followAddress.
// PREVENTS: a timed final entry deleting a running tunnel's PROTECT entries on VPP, and a
// text that promises a retry nothing makes.
func TestNoTimedRetryOnABoundInterfaceBackend(t *testing.T) {
	var refusal finalEntryRefusal
	refusal.refuse(errSPDRefusedByTest)
	dp := &policyIfaceDP{requireIface: true, installErr: refusal.answer}
	w := startFinalEntryWorker(t, dp)
	w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard, failClosedBypassEntry(t, "keep", "192.0.2.0/24")))
	w.settle(t)
	if got := len(w.armed); got != 0 {
		t.Fatalf("the timer was armed %d times on a backend that binds one interface, want 0", got)
	}
	message := oneFinding(t, w.state)
	if !strings.Contains(message, restartClause) || strings.Contains(message, "tries again") {
		t.Fatalf("the finding does not name the restart alone: %q", message)
	}
	if got := linesWith(w.logged.String(), "level=ERROR", "NOT in force"); got != 1 {
		t.Fatalf("one cause made %d Error lines over address events, want 1:\n%s", got, w.logged.String())
	}

	w.state.worker.Stop()
	w.state.worker = nil
	refusal.accept()
	writes := len(dp.installed)
	w.state.retryRefusedFinalEntries()
	if len(dp.installed) != writes {
		t.Fatalf("a timed pass installed %d entries on a backend that binds one interface", len(dp.installed)-writes)
	}
	oneFinding(t, w.state)
	w.state.followAddress()
	if findings := answerSPDInstall(w.state); len(findings) != 0 {
		t.Fatalf("the address event left the finding: %+v", findings)
	}
	if !w.state.discardInForce.Load() {
		t.Error("the engine records no discard in force after the address event installed it")
	}
}

// VALIDATES: AC-9. A commit that changes `vpn ipsec` while the dataplane still refuses is
// refused with the reload's own text, the finding stays, and the timed retry goes on and
// recovers.
// METHOD: start under the refusal, commit one more operator entry, read the error and the
// finding, run one refused pass, lift the refusal and run another.
// PREVENTS: a commit reported applied with no final entry, and a refused commit that ends
// the retry.
func TestCommitStillRefusedWhileTheRetryRuns(t *testing.T) {
	var refusal finalEntryRefusal
	refusal.refuse(errSPDRefusedByTest)
	dp := &refusingSPDDP{refuse: refusal.answer}
	w := startFinalEntryWorker(t, dp)
	keep := failClosedBypassEntry(t, "keep", "192.0.2.0/24")
	w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard, keep))
	w.waitArmed(t)
	before := oneFinding(t, w.state)

	next := finalEntryConfig(t, dataplane.SPActionDiscard, keep, failClosedBypassEntry(t, "added", "203.0.113.0/24"))
	err := w.state.applyConfig(next, applyReload)
	if !errors.Is(err, errSPDRefusedByTest) {
		t.Fatalf("the commit answered %v, want the dataplane's refusal", err)
	}
	if !strings.Contains(err.Error(), "ike: install the SPD catch-all discard entry") || !strings.Contains(err.Error(), "commit again") {
		t.Fatalf("the commit's refusal does not name the catch-all and the next commit: %v", err)
	}
	if strings.Contains(err.Error(), "tries again") {
		t.Fatalf("the commit's refusal promises a retry of a commit that is not kept: %v", err)
	}
	if after := oneFinding(t, w.state); after != before {
		t.Fatalf("the refused commit changed the finding\nfrom %q\nto   %q", before, after)
	}

	w.refusedPass(t)
	refusal.accept()
	w.fireTimer(t)
	waitFinalEntryInstalled(t, w.state, w.armed)
	wantCatchAllLocked(t, w.state, dp, dataplane.SPActionDiscard, anyDirection)
	if findings := answerSPDInstall(w.state); len(findings) != 0 {
		t.Fatalf("the doctor still reports a catch-all the retry installed: %+v", findings)
	}
}

// VALIDATES: AC-12. One timed pass installs the node-wide final entry and then the operator
// entry the start had refused, although a bound XFRM interface's own final entry is still
// refused, or that interface cannot be read. The recovery line and, with `unmatched` unset,
// the implicit-discard line are written once, and the interface's finding stays. While the
// node-wide entry is refused, no operator entry is tried.
// METHOD: refuse all three at the start, run a pass that accepts only the operator entry,
// then one that accepts the node-wide entry too, and read the order of the writes.
// PREVENTS: an operator bypass in force above no final entry, an interface that never comes
// back holding every operator entry out, and a discard that cuts the router's own traffic
// with nothing said.
func TestOperatorEntriesFollowTheNodeWideEntry(t *testing.T) {
	const implicit = "the SPD catch-all DISCARD is in force because"
	for _, unreadable := range []bool{false, true} {
		name := "interface refused"
		if unreadable {
			name = "interface unreadable"
		}
		t.Run(name, func(t *testing.T) {
			resetSPDLeft(t)
			var refusal finalEntryRefusal
			refusal.refuse(errSPDRefusedByTest)
			acceptsOperator := false
			dp := &refusingSPDDP{refuse: func(p dataplane.SPParams) error {
				if p.Role == dataplane.PolicyRoleInterfaceCatchAll {
					return errSPDRefusedByTest
				}
				if p.Role == dataplane.PolicyRoleOperator && !acceptsOperator {
					return errSPDRefusedByTest
				}
				return refusal.answer(p)
			}}
			loadFailClosedBackend(t, dp)
			stub := stubXFRMInterfaceReads(t)
			stub.facts["vti0"] = xfrmInterfaceFacts{device: "vti0", ifIndex: 7, ifID: vti0IfID, addresses: []netip.Addr{mustAddr(t, "2001:db8::1")}}
			logged := &ikeGuardLog{}
			state := applyTestState(t)
			state.log = slog.New(slog.NewTextHandler(logged, nil))
			keep := failClosedBypassEntry(t, "keep", "192.0.2.0/24")
			cfg := vtiBoundConfig(dataplane.SPActionDiscard)
			cfg.UnmatchedByDefault = true
			cfg.Policies = map[string]ipsec.SPDPolicy{"keep": keep}
			if err := state.applyConfig(cfg, applyStartup); err != nil {
				t.Fatalf("the start refused the IPsec block: %v", err)
			}
			if findings := answerSPDInstall(state); len(findings) != 3 {
				t.Fatalf("after the start the doctor check answered %d findings, want the catch-all, vti0 and keep: %+v", len(findings), findings)
			}
			if unreadable {
				stub.err["vti0"] = errors.New("test: the interface read did not answer")
			}

			acceptsOperator = true
			writes := len(dp.ops)
			state.retryRefusedFinalEntries()
			for i := range dp.ops[writes:] {
				if dp.ops[writes+i].policy.Role == dataplane.PolicyRoleOperator {
					t.Fatal("the pass installed an operator entry while the node-wide final entry is refused")
				}
			}
			if got := linesWith(logged.String(), implicit); got != 0 {
				t.Fatalf("the log says %d times that the implicit discard is in force before it is:\n%s", got, logged.String())
			}

			refusal.accept()
			writes = len(dp.ops)
			state.retryRefusedFinalEntries()
			var roles []dataplane.PolicyRole
			for i := range dp.ops[writes:] {
				roles = append(roles, dp.ops[writes+i].policy.Role)
			}
			firstOperator := slices.Index(roles, dataplane.PolicyRoleOperator)
			if firstOperator < 0 {
				t.Fatalf("the pass that installed the node-wide final entry did not try the refused operator entry: %v", roles)
			}
			if slices.Contains(roles[firstOperator:], dataplane.PolicyRoleCatchAll) {
				t.Fatalf("the operator entry went in before the whole node-wide final entry: %v", roles)
			}
			wantCatchAll(t, dp, dataplane.SPActionDiscard, anyDirection)
			wantEntryHeld(t, dp, keep)
			wantOneRecoveryLine(t, logged.String(), "`vpn ipsec unmatched discard`")
			if got := linesWith(logged.String(), "level=ERROR", implicit); got != 1 {
				t.Fatalf("the log says %d times that the implicit discard is in force, want 1:\n%s", got, logged.String())
			}
			if message := oneFinding(t, state); !strings.Contains(message, "XFRM interface vti0") {
				t.Fatalf("the finding left is not vti0's: %q", message)
			}
		})
	}
}

// VALIDATES: AC-13. After a commit refused at the final entry that had removed or changed
// running operator entries, no timed pass installs the DISCARD, although the dataplane
// accepts it. The record keeps the timer armed, and the finding and one log line name the
// first missing entry in name order, the refused commit and the restart. An accepted commit
// ends the hold, and so does a refused one that puts the entries back: the finding then
// returns to its ordinary text while the entry is refused. A BYPASS is never held.
// METHOD: start under the refusal, run a commit that is refused, lift the refusal, run two
// timed passes, then end the hold each way.
// PREVENTS: an operator cut off some seconds after a commit that was refused, and a finding
// that keeps naming an entry that is back.
func TestRetryHoldsTheDiscardWhileARunningEntryIsMissing(t *testing.T) {
	refusedCommit := func(t *testing.T, w *finalEntryWorker, cfg *ipsec.IPsecConfig) {
		t.Helper()
		if err := w.state.applyConfig(cfg, applyReload); !errors.Is(err, errSPDRefusedByTest) {
			t.Fatalf("the commit answered %v, want the dataplane's refusal of the final entry", err)
		}
	}
	for _, commit := range []string{"removes", "changes"} {
		t.Run(commit, func(t *testing.T) {
			var refusal finalEntryRefusal
			refusal.refuse(errSPDRefusedByTest)
			dp := &refusingSPDDP{refuse: refusal.answer}
			w := startFinalEntryWorker(t, dp)
			first := failClosedBypassEntry(t, "a-keep", "192.0.2.0/24")
			second := failClosedBypassEntry(t, "b-keep", "203.0.113.0/24")
			w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard, first, second))
			w.waitArmed(t)

			candidate := finalEntryConfig(t, dataplane.SPActionBypass)
			if commit == "changes" {
				movedFirst, movedSecond := first, second
				movedFirst.Order++
				movedSecond.Order++
				candidate = finalEntryConfig(t, dataplane.SPActionBypass, movedFirst, movedSecond)
			}
			refusedCommit(t, w, candidate)
			refusal.accept()
			w.refusedPass(t)
			w.refusedPass(t)

			wantCatchAllLocked(t, w.state, dp, dataplane.SPActionDiscard, notInbound)
			if w.state.discardInForce.Load() {
				t.Fatal("the engine records a discard in force during the hold")
			}
			message := oneFinding(t, w.state)
			if !strings.Contains(message, "NOT in force") || !strings.Contains(message, "`vpn ipsec policy a-keep`") {
				t.Fatalf("the finding does not name the first missing entry: %q", message)
			}
			if !strings.Contains(message, "A refused commit removed or changed that entry") {
				t.Fatalf("the finding does not name the refused commit: %q", message)
			}
			if strings.Contains(message, "b-keep") {
				t.Fatalf("the finding names a second entry: %q", message)
			}
			if got := linesWith(w.logged.String(), "level=ERROR", "a-keep", "code="+codeDoctorIPsecSPDCatchAllMissing); got != 1 {
				t.Fatalf("two passes under one hold made %d Error lines, want 1:\n%s", got, w.logged.String())
			}

			if commit == "changes" {
				if err := w.state.applyConfig(finalEntryConfig(t, dataplane.SPActionDiscard, first, second), applyReload); err != nil {
					t.Fatalf("the commit that ends the hold was refused: %v", err)
				}
			} else {
				refusal.refuse(errSPDRefusedByTest)
				refusedCommit(t, w, finalEntryConfig(t, dataplane.SPActionDiscard, first, second))
				w.refusedPass(t)
				message := oneFinding(t, w.state)
				if strings.Contains(message, "a-keep") || !strings.Contains(message, retryClause) {
					t.Fatalf("with the entries back the finding is not the ordinary one: %q", message)
				}
				refusal.accept()
				w.fireTimer(t)
				waitFinalEntryInstalled(t, w.state, w.armed)
			}
			wantCatchAllLocked(t, w.state, dp, dataplane.SPActionDiscard, anyDirection)
			w.locked(func() {
				wantEntryHeld(t, dp, first)
				wantEntryHeld(t, dp, second)
			})
			if findings := answerSPDInstall(w.state); len(findings) != 0 {
				t.Fatalf("the doctor still reports a finding after the hold ended: %+v", findings)
			}
		})
	}

	t.Run("a bypass is not held", func(t *testing.T) {
		var refusal finalEntryRefusal
		refusal.refuse(errSPDRefusedByTest)
		dp := &refusingSPDDP{refuse: refusal.answer}
		w := startFinalEntryWorker(t, dp)
		w.start(t, finalEntryConfig(t, dataplane.SPActionBypass, failClosedBypassEntry(t, "a-keep", "192.0.2.0/24")))
		w.waitArmed(t)
		refusedCommit(t, w, finalEntryConfig(t, dataplane.SPActionBypass))
		refusal.accept()
		w.fireTimer(t)
		waitFinalEntryInstalled(t, w.state, w.armed)
		wantCatchAllLocked(t, w.state, dp, dataplane.SPActionBypass, anyDirection)
	})
}

// VALIDATES: R-3. Address events leave the deadline of an armed timer as it is, so a stream
// of them cannot hold the retry off.
// METHOD: with the timer armed, serve five address events to their end, count the timer's
// starts, then end the first wait.
// PREVENTS: a router whose interface addresses change every few seconds never retrying its
// final entry.
func TestAddressEventsDoNotHoldTheRetryOff(t *testing.T) {
	var refusal finalEntryRefusal
	refusal.refuse(errSPDRefusedByTest)
	dp := &refusingSPDDP{refuse: refusal.answer}
	w := startFinalEntryWorker(t, dp)
	w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard, failClosedBypassEntry(t, "keep", "192.0.2.0/24")))
	w.waitArmed(t)
	for range 5 {
		w.settle(t)
	}
	if got := len(w.armed); got != 0 {
		t.Fatalf("address events started the wait again %d times, want 0", got)
	}
	refusal.accept()
	w.fireTimer(t)
	waitFinalEntryInstalled(t, w.state, w.armed)
}

// VALIDATES: the text of the node-wide start refusal, for both dispositions, and of both
// refusals of a bound XFRM interface's final entry. Where the timer runs each says that Ze
// tries again every 10 seconds. On a backend that binds one interface the node-wide one
// names the restart and no retry. The fix is the restart on each. Only the refusal the
// start met is dated to the start.
// METHOD: build each refusal over a cause that asks for nothing but a retry.
// PREVENTS: an operator sent to restart a router that repairs itself, or told to wait for a
// retry nothing makes.
func TestFinalEntryRefusalSaysZeTriesAgain(t *testing.T) {
	for _, action := range []dataplane.SPAction{dataplane.SPActionDiscard, dataplane.SPActionBypass} {
		t.Run(unmatchedActionName(action), func(t *testing.T) {
			timed := unmatchedStartRefusal(action, errSPDRefusedByTest)
			if !strings.HasSuffix(timed.Why(), retryClause) || strings.Contains(timed.Why(), "a restart of Ze installs") {
				t.Errorf("the refusal does not end in the retry: %q", timed.Why())
			}
			bound := unmatchedBoundInterfaceRefusal(action, errSPDRefusedByTest)
			if !strings.HasSuffix(bound.Why(), restartClause) || strings.Contains(bound.Why(), "tries again") {
				t.Errorf("the refusal of a backend with no timer does not end in the restart: %q", bound.Why())
			}
			for _, fix := range []string{timed.Fix(), bound.Fix()} {
				if fix != spdInstallFixRestart() {
					t.Errorf("fix = %q, want %q", fix, spdInstallFixRestart())
				}
			}
		})
	}
	t.Run("interface", func(t *testing.T) {
		atStart := interfaceCatchAllStartRefusal("vti0", errSPDRefusedByTest)
		later := interfaceCatchAllLaterRefusal("vti0", errSPDRefusedByTest)
		for _, refusal := range []*opererr.Error{atStart, later} {
			if !strings.HasSuffix(refusal.Why(), retryClause) || strings.Contains(refusal.Why(), "a restart of Ze installs") {
				t.Errorf("the refusal does not end in the retry: %q", refusal.Why())
			}
			if refusal.Fix() != spdInstallFixRestart() {
				t.Errorf("fix = %q, want %q", refusal.Fix(), spdInstallFixRestart())
			}
		}
		if !strings.HasSuffix(atStart.Problem(), "when the daemon started") {
			t.Errorf("the start's refusal does not say when it happened: %q", atStart.Problem())
		}
		if strings.Contains(later.Error(), "when the daemon started") || strings.Contains(later.Error(), "A start never refuses") {
			t.Errorf("a refusal met by a running daemon speaks of its start: %q", later.Error())
		}
	})
}
