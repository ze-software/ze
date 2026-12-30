package coord

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/env"
)

// VALIDATES: le coord claim, check, heartbeat, release, clean, and overlap
// detection prevent concurrent agents from colliding on the same spec or path
// subtree, and detect WORKING vs STOPPED vs STALLED agents cleanly.
// PREVENTS: silent spec/path collisions across sessions and dead/stalled agents
// remaining invisible or permanently holding claims on the board.
func TestCoordBoardClaimCheckReleaseClean(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZE_COORD_STATE_DIR", dir)
	t.Setenv("ZE_JOB_REGISTRY_DIR", t.TempDir())
	t.Setenv("REX_BLOCK", "")
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	// Initial report succeeds with default claude host initialized.
	val, code := Answer([]string{verbReport})
	if code != 0 {
		t.Fatalf("report exit = %d, want 0", code)
	}
	report, ok := val.(BoardReport)
	if !ok {
		t.Fatalf("report type = %T, want BoardReport", val)
	}
	if len(report.Hosts) != 1 || report.Hosts[0].Host != DefaultHost {
		t.Fatalf("hosts = %+v, want default host %q", report.Hosts, DefaultHost)
	}

	// Claim for agent a1.
	_, code = Answer([]string{
		verbClaim, kwAgent, "a1", kwHarness, "codex",
		kwSpec, "plan/features/spec-foo.md", kwPaths, "internal/component/bgp",
		kwNotes, "working",
	})
	if code != 0 {
		t.Fatalf("claim a1 exit = %d, want 0", code)
	}

	// Check overlapping subtree path for a2 fails with exit 1 and health signal.
	chkVal, code := Answer([]string{
		verbCheck, kwAgent, "a2", kwPaths, "internal/component/bgp/session",
	})
	if code != 1 {
		t.Fatalf("check overlapping path exit = %d, want 1", code)
	}
	chk, ok := chkVal.(CheckReport)
	if !ok {
		t.Fatalf("check type = %T, want CheckReport", chkVal)
	}
	if chk.OK || len(chk.Conflicts) != 1 || chk.Conflicts[0].WithAgent != "a1" || chk.Conflicts[0].Health != HealthWorking {
		t.Fatalf("unexpected check report: %+v", chk)
	}

	// Check matching spec basename fails with exit 1.
	_, code = Answer([]string{
		verbCheck, kwAgent, "a2", kwSpec, "spec-foo.md",
	})
	if code != 1 {
		t.Fatalf("check matching spec basename exit = %d, want 1", code)
	}

	// Claim overlapping path for a2 without force fails with exit 2.
	_, code = Answer([]string{
		verbClaim, kwAgent, "a2", kwPaths, "internal/component/bgp",
	})
	if code != 2 {
		t.Fatalf("conflicting claim without force exit = %d, want 2", code)
	}

	// Force allows claim and records pairwise conflict.
	_, code = Answer([]string{
		verbClaim, kwAgent, "a2", kwPaths, "internal/component/bgp", kwForce,
	})
	if code != 0 {
		t.Fatalf("forced claim exit = %d, want 0", code)
	}

	repVal, code := Answer(nil) // bare invocation defaults to report
	if code != 0 {
		t.Fatalf("bare coord exit = %d, want 0", code)
	}
	repCheck, ok := repVal.(BoardReport)
	if !ok {
		t.Fatalf("report type = %T, want BoardReport", repVal)
	}
	if got := len(repCheck.Conflicts); got != 1 {
		t.Fatalf("conflicts = %d, want 1", got)
	}

	// Heartbeat updates notes and LastHeartbeatAt.
	hbVal, code := Answer([]string{verbHeartbeat, kwAgent, "a2", kwNotes, "step 2"})
	if code != 0 {
		t.Fatalf("heartbeat exit = %d, want 0", code)
	}
	hbRes, ok := hbVal.(ClaimResult)
	if !ok {
		t.Fatalf("heartbeat type = %T, want ClaimResult", hbVal)
	}
	if hbRes.Claim.Notes != "step 2" {
		t.Fatalf("heartbeat notes = %q, want step 2", hbRes.Claim.Notes)
	}

	// Release a1 removes conflict.
	_, code = Answer([]string{verbRelease, kwAgent, "a1"})
	if code != 0 {
		t.Fatalf("release a1 exit = %d, want 0", code)
	}
	_, code = Answer([]string{verbCheck, kwAgent, "a3", kwPaths, "internal/component/bgp/x"})
	if code != 1 {
		t.Fatalf("check still held by a2 exit = %d, want 1", code)
	}

	// Age a2's timestamps past stall threshold and verify clean prunes it.
	oldAt := float64(time.Now().Add(-48 * time.Hour).Unix())
	if err := WithState(dir, func(st *State) (bool, error) {
		st.Agents["a2"].UpdatedAt = oldAt
		st.Agents["a2"].LastHeartbeatAt = oldAt
		return true, nil
	}); err != nil {
		t.Fatalf("WithState age: %v", err)
	}
	if err := TouchActivity(dir, ActivityPulse{Agent: "a2", Event: "PreToolUse", At: oldAt}); err != nil {
		t.Fatalf("TouchActivity old: %v", err)
	}
	cleanVal, code := Answer([]string{verbClean, kwStale, "1h"})
	if code != 0 {
		t.Fatalf("clean exit = %d, want 0", code)
	}
	cleanRep, ok := cleanVal.(CleanReport)
	if !ok {
		t.Fatalf("clean type = %T, want CleanReport", cleanVal)
	}
	if len(cleanRep.Pruned) != 1 || cleanRep.Pruned[0] != "a2" {
		t.Fatalf("pruned = %+v, want [a2]", cleanRep.Pruned)
	}

	// Verify state file landed in dir.
	if _, err := os.Stat(filepath.Join(dir, stateFileName)); err != nil {
		t.Fatalf("state.json missing: %v", err)
	}
}

// VALIDATES: EvaluateAgentHealth distinguishes WORKING (hook pulse or remote
// host slot), STOPPED (Stop hook after last claim), STALLED (old silent claim
// with no slot/pulse), and BuildSpecRollups flags specs with no active worker.
func TestEvaluateAgentHealthSignalsAndCleanPreservesActive(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZE_COORD_STATE_DIR", dir)
	t.Setenv("ZE_JOB_REGISTRY_DIR", t.TempDir())
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	now := time.Now()
	oldAt := float64(now.Add(-2 * time.Hour).Unix())
	recentAt := float64(now.Add(-2 * time.Minute).Unix())

	if err := WithState(dir, func(st *State) (bool, error) {
		// 1. Old claim timestamp, but holds active claude slot -> WORKING.
		st.Agents["win1-codex"] = &AgentClaim{
			Agent: "win1-codex", Harness: "codex", Status: "active",
			Spec: "spec-rfc.md:2545", UpdatedAt: oldAt,
		}
		hs := EnsureHost(st, DefaultHost)
		hs.Holders = []Lease{{
			Agent: "win1-codex", Purpose: "rfc2545", GrantedAt: recentAt,
			ExpiresAt: float64(now.Add(10 * time.Minute).Unix()), TTLSeconds: 600,
		}}

		// 2. Old claim timestamp, no slot, but recent hook pulse -> WORKING.
		st.Agents["worker-7"] = &AgentClaim{
			Agent: "worker-7", Harness: "antigravity", SessionID: "sess-worker7", Status: "active",
			Spec: "spec-rfc.md:8955", UpdatedAt: oldAt,
		}

		// 3. Old claim timestamp, Stop hook fired 10m ago, no slot -> STOPPED.
		st.Agents["worker-8"] = &AgentClaim{
			Agent: "worker-8", Harness: "antigravity", Block: "blk-8", Status: "active",
			Spec: "spec-rfc.md:9086", UpdatedAt: oldAt,
		}

		// 4. Old claim timestamp, no pulse, no slot -> STALLED.
		st.Agents["worker-9"] = &AgentClaim{
			Agent: "worker-9", Harness: "antigravity", Status: "active",
			Spec: "spec-other.md:7752", UpdatedAt: oldAt,
		}
		return true, nil
	}); err != nil {
		t.Fatalf("seed state: %v", err)
	}

	if err := TouchActivity(dir, ActivityPulse{
		SessionID: "sess-worker7", Harness: "antigravity", Event: "PreToolUse", Tool: "run_command", At: recentAt,
	}); err != nil {
		t.Fatalf("TouchActivity worker-7: %v", err)
	}
	if err := TouchActivity(dir, ActivityPulse{
		Block: "blk-8", Harness: "antigravity", Event: "Stop", At: float64(now.Add(-10 * time.Minute).Unix()),
	}); err != nil {
		t.Fatalf("TouchActivity worker-8: %v", err)
	}

	repVal, code := Answer([]string{verbReport})
	if code != 0 {
		t.Fatalf("report exit = %d, want 0", code)
	}
	rep, ok := repVal.(BoardReport)
	if !ok {
		t.Fatalf("report type = %T, want BoardReport", repVal)
	}
	byAgent := map[string]AgentStatus{}
	for _, a := range rep.Agents {
		byAgent[a.Agent] = a
	}

	if byAgent["win1-codex"].Health != HealthWorking {
		t.Errorf("win1-codex health = %q, want WORKING", byAgent["win1-codex"].Health)
	}
	if byAgent["worker-7"].Health != HealthWorking {
		t.Errorf("worker-7 health = %q, want WORKING", byAgent["worker-7"].Health)
	}
	if byAgent["worker-8"].Health != HealthStopped {
		t.Errorf("worker-8 health = %q, want STOPPED", byAgent["worker-8"].Health)
	}
	if byAgent["worker-9"].Health != HealthStalled {
		t.Errorf("worker-9 health = %q, want STALLED", byAgent["worker-9"].Health)
	}

	// Spec rollups: spec-rfc.md has 2 working + 1 stalled; spec-other.md has NoActiveWorker=true.
	rollups := map[string]SpecRollup{}
	for _, sr := range rep.SpecRollups {
		rollups[sr.Spec] = sr
	}
	if r := rollups["spec-rfc.md"]; r.Working != 2 || r.Stalled != 1 || r.NoActiveWorker {
		t.Errorf("spec-rfc.md rollup = %+v, want working=2 stalled=1 active=true", r)
	}
	if r := rollups["spec-other.md"]; !r.NoActiveWorker || r.Stalled != 1 {
		t.Errorf("spec-other.md rollup = %+v, want NoActiveWorker=true stalled=1", r)
	}

	// Clean prunes worker-8 (STOPPED >= 5m) and worker-9 (STALLED), but preserves win1-codex & worker-7.
	cleanVal, code := Answer([]string{verbClean})
	if code != 0 {
		t.Fatalf("clean exit = %d, want 0", code)
	}
	cleanRes, ok := cleanVal.(CleanReport)
	if !ok {
		t.Fatalf("clean type = %T, want CleanReport", cleanVal)
	}
	pruned := cleanRes.Pruned
	if len(pruned) != 2 || pruned[0] != "worker-8" || pruned[1] != "worker-9" {
		t.Fatalf("pruned = %+v, want [worker-8 worker-9]", pruned)
	}
}
