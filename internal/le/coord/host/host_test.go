package host

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/le/coord"
)

func testCoordDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("ZE_COORD_STATE_DIR", dir)
	env.ResetCache()
	t.Cleanup(env.ResetCache)
	return dir
}

// VALIDATES: shared slots admit concurrently up to max-slots, exclusive leases
// wait until all shared slots drain and block subsequent shared requests, and
// priority rules + anti-starvation aging order queue promotion fairly.
// PREVENTS: overcommitting remote compile hosts, concurrent shared access during
// exclusive jobs, and permanent starvation of normal-priority waiters.
func TestHostSharedExclusivePriorityAndAging(t *testing.T) {
	dir := testCoordDir(t)

	// Configure host "linux-b" with 2 slots and a vpp priority rule.
	_, code := Answer([]string{verbConfigure, kwHost, "linux-b", kwSlots, "2"})
	if code != 0 {
		t.Fatalf("configure exit = %d, want 0", code)
	}
	if err := coord.WithState(dir, func(st *coord.State) (bool, error) {
		hs := coord.EnsureHost(st, "linux-b")
		hs.PriorityRules = []coord.PriorityRule{{
			Name:     "vpp",
			Keywords: []string{"vpp"},
			Priority: 10,
		}}
		return true, nil
	}); err != nil {
		t.Fatalf("seed priority rule: %v", err)
	}

	// Acquire 2 shared slots on linux-b.
	_, code = Answer([]string{verbAcquire, kwHost, "linux-b", kwAgent, "a1", kwPurpose, "bgp unit"})
	if code != 0 {
		t.Fatalf("acquire a1 exit = %d, want 0", code)
	}
	_, code = Answer([]string{verbAcquire, kwHost, "linux-b", kwAgent, "a2", kwPurpose, "ospf unit"})
	if code != 0 {
		t.Fatalf("acquire a2 exit = %d, want 0", code)
	}

	// Third shared request is queued at pos 1.
	qVal, code := Answer([]string{verbAcquire, kwHost, "linux-b", kwAgent, "a3", kwPurpose, "isis unit"})
	if code != 2 {
		t.Fatalf("acquire a3 while full exit = %d, want 2", code)
	}
	qRes, ok := qVal.(AcquireResult)
	if !ok {
		t.Fatalf("qVal type = %T, want AcquireResult", qVal)
	}
	if qRes.QueuePos != 1 {
		t.Fatalf("a3 queue pos = %d, want 1", qRes.QueuePos)
	}

	// High-priority vpp request jumps ahead of fresh a3.
	qVpp, code := Answer([]string{verbAcquire, kwHost, "linux-b", kwAgent, "a4", kwPurpose, "vpp crash fix"})
	if code != 2 {
		t.Fatalf("acquire a4 exit = %d, want 2", code)
	}
	qVppRes, ok := qVpp.(AcquireResult)
	if !ok {
		t.Fatalf("qVpp type = %T, want AcquireResult", qVpp)
	}
	if qVppRes.QueuePos != 1 {
		t.Fatalf("vpp a4 queue pos = %d, want 1", qVppRes.QueuePos)
	}

	// Release a1 -> promotes a4 (vpp) before a3.
	relVal, code := Answer([]string{verbRelease, kwHost, "linux-b", kwAgent, "a1", kwNotes, "done"})
	if code != 0 {
		t.Fatalf("release a1 exit = %d, want 0", code)
	}
	rel, ok := relVal.(ReleaseResult)
	if !ok {
		t.Fatalf("release a1 type = %T, want ReleaseResult", relVal)
	}
	if len(rel.Promoted) != 1 || rel.Promoted[0].Agent != "a4" {
		t.Fatalf("promoted = %+v, want [a4]", rel.Promoted)
	}

	// Verify anti-starvation aging: if a3 waited 60 minutes (+12 effective prio),
	// a3 outranks a brand-new vpp request (base 10).
	now := nowSec()
	oldNormal := coord.Waiter{Agent: "old", Priority: 0, RequestedAt: now - (60 * 60)}
	freshVPP := coord.Waiter{Agent: "fresh-vpp", Priority: 10, RequestedAt: now}
	q := []coord.Waiter{freshVPP, oldNormal}
	SortQueue(q, now)
	if q[0].Agent != "old" {
		t.Fatalf("aging sort put %q first, want \"old\"", q[0].Agent)
	}

	// Exclusive request cannot be admitted while a2 and a4 hold slots.
	_, code = Answer([]string{verbAcquire, kwHost, "linux-b", kwAgent, "excl", kwPurpose, "kernel upgrade", kwExclusive})
	if code != 2 {
		t.Fatalf("exclusive while shared active exit = %d, want 2", code)
	}

	// Cancel a3, release a2 & a4 -> excl gets promoted alone.
	_, _ = Answer([]string{verbCancel, kwHost, "linux-b", kwAgent, "a3"})
	_, _ = Answer([]string{verbRelease, kwHost, "linux-b", kwAgent, "a2"})
	rel4, code := Answer([]string{verbRelease, kwHost, "linux-b", kwAgent, "a4"})
	if code != 0 {
		t.Fatalf("release a4 exit = %d, want 0", code)
	}
	rel4Res, ok := rel4.(ReleaseResult)
	if !ok {
		t.Fatalf("release a4 type = %T, want ReleaseResult", rel4)
	}
	if p := rel4Res.Promoted; len(p) != 1 || p[0].Agent != "excl" || !p[0].Exclusive {
		t.Fatalf("promoted = %+v, want exclusive excl", p)
	}

	// While exclusive is held, another shared request queues even though MaxSlots is 2.
	_, code = Answer([]string{verbAcquire, kwHost, "linux-b", kwAgent, "a5", kwPurpose, "unit"})
	if code != 2 {
		t.Fatalf("shared while exclusive held exit = %d, want 2", code)
	}
}

// VALIDATES: lease TTL expiration automatically drops expired holders and
// promotes waiting requests, and `runUnderLease` acquires, executes, records
// exit code, and releases unconditionally.
func TestRunUnderLeaseAndTTLExpiration(t *testing.T) {
	dir := testCoordDir(t)

	// Seed an expired holder and verify report expires it.
	if err := coord.WithState(dir, func(st *coord.State) (bool, error) {
		hs := coord.EnsureHost(st, "claude")
		hs.MaxSlots = 1
		hs.Holders = []coord.Lease{{
			Agent:     "dead-agent",
			Purpose:   "hung",
			GrantedAt: nowSec() - 300,
			ExpiresAt: nowSec() - 10,
		}}
		return true, nil
	}); err != nil {
		t.Fatalf("seed expired holder: %v", err)
	}

	var stdout, stderr bytes.Buffer
	exitCode := runUnderLease(context.Background(), dir, acquireRequest{
		Host:    "claude",
		Agent:   "runner",
		Purpose: "echo smoke",
		TTL:     20 * time.Second,
		Timeout: 5 * time.Second,
		Poll:    10 * time.Millisecond,
	}, []string{"sh", "-c", "echo lease-ok; exit 0"}, &stdout, &stderr)
	if exitCode != 0 {
		t.Fatalf("runUnderLease exit = %d, stderr=%s", exitCode, stderr.String())
	}
	if !strings.Contains(stdout.String(), "lease-ok") {
		t.Fatalf("stdout = %q, want lease-ok", stdout.String())
	}

	// Verify dead-agent expired and runner was released and recorded in history.
	repVal, code := Answer([]string{verbReport, kwHost, "claude"})
	if code != 0 {
		t.Fatalf("report exit = %d, want 0", code)
	}
	rep, ok := repVal.(HostStatusReport)
	if !ok {
		t.Fatalf("report type = %T, want HostStatusReport", repVal)
	}
	detail := rep.Hosts[0]
	if len(detail.Holders) != 0 {
		t.Fatalf("holders after runUnderLease = %+v, want empty", detail.Holders)
	}
	if len(detail.History) < 2 {
		t.Fatalf("history len = %d, want >= 2", len(detail.History))
	}
	last := detail.History[len(detail.History)-1]
	if last.Agent != "runner" || last.ExitCode == nil || *last.ExitCode != 0 {
		t.Fatalf("last history = %+v, want runner exit=0", last)
	}

	// Verify non-zero exit code is preserved and slot still released.
	marker := filepath.Join(t.TempDir(), "ran")
	exitCode = runUnderLease(context.Background(), dir, acquireRequest{
		Host:    "claude",
		Agent:   "failer",
		Purpose: "failing cmd",
		TTL:     20 * time.Second,
		Timeout: 5 * time.Second,
		Poll:    10 * time.Millisecond,
	}, []string{"sh", "-c", "touch " + marker + "; exit 7"}, &stdout, &stderr)
	if exitCode != 7 {
		t.Fatalf("failing runUnderLease exit = %d, want 7", exitCode)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("command did not execute: %v", err)
	}
	repVal, _ = Answer([]string{verbReport, kwHost, "claude"})
	repAfter, ok := repVal.(HostStatusReport)
	if !ok {
		t.Fatalf("report after type = %T, want HostStatusReport", repVal)
	}
	if len(repAfter.Hosts[0].Holders) != 0 {
		t.Fatal("slot leaked after failing command")
	}
}
