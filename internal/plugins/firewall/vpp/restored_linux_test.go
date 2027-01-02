// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- the firewall after a VPP restart, PPPoE wake, and 30-second retry
// Related: restored_linux.go -- restoredFollower, followRestoredInterfaces

//go:build linux

package firewallvpp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/firewall"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/report"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	testReapplyDoctorCode = "doctor-firewall-reapply"
	testReapplyFix        = "correct what the error names, then commit"
	testEth0Name          = "eth0"
	testZeWanInputTag     = "ze/ze_wan/input"
	testOwnerFirewall     = "firewall"
	testOwnerFlowspec     = "flowspec"
	testNoAnswerText      = "no answer"
)

// VALIDATES: R-5 "Ze puts back everything it had configured": the apply that
// follows a VPP restart creates the ACL again and binds it to the interface
// under its new index.
// PREVENTS: a replace sent for an ACL index of the old process, which the new
// one refuses, and an interface that forwards unfiltered.
func TestApplyAfterAVPPRestartCreatesAndBindsAgain(t *testing.T) {
	const ifaceAfter = interface_types.InterfaceIndex(9)

	b := newOpsBackend()
	before := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
	before.nextIdx = 40
	if err := applyWithOpsLocked(b, before, oneChainTable()); err != nil {
		t.Fatalf("apply before the restart: %v", err)
	}
	oldIndex, ok := b.aclIndexes["ze/wan/input"]
	if !ok {
		t.Fatal("the first apply recorded no ACL index")
	}

	after := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": ifaceAfter})
	if err := applyWithOpsLocked(b, after, oneChainTable()); err != nil {
		t.Fatalf("apply after the restart: %v", err)
	}
	if len(after.existingACL) != 1 {
		t.Fatalf("the restarted VPP holds %d ACL(s), want 1, calls: %v", len(after.existingACL), after.calls)
	}
	newIndex := after.existingACL[0].Index
	if newIndex == oldIndex {
		t.Fatalf("the test gave both processes ACL index %d, so it proves nothing", oldIndex)
	}
	if got := b.aclIndexes["ze/wan/input"]; got != newIndex {
		t.Errorf("the backend remembers ACL index %d, want %d", got, newIndex)
	}
	assertACLBinding(t, after, ifaceAfter, 1, []uint32{newIndex})
}

// retryTestBackend embeds *backend (inheriting LinkHoldBackend) and routes
// Apply through a swappable vppOps so tests exercise firewall.ApplyTables,
// firewall.ApplyAll, firewall.ReapplyBackend, CompleteLinkHoldApply,
// OnLinkHoldApplyOutcome, and restoredFollower end-to-end.
type retryTestBackend struct {
	*backend

	opsMu         sync.Mutex
	ops           vppOps
	wrapBrokenErr bool
	markOnApply   bool
	applyGate     chan struct{}
	applyNotify   chan error
	applyCount    atomic.Int64
}

func (r *retryTestBackend) setOps(ops vppOps) {
	r.opsMu.Lock()
	r.ops = ops
	r.opsMu.Unlock()
}

func (r *retryTestBackend) setWrapBroken(v bool) {
	r.opsMu.Lock()
	r.wrapBrokenErr = v
	r.opsMu.Unlock()
}

func (r *retryTestBackend) Apply(desired []firewall.Table) error {
	r.opsMu.Lock()
	ops := r.ops
	wrapBroken := r.wrapBrokenErr
	gate := r.applyGate
	r.opsMu.Unlock()

	if gate != nil {
		<-gate
	}

	r.backend.mu.Lock()
	err := r.backend.applyWithOps(ops, desired)
	r.backend.mu.Unlock()
	if err != nil && wrapBroken {
		err = fmt.Errorf("%w: %w", errVPPConnectionLost, err)
	}
	r.applyCount.Add(1)
	if r.applyNotify != nil {
		select {
		case r.applyNotify <- err:
		default:
		}
	}
	return err
}

func (r *retryTestBackend) CompleteLinkHoldApply(ticket any, mayMark, isConfigApply bool) error {
	r.opsMu.Lock()
	forceMark := r.markOnApply
	r.opsMu.Unlock()
	return r.backend.CompleteLinkHoldApply(ticket, mayMark || forceMark, isConfigApply)
}

type retryHarness struct {
	name         string
	tb           *retryTestBackend
	hold         *vppcomp.LinkHold
	owner        vppcomp.LinkOwner
	clock        *fakeNATClock
	connected    atomic.Bool
	raiseMu      sync.Mutex
	raiseFn      vppcomp.RaiseFunc
	raised       []uint32
	terminalMu   sync.Mutex
	terminalDown []uint32
	unsubDown    func()
}

func setupRetryHarness(t *testing.T, name string) *retryHarness {
	t.Helper()
	report.ResetForTest()

	h := &retryHarness{
		name:  name,
		hold:  vppcomp.NewLinkHold(),
		clock: newFakeNATClock(),
	}
	h.hold.SetDesiredHold(true)
	h.connected.Store(true)
	h.raiseFn = func(_ *vppcomp.Connector, link vppcomp.WaitingLink) vppcomp.RaiseResult {
		h.raiseMu.Lock()
		h.raised = append(h.raised, link.SwIfIndex)
		h.raiseMu.Unlock()
		return vppcomp.RaiseResult{Outcome: vppcomp.RaiseUp}
	}
	owner, err := h.hold.RegisterLinkRaiser("test-iface", func(conn *vppcomp.Connector, link vppcomp.WaitingLink) vppcomp.RaiseResult {
		h.raiseMu.Lock()
		fn := h.raiseFn
		h.raiseMu.Unlock()
		return fn(conn, link)
	})
	if err != nil {
		t.Fatalf("RegisterLinkRaiser: %v", err)
	}
	h.owner = owner
	h.unsubDown = h.hold.RegisterTerminalDownListener(func(link vppcomp.WaitingLink) {
		h.terminalMu.Lock()
		h.terminalDown = append(h.terminalDown, link.SwIfIndex)
		h.terminalMu.Unlock()
	})

	b := newOpsBackend()
	b.hold = h.hold
	b.connectedFn = h.connected.Load
	tb := &retryTestBackend{
		backend:     b,
		markOnApply: true,
		applyNotify: make(chan error, 32),
	}
	b.restored = newRestoredFollower(
		nil,
		h.hold,
		b.isConnected,
		func() error { return firewall.ReapplyBackend(name) },
		reapplyRetryInterval,
		h.clock.newTimer,
		nil,
	)
	h.tb = tb

	if err := firewall.RegisterBackend(name, func() (firewall.Backend, error) { return tb, nil }); err != nil {
		t.Fatalf("RegisterBackend(%q): %v", name, err)
	}
	if err := firewall.LoadBackend(name); err != nil {
		t.Fatalf("LoadBackend(%q): %v", name, err)
	}

	t.Cleanup(func() {
		h.unsubDown()
		_ = firewall.RegisterTables(testOwnerFirewall, nil)
		_ = firewall.RegisterTables(testOwnerFlowspec, nil)
		_ = firewall.CloseBackend()
		b.restored.Wait()
		_ = firewall.UnregisterBackendForTest(name)
		report.ResetForTest()
	})
	return h
}

func (h *retryHarness) setRaise(fn vppcomp.RaiseFunc) {
	h.raiseMu.Lock()
	h.raiseFn = fn
	h.raiseMu.Unlock()
}

func (h *retryHarness) resetRaiseDefault() {
	h.setRaise(func(_ *vppcomp.Connector, link vppcomp.WaitingLink) vppcomp.RaiseResult {
		h.raiseMu.Lock()
		h.raised = append(h.raised, link.SwIfIndex)
		h.raiseMu.Unlock()
		return vppcomp.RaiseResult{Outcome: vppcomp.RaiseUp}
	})
}

func (h *retryHarness) raisedSnapshot() []uint32 {
	h.raiseMu.Lock()
	defer h.raiseMu.Unlock()
	return slices.Clone(h.raised)
}

func (h *retryHarness) terminalDownSnapshot() []uint32 {
	h.terminalMu.Lock()
	defer h.terminalMu.Unlock()
	return slices.Clone(h.terminalDown)
}

func (h *retryHarness) waitApply(t *testing.T) error {
	t.Helper()
	select {
	case err := <-h.tb.applyNotify:
		return err
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for apply")
		return nil
	}
}

func (h *retryHarness) assertNoTimerArmed(t *testing.T) {
	t.Helper()
	select {
	case tm := <-h.clock.created:
		t.Fatalf("unexpected retry timer armed with duration %v", tm.duration)
	case <-time.After(40 * time.Millisecond):
	}
}

func (h *retryHarness) assertNoApply(t *testing.T) {
	t.Helper()
	select {
	case err := <-h.tb.applyNotify:
		t.Fatalf("unexpected apply ran (err=%v)", err)
	case <-time.After(40 * time.Millisecond):
	}
}

func findReapplyWarnings() []report.Issue {
	warnings := report.Warnings()
	var out []report.Issue
	for i := range warnings {
		if warnings[i].Code == testReapplyDoctorCode {
			out = append(out, warnings[i])
		}
	}
	return out
}

func assertNoAnswerFinding(t *testing.T, label, wantLink string) {
	t.Helper()
	warns := findReapplyWarnings()
	if len(warns) != 1 {
		t.Fatalf("%s: doctor-firewall-reapply warnings = %+v, want 1", label, warns)
	}
	w := warns[0]
	lower := strings.ToLower(w.Message)
	if !strings.Contains(lower, testNoAnswerText) {
		t.Errorf("%s: finding must say 'no answer', got %q", label, w.Message)
	}
	if strings.Contains(lower, "refused") {
		t.Errorf("%s: missing-answer finding must not say 'refused', got %q", label, w.Message)
	}
	if strings.Contains(lower, "not filtered") {
		t.Errorf("%s: finding must not say 'not filtered' while links wait, got %q", label, w.Message)
	}
	if !strings.Contains(w.Message, wantLink) {
		t.Errorf("%s: finding %q must name waiting link %q", label, w.Message, wantLink)
	}
	if !strings.Contains(w.Message, "30 seconds") {
		t.Errorf("%s: finding %q must mention 30 seconds retry", label, w.Message)
	}
	if w.Fix != testReapplyFix {
		t.Errorf("%s: fix = %q, want %q", label, w.Fix, testReapplyFix)
	}
	if strings.Contains(strings.ToLower(w.Fix), "restart firewall") {
		t.Errorf("%s: fix must never advise restarting firewall plugin, got %q", label, w.Fix)
	}
}

func waitNoReapplyWarnings(t *testing.T, label string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(findReapplyWarnings()) == 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%s: doctor-firewall-reapply stayed active: %+v", label, findReapplyWarnings())
}

func waitRaisedContains(t *testing.T, h *retryHarness, want uint32, label string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if slices.Contains(h.raisedSnapshot(), want) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%s: link %d was not raised; raised=%v", label, want, h.raisedSnapshot())
}

func zeOneChainTable() []firewall.Table {
	tbl := oneChainTable()
	tbl[0].Name = "ze_wan"
	return tbl
}

func zeNATMasqueradeTable() []firewall.Table {
	tbl := natMasqueradeTable()
	tbl[0].Name = "ze_nat"
	return tbl
}

// VALIDATES: AC-15, AC-20, and AC-21 -- restoredFollower arms a 30-second
// retry and raises doctor-firewall-reapply saying "no answer" (not "refused")
// naming waiting links after a missing answer from an ACL request, a link
// raise, a NAT request wrapping sdk.ErrRunningConfigLost, removal of replaced
// rules wrapping sdk.ErrRunningConfigLost, an undo after a refused request
// wrapping sdk.ErrRunningConfigLost, an undo after an unanswered request
// wrapping sdk.ErrRunningConfigLost, and a pass of another owner; no retry
// runs after an answered refusal, with no waiting link, with only open-commit
// links, with no connection, after a broken socket, or after worker Stop; and
// PPPoE wakes coalesce into one apply.
// PREVENTS: links staying down permanently after a single lost VPP reply,
// spurious retries after a refusal or broken socket, or per-session apply storms
// when many PPPoE subscribers connect together.
func TestReapplyTriesAgainAfterNoAnswer(t *testing.T) {
	type noAnswerCase struct {
		name           string
		tables         []firewall.Table
		wantConfigLost bool
		setupFail      func(h *retryHarness, ops *fakeOps)
		trigger        func(h *retryHarness) error
	}

	noAnswerCases := []noAnswerCase{
		{
			name:   "acl_request",
			tables: zeOneChainTable(),
			setupFail: func(_ *retryHarness, ops *fakeOps) {
				ops.addFailOn[testZeWanInputTag] = core.ErrReplyTimeout
			},
			trigger: func(h *retryHarness) error {
				return firewall.ReapplyBackend(h.name)
			},
		},
		{
			name:   "link_raise",
			tables: zeOneChainTable(),
			setupFail: func(h *retryHarness, _ *fakeOps) {
				h.setRaise(func(_ *vppcomp.Connector, _ vppcomp.WaitingLink) vppcomp.RaiseResult {
					return vppcomp.RaiseResult{Outcome: vppcomp.RaiseNoAnswer, Err: core.ErrReplyTimeout}
				})
			},
			trigger: func(h *retryHarness) error {
				return firewall.ReapplyBackend(h.name)
			},
		},
		{
			name:           "nat_request_wrapping_running_config_lost",
			tables:         zeNATMasqueradeTable(),
			wantConfigLost: true,
			setupFail: func(_ *retryHarness, ops *fakeOps) {
				// Step 3 bindACLs succeeds (attempt 1), step 4 writeNAT times out,
				// undo's restoreInterfaceACLListLocked fails (attempt 2) -> RunningConfigLost.
				ops.natStaticFailOn[natOutsideRecordTag] = core.ErrReplyTimeout
				ops.bindFailAt = 2
			},
			trigger: func(h *retryHarness) error {
				return firewall.ReapplyBackend(h.name)
			},
		},
		{
			name:           "remove_replaced_wrapping_running_config_lost",
			tables:         zeOneChainTable(),
			wantConfigLost: true,
			setupFail: func(_ *retryHarness, ops *fakeOps) {
				ops.existingACL = []aclDumpEntry{{Index: 99, Tag: "ze/stale/input"}}
				ops.delFailOn[99] = core.ErrReplyTimeout
			},
			trigger: func(h *retryHarness) error {
				return firewall.ReapplyBackend(h.name)
			},
		},
		{
			name:           "undo_after_refused_request_wrapping_running_config_lost",
			tables:         zeOneChainTable(),
			wantConfigLost: true,
			setupFail: func(_ *retryHarness, ops *fakeOps) {
				// bindACLs fails with refusal on attempt 1, restore succeeds on attempt 2,
				// then undo's aclDel(1) times out -> RunningConfigLost wrapping ErrKernelTimeout.
				ops.bindFailAt = 1
				ops.delFailOn[1] = core.ErrReplyTimeout
			},
			trigger: func(h *retryHarness) error {
				return firewall.ReapplyBackend(h.name)
			},
		},
		{
			name:           "undo_after_unanswered_request_wrapping_running_config_lost",
			tables:         zeOneChainTable(),
			wantConfigLost: true,
			setupFail: func(_ *retryHarness, ops *fakeOps) {
				// bindACLs times out on attempt 1, and undo's restore also times out -> RunningConfigLost.
				ops.bindFailOn[5] = core.ErrReplyTimeout
			},
			trigger: func(h *retryHarness) error {
				return firewall.ReapplyBackend(h.name)
			},
		},
		{
			name:   "pass_of_another_owner",
			tables: zeOneChainTable(),
			setupFail: func(_ *retryHarness, ops *fakeOps) {
				ops.addFailOn["ze/ze_flowspec/input"] = core.ErrReplyTimeout
			},
			trigger: func(_ *retryHarness) error {
				fs := zeOneChainTable()
				fs[0].Name = "ze_flowspec"
				_, err := firewall.ApplyTables(testOwnerFlowspec, fs)
				return err
			},
		},
	}

	for idx := range noAnswerCases {
		tc := noAnswerCases[idx]
		t.Run("retries_"+tc.name, func(t *testing.T) {
			h := setupRetryHarness(t, fmt.Sprintf("vpp-retry-case-%d", idx))
			if err := firewall.RegisterTables(testOwnerFirewall, tc.tables); err != nil {
				t.Fatalf("RegisterTables: %v", err)
			}

			if !h.hold.RequestUp(vppcomp.WaitingLink{SwIfIndex: 5, Name: testEth0Name, Owner: h.owner}) {
				t.Fatal("eth0 should wait while unfiltered")
			}

			failOps := newFakeOps(map[string]interface_types.InterfaceIndex{testEth0Name: 5})
			tc.setupFail(h, failOps)
			h.tb.setOps(failOps)

			err := tc.trigger(h)
			_ = h.waitApply(t)
			if tc.name == "link_raise" {
				if err != nil {
					t.Fatalf("link_raise ReapplyBackend = %v, want nil (rules applied)", err)
				}
			} else {
				if !firewall.IsMissingAnswer(err) {
					t.Fatalf("%s error = %v, want IsMissingAnswer=true", tc.name, err)
				}
				if tc.wantConfigLost && !errors.Is(err, sdk.ErrRunningConfigLost) {
					t.Fatalf("%s error = %v, want sdk.ErrRunningConfigLost", tc.name, err)
				}
			}

			// 30s retry timer armed, finding says "no answer" + "eth0" + "30 seconds", zero interface/down.
			tm := h.clock.waitTimer(t)
			if tm.duration != reapplyRetryInterval {
				t.Fatalf("%s retry timer duration = %v, want %v", tc.name, tm.duration, reapplyRetryInterval)
			}
			assertNoAnswerFinding(t, tc.name, testEth0Name)
			if got := h.terminalDownSnapshot(); len(got) != 0 {
				t.Fatalf("%s published interface/down while retrying: %v", tc.name, got)
			}

			// Repair VPP and fire the 30s retry timer -> rules apply, link rises, finding clears.
			h.resetRaiseDefault()
			h.tb.setOps(newFakeOps(map[string]interface_types.InterfaceIndex{testEth0Name: 5}))
			h.clock.fire(tm)
			if retryErr := h.waitApply(t); retryErr != nil {
				t.Fatalf("%s retry apply failed: %v", tc.name, retryErr)
			}
			waitRaisedContains(t, h, 5, tc.name)
			waitNoReapplyWarnings(t, tc.name)
			h.assertNoTimerArmed(t)
			if got := h.terminalDownSnapshot(); len(got) != 0 {
				t.Fatalf("%s published interface/down across retry recovery: %v", tc.name, got)
			}
		})
	}

	t.Run("no_retry_after_answered_refusal", func(t *testing.T) {
		h := setupRetryHarness(t, "vpp-retry-refusal")
		if err := firewall.RegisterTables(testOwnerFirewall, zeOneChainTable()); err != nil {
			t.Fatalf("RegisterTables: %v", err)
		}
		h.hold.RequestUp(vppcomp.WaitingLink{SwIfIndex: 5, Name: testEth0Name, Owner: h.owner})

		ops := newFakeOps(map[string]interface_types.InterfaceIndex{testEth0Name: 5})
		ops.addFailOn[testZeWanInputTag] = errors.New("vpp refused acl")
		h.tb.setOps(ops)

		err := firewall.ReapplyBackend(h.name)
		_ = h.waitApply(t)
		if err == nil || firewall.IsMissingAnswer(err) {
			t.Fatalf("expected answered refusal, got %v", err)
		}
		h.assertNoTimerArmed(t)
		if got := h.terminalDownSnapshot(); !slices.Equal(got, []uint32{5}) {
			t.Fatalf("answered refusal terminalDown = %v, want [5]", got)
		}
		warns := findReapplyWarnings()
		if len(warns) != 1 {
			t.Fatalf("refusal warnings = %+v, want 1", warns)
		}
		if strings.Contains(strings.ToLower(warns[0].Message), testNoAnswerText) {
			t.Errorf("refusal finding misreported as no answer: %q", warns[0].Message)
		}
		if !strings.Contains(warns[0].Message, testEth0Name) {
			t.Errorf("refusal finding %q missing eth0", warns[0].Message)
		}
	})

	t.Run("no_retry_with_no_waiting_link", func(t *testing.T) {
		h := setupRetryHarness(t, "vpp-retry-no-links")
		if err := firewall.RegisterTables(testOwnerFirewall, zeOneChainTable()); err != nil {
			t.Fatalf("RegisterTables: %v", err)
		}
		ops := newFakeOps(map[string]interface_types.InterfaceIndex{testEth0Name: 5})
		ops.addFailOn[testZeWanInputTag] = core.ErrReplyTimeout
		h.tb.setOps(ops)

		if err := firewall.ReapplyBackend(h.name); !firewall.IsMissingAnswer(err) {
			t.Fatalf("ReapplyBackend = %v, want missing answer", err)
		}
		_ = h.waitApply(t)
		h.assertNoTimerArmed(t)
	})

	t.Run("no_retry_with_only_open_commit_links", func(t *testing.T) {
		h := setupRetryHarness(t, "vpp-retry-open-commit")
		if err := firewall.RegisterTables(testOwnerFirewall, zeOneChainTable()); err != nil {
			t.Fatalf("RegisterTables: %v", err)
		}
		h.hold.BeginOpenCommit()
		h.hold.OnCreated(6)
		h.hold.RequestUp(vppcomp.WaitingLink{SwIfIndex: 6, Name: "eth1", Owner: h.owner})

		ops := newFakeOps(map[string]interface_types.InterfaceIndex{"eth1": 6})
		ops.addFailOn[testZeWanInputTag] = core.ErrReplyTimeout
		h.tb.setOps(ops)

		fs := zeOneChainTable()
		fs[0].Name = "ze_flowspec"
		if _, err := firewall.ApplyTables(testOwnerFlowspec, fs); !firewall.IsMissingAnswer(err) {
			t.Fatalf("ApplyTables = %v, want missing answer", err)
		}
		_ = h.waitApply(t)
		h.assertNoTimerArmed(t)
		if warns := findReapplyWarnings(); len(warns) != 0 {
			t.Fatalf("open-commit-only link raised reapply warning for other owner: %+v", warns)
		}
		h.hold.EndOpenCommit()
	})

	t.Run("no_retry_when_disconnected", func(t *testing.T) {
		h := setupRetryHarness(t, "vpp-retry-disconnected")
		if err := firewall.RegisterTables(testOwnerFirewall, zeOneChainTable()); err != nil {
			t.Fatalf("RegisterTables: %v", err)
		}
		h.hold.RequestUp(vppcomp.WaitingLink{SwIfIndex: 5, Name: testEth0Name, Owner: h.owner})
		h.connected.Store(false)

		ops := newFakeOps(map[string]interface_types.InterfaceIndex{testEth0Name: 5})
		ops.addFailOn[testZeWanInputTag] = core.ErrReplyTimeout
		h.tb.setOps(ops)

		if err := firewall.ReapplyBackend(h.name); !firewall.IsMissingAnswer(err) {
			t.Fatalf("ReapplyBackend = %v, want missing answer", err)
		}
		_ = h.waitApply(t)
		h.assertNoTimerArmed(t)
	})

	t.Run("no_retry_and_no_down_when_socket_breaks_during_pass", func(t *testing.T) {
		h := setupRetryHarness(t, "vpp-retry-broken-socket")
		if err := firewall.RegisterTables(testOwnerFirewall, zeOneChainTable()); err != nil {
			t.Fatalf("RegisterTables: %v", err)
		}
		h.hold.RequestUp(vppcomp.WaitingLink{SwIfIndex: 5, Name: testEth0Name, Owner: h.owner})

		ops := newFakeOps(map[string]interface_types.InterfaceIndex{testEth0Name: 5})
		ops.addFailOn[testZeWanInputTag] = core.ErrReplyTimeout
		h.tb.setOps(ops)
		h.tb.setWrapBroken(true)

		err := firewall.ReapplyBackend(h.name)
		_ = h.waitApply(t)
		if !errors.Is(err, errVPPConnectionLost) {
			t.Fatalf("broken socket error = %v, want errVPPConnectionLost", err)
		}
		h.assertNoTimerArmed(t)
		if got := h.terminalDownSnapshot(); len(got) != 0 {
			t.Fatalf("broken socket published interface/down: %v", got)
		}
		if warns := findReapplyWarnings(); len(warns) != 0 {
			t.Fatalf("broken socket raised doctor-firewall-reapply: %+v", warns)
		}
	})

	t.Run("no_retry_after_worker_stop", func(t *testing.T) {
		h := setupRetryHarness(t, "vpp-retry-stop")
		if err := firewall.RegisterTables(testOwnerFirewall, zeOneChainTable()); err != nil {
			t.Fatalf("RegisterTables: %v", err)
		}
		h.hold.RequestUp(vppcomp.WaitingLink{SwIfIndex: 5, Name: testEth0Name, Owner: h.owner})

		ops := newFakeOps(map[string]interface_types.InterfaceIndex{testEth0Name: 5})
		ops.addFailOn[testZeWanInputTag] = core.ErrReplyTimeout
		h.tb.setOps(ops)

		if err := firewall.ReapplyBackend(h.name); !firewall.IsMissingAnswer(err) {
			t.Fatalf("ReapplyBackend = %v, want missing answer", err)
		}
		_ = h.waitApply(t)
		tm := h.clock.waitTimer(t)

		h.tb.backend.restored.Stop()
		h.tb.backend.restored.Wait()
		if !tm.stopped.Load() {
			t.Fatal("Stop() did not stop the active retry timer")
		}
		h.clock.fire(tm)
		h.assertNoApply(t)
	})

	t.Run("pppoe_wake_coalesces_into_one_apply", func(t *testing.T) {
		h := setupRetryHarness(t, "vpp-retry-pppoe-wake")
		if err := firewall.RegisterTables(testOwnerFirewall, zeOneChainTable()); err != nil {
			t.Fatalf("RegisterTables: %v", err)
		}
		ifaces := map[string]interface_types.InterfaceIndex{}
		for i := uint32(10); i < 20; i++ {
			ifaces[fmt.Sprintf("pppoe%d", i)] = interface_types.InterfaceIndex(i)
		}
		ops := newFakeOps(ifaces)
		h.tb.setOps(ops)

		// Gate the first apply so 9 more sessions arrive while apply #1 runs
		// and coalesce into at most one follow-up apply (never 10 applies).
		gate := make(chan struct{})
		h.tb.opsMu.Lock()
		h.tb.applyGate = gate
		h.tb.opsMu.Unlock()

		h.hold.OnCreatedOutsideCommit(10)
		h.hold.RequestUp(vppcomp.WaitingLink{SwIfIndex: 10, Name: "pppoe10", Owner: h.owner, OutsideCommit: true})
		for i := uint32(11); i < 20; i++ {
			h.hold.OnCreatedOutsideCommit(i)
			h.hold.RequestUp(vppcomp.WaitingLink{
				SwIfIndex:     i,
				Name:          fmt.Sprintf("pppoe%d", i),
				Owner:         h.owner,
				OutsideCommit: true,
			})
		}
		// Release the gate once all 10 sessions are registered.
		close(gate)

		for i := uint32(10); i < 20; i++ {
			waitRaisedContains(t, h, i, "pppoe_wake")
		}
		got := h.tb.applyCount.Load()
		if got < 1 || got > 2 {
			t.Fatalf("10 concurrent PPPoE sessions triggered %d applies, want 1 or 2 coalesced applies", got)
		}
		time.Sleep(40 * time.Millisecond)
		if after := h.tb.applyCount.Load(); after != got {
			t.Fatalf("extra PPPoE apply ran after all sessions were raised: %d -> %d", got, after)
		}
	})
}

type fwAdoptedTestSub struct {
	id uint64
	fn func(any)
}

type fwAdoptedTestBus struct {
	mu     sync.Mutex
	nextID uint64
	subs   map[string][]fwAdoptedTestSub
}

var _ ze.EventBus = (*fwAdoptedTestBus)(nil)

func newFWAdoptedTestBus() *fwAdoptedTestBus {
	return &fwAdoptedTestBus{subs: make(map[string][]fwAdoptedTestSub)}
}

func (b *fwAdoptedTestBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	k := namespace + ":" + eventType
	b.mu.Lock()
	b.nextID++
	id := b.nextID
	b.subs[k] = append(b.subs[k], fwAdoptedTestSub{id: id, fn: handler})
	b.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			b.mu.Lock()
			list := b.subs[k]
			for i := range list {
				if list[i].id == id {
					b.subs[k] = slices.Delete(list, i, i+1)
					break
				}
			}
			b.mu.Unlock()
		})
	}
}

func (b *fwAdoptedTestBus) Emit(namespace, eventType string, payload any) (int, error) {
	k := namespace + ":" + eventType
	b.mu.Lock()
	list := slices.Clone(b.subs[k])
	b.mu.Unlock()
	for _, s := range list {
		s.fn(payload)
	}
	return len(list), nil
}

// VALIDATES: spec-vpp-failure-lifecycle D-8 (Phase 5) -- emitting vpp/adopted
// causes firewall/vpp to reapply desired tables via restoredFollower without
// discarding same-process rate-limit tracking.
// PREVENTS: vpp/adopted leaving firewall tables unapplied or dropping limits
// after form-1 adoption.
func TestFirewallVPPAdoptedReappliesTables(t *testing.T) {
	const name = "vpp-adopted-test"
	h := setupRetryHarness(t, name)
	if err := firewall.RegisterTables(testOwnerFirewall, zeOneChainTable()); err != nil {
		t.Fatalf("RegisterTables: %v", err)
	}

	ops := newFakeOps(map[string]interface_types.InterfaceIndex{testEth0Name: 5})
	h.tb.setOps(ops)

	bus := newFWAdoptedTestBus()
	follower := newRestoredFollower(
		bus,
		h.hold,
		h.tb.backend.isConnected,
		func() error { return firewall.ReapplyBackend(name) },
		reapplyRetryInterval,
		h.clock.newTimer,
		nil,
	)
	t.Cleanup(func() {
		follower.Stop()
		follower.Wait()
	})

	if _, err := bus.Emit(vppevents.Namespace, vppevents.EventAdopted, ""); err != nil {
		t.Fatalf("Emit(EventAdopted): %v", err)
	}
	if err := h.waitApply(t); err != nil {
		t.Fatalf("reapply after EventAdopted failed: %v", err)
	}
	if len(ops.existingACL) != 1 {
		t.Fatalf("ACLs after vpp/adopted = %d, want 1", len(ops.existingACL))
	}
}

// VALIDATES: spec-vpp-failure-lifecycle D-4, AC-43 (Phase 5) -- unanswered
// firewall apply keeps checkFirewallVPPRecovery pending even without waiting
// links, while an answered VPP refusal or a clean apply clears it.
// PREVENTS: ending form-2 recovery before an unanswered firewall pass settles,
// or holding recovery open forever on a VPP refusal.
func TestFirewallVPPRecoveryConditionUnansweredVsRefusal(t *testing.T) {
	const name = "vpp-recovery-cond-test"
	h := setupRetryHarness(t, name)
	prev := activeFirewallVPP.Swap(h.tb.backend)
	t.Cleanup(func() {
		activeFirewallVPP.CompareAndSwap(h.tb.backend, prev)
	})

	if err := firewall.RegisterTables(testOwnerFirewall, zeOneChainTable()); err != nil {
		t.Fatalf("RegisterTables: %v", err)
	}

	timeoutOps := newFakeOps(map[string]interface_types.InterfaceIndex{testEth0Name: 5})
	timeoutOps.addFailOn[testZeWanInputTag] = core.ErrReplyTimeout
	h.tb.setOps(timeoutOps)

	if err := firewall.ReapplyBackend(name); !firewall.IsMissingAnswer(err) {
		t.Fatalf("ReapplyBackend on timeout = %v, want IsMissingAnswer", err)
	}
	_ = h.waitApply(t)

	pending, detail := checkFirewallVPPRecovery(context.Background())
	if !pending || detail == "" {
		t.Fatalf("checkFirewallVPPRecovery after timeout = (%v, %q), want (true, non-empty)", pending, detail)
	}

	// Answered VPP refusal must clear pending so recovery is not held open.
	refuseOps := newFakeOps(map[string]interface_types.InterfaceIndex{testEth0Name: 5})
	refuseOps.addFailOn[testZeWanInputTag] = errors.New("vpp refused acl")
	h.tb.setOps(refuseOps)

	if err := firewall.ReapplyBackend(name); err == nil || firewall.IsMissingAnswer(err) {
		t.Fatalf("ReapplyBackend on refusal = %v, want answered refusal", err)
	}
	_ = h.waitApply(t)

	if pending, _ := checkFirewallVPPRecovery(context.Background()); pending {
		t.Fatal("checkFirewallVPPRecovery stayed pending after answered VPP refusal")
	}

	// Restore timeout pending, then clear on clean apply.
	h.tb.setOps(timeoutOps)
	_ = firewall.ReapplyBackend(name)
	_ = h.waitApply(t)
	if pending, _ := checkFirewallVPPRecovery(context.Background()); !pending {
		t.Fatal("expected pending=true before clean recovery apply")
	}

	h.tb.setOps(newFakeOps(map[string]interface_types.InterfaceIndex{testEth0Name: 5}))
	if err := firewall.ReapplyBackend(name); err != nil {
		t.Fatalf("clean ReapplyBackend = %v, want nil", err)
	}
	_ = h.waitApply(t)

	if pending, _ := checkFirewallVPPRecovery(context.Background()); pending {
		t.Fatal("checkFirewallVPPRecovery stayed pending after clean apply")
	}
}
