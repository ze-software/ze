// Design: docs/architecture/address-group-owner.md -- unit tests for refresh schedule, retry backoff, and interval precedence

package addressgroup

import (
	"testing"
	"time"
)

// TestFetchFailureArmsRetry verifies that a failed URL fetch arms a retry at
// retry-interval and that subsequent failures escalate while a success resets
// the failure counter back to the refresh interval.
//
// VALIDATES: AC-3 and AC-6 failure retry scheduling and reset on recovery.
// PREVENTS: waiting a full refresh-interval after a transient outage or
// staying stuck at backed-off delays after recovery.
func TestFetchFailureArmsRetry(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	sched := newSchedule(func() float64 { return 0 }) // zero jitter for exact check

	retry := 30 * time.Second
	refresh := 600 * time.Second

	due1 := sched.armURLFailure("drop", retry, refresh, now)
	if due1.Sub(now) != 30*time.Second {
		t.Fatalf("first retry delay = %v, want 30s", due1.Sub(now))
	}
	due2 := sched.armURLFailure("drop", retry, refresh, now)
	if due2.Sub(now) != 60*time.Second {
		t.Fatalf("second retry delay = %v, want 60s", due2.Sub(now))
	}

	// Recovery resets failure count and arms refresh interval.
	okDue := sched.armURLSuccess("drop", refresh, now)
	if okDue.Sub(now) != refresh {
		t.Fatalf("success delay = %v, want %v", okDue.Sub(now), refresh)
	}

	// Next failure starts back at base retry interval.
	dueAfterOK := sched.armURLFailure("drop", retry, refresh, now)
	if dueAfterOK.Sub(now) != retry {
		t.Fatalf("retry after recovery = %v, want %v", dueAfterOK.Sub(now), retry)
	}
}

// TestRetryBackoffJitterCapped proves consecutive failures double with +-20%
// jitter and never exceed refresh-interval even with maximum positive jitter.
//
// VALIDATES: AC-6 exponential backoff, +-20% jitter bounds, and refresh cap.
// PREVENTS: retry storms or delays growing beyond refresh-interval.
func TestRetryBackoffJitterCapped(t *testing.T) {
	retry := 60 * time.Second
	refresh := 300 * time.Second

	// Base sequence: 60s, 120s, 240s, 300s (capped), 300s (capped).
	wantBases := []time.Duration{
		60 * time.Second,
		120 * time.Second,
		240 * time.Second,
		300 * time.Second,
		300 * time.Second,
	}
	for i, base := range wantBases {
		failures := i + 1
		lo := computeRetryDelay(retry, refresh, failures, -1.0)
		mid := computeRetryDelay(retry, refresh, failures, 0.0)
		hi := computeRetryDelay(retry, refresh, failures, +1.0)

		if mid != base {
			t.Errorf("failures=%d mid=%v, want %v", failures, mid, base)
		}
		wantLo := time.Duration(float64(base) * 0.80)
		if lo != wantLo {
			t.Errorf("failures=%d lo=%v, want %v", failures, lo, wantLo)
		}
		wantHi := min(time.Duration(float64(base)*1.20), refresh)
		if hi != wantHi {
			t.Errorf("failures=%d hi=%v, want %v", failures, hi, wantHi)
		}
		if hi > refresh {
			t.Errorf("failures=%d hi=%v exceeded refresh cap %v", failures, hi, refresh)
		}
	}
}

// TestIntervalPrecedence verifies group override > system address-group default
// > built-in defaults (3600s refresh, 60s retry).
//
// VALIDATES: AC-9 interval precedence rules.
// PREVENTS: system defaults overriding per-group settings or zero values
// breaking default inheritance.
func TestIntervalPrecedence(t *testing.T) {
	// Built-in defaults when neither system nor group specifies intervals.
	baseCfg := defaultOwnerConfig()
	gDefault := groupConfig{Name: "a"}
	if got := baseCfg.effectiveRefresh(gDefault); got != 3600*time.Second {
		t.Errorf("built-in refresh = %v, want 3600s", got)
	}
	if got := baseCfg.effectiveRetry(gDefault); got != 60*time.Second {
		t.Errorf("built-in retry = %v, want 60s", got)
	}

	// System defaults override built-in defaults.
	sysCfg := ownerConfig{systemRefresh: 1800, systemRetry: 45}
	if got := sysCfg.effectiveRefresh(gDefault); got != 1800*time.Second {
		t.Errorf("system refresh = %v, want 1800s", got)
	}
	if got := sysCfg.effectiveRetry(gDefault); got != 45*time.Second {
		t.Errorf("system retry = %v, want 45s", got)
	}

	// Per-group values override system defaults.
	gCustom := groupConfig{Name: "b", RefreshInterval: 120, RetryInterval: 15}
	if got := sysCfg.effectiveRefresh(gCustom); got != 120*time.Second {
		t.Errorf("group refresh = %v, want 120s", got)
	}
	if got := sysCfg.effectiveRetry(gCustom); got != 15*time.Second {
		t.Errorf("group retry = %v, want 15s", got)
	}
}
