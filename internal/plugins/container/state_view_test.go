// Design: docs/architecture/container/runtime.md -- state view and unknown-container refusal tests

package container

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestStateViewNamesTheWaitingImage proves that a container whose image is not
// in the store reports waiting-image with the whole resolved reference in both
// its row and reason.
//
// VALIDATES: spec-container-4-operator-surface T-1 (waiting-image) and AC-2.
// PREVENTS: dropping the reference from waiting-image state or reason.
func TestStateViewNamesTheWaitingImage(t *testing.T) {
	store := &fakeStore{}
	store.setAnswer(Absent{Reference: listedImage, Reason: AbsentNeverFetched})
	sup := newSupervisor(slogutil.DiscardLogger(), &fakeLibrary{events: &eventLog{}}, storeFactoryOf(store), nil)
	t.Cleanup(sup.killRunning)
	if err := sup.install(configOf(instanceConfig{name: "web", image: "redis", enabled: true})); err != nil {
		t.Fatalf("install: %v", err)
	}
	if state, err := sup.start(context.Background(), "web"); err != nil || state != StateWaitingImage {
		t.Fatalf("start answered state=%s err=%v, want %s", state, err, StateWaitingImage)
	}

	facts := stateViewOf(sup)
	if len(facts) != 1 {
		t.Fatalf("stateViewOf returned %d entries, want 1", len(facts))
	}
	if facts[0].State != StateWaitingImage {
		t.Errorf("state = %s, want %s", facts[0].State, StateWaitingImage)
	}
	if !strings.Contains(facts[0].Reason, listedImage) {
		t.Errorf("reason %q does not name waiting image %q", facts[0].Reason, listedImage)
	}
}

// TestStateViewRestartingCarriesCountAndExit proves a restarting container
// reports restart-count, last-exit-status, and a reason carrying the next start
// time on both stateViewOf and show container list.
//
// VALIDATES: spec-container-4-operator-surface T-1 (restarting) and AC-3.
// PREVENTS: omitting restart-count or last-exit-status from list rows.
func TestStateViewRestartingCarriesCountAndExit(t *testing.T) {
	sup := newSupervisor(slogutil.DiscardLogger(), &fakeLibrary{events: &eventLog{}}, storeFactoryOf(&fakeStore{}), nil)
	if err := sup.install(configOf(instanceConfig{name: "api", image: "redis", enabled: true, restart: restartPolicyOnFailure})); err != nil {
		t.Fatalf("install: %v", err)
	}
	exitCode := 137
	nextAt := time.Date(2026, 12, 20, 12, 0, 5, 0, time.UTC)
	sup.mu.Lock()
	sup.states["api"] = StateRestarting
	m := sup.metaLocked("api")
	m.restartCount = 3
	m.lastExitStatus = &exitCode
	m.nextRetryAt = nextAt
	sup.mu.Unlock()

	rows, err := sup.containerRows()
	if err != nil {
		t.Fatalf("containerRows: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("got %d rows, want 1", len(rows))
	}
	row := rows[0]
	if row.State != StateRestarting.String() {
		t.Errorf("state = %q, want %q", row.State, StateRestarting.String())
	}
	if row.RestartCount != 3 {
		t.Errorf("restart-count = %d, want 3", row.RestartCount)
	}
	if row.LastExitStatus == nil || *row.LastExitStatus != exitCode {
		t.Errorf("last-exit-status = %v, want %d", row.LastExitStatus, exitCode)
	}
	if !strings.Contains(row.Reason, nextAt.Format(time.RFC3339)) {
		t.Errorf("reason %q does not contain next start time %s", row.Reason, nextAt.Format(time.RFC3339))
	}
}

// TestStateViewStoppedByPolicy proves a clean exit (status 0) under on-failure
// shows stopped with last-exit-status 0 and raises no doctor finding.
//
// VALIDATES: spec-container-4-operator-surface T-1 (stopped) and AC-3 survivor.
// PREVENTS: reporting exit 0 as a failure finding or dropping pointer zero exit status.
func TestStateViewStoppedByPolicy(t *testing.T) {
	sup := newSupervisor(slogutil.DiscardLogger(), &fakeLibrary{events: &eventLog{}}, storeFactoryOf(&fakeStore{}), nil)
	if err := sup.install(configOf(instanceConfig{name: "job", image: "redis", enabled: true, restart: restartPolicyOnFailure})); err != nil {
		t.Fatalf("install: %v", err)
	}
	zero := 0
	exitAt := time.Date(2026, 12, 20, 12, 5, 0, 0, time.UTC)
	sup.mu.Lock()
	sup.states["job"] = StateStopped
	m := sup.metaLocked("job")
	m.lastExitStatus = &zero
	m.lastExitTime = exitAt
	sup.mu.Unlock()

	rows, err := sup.containerRows()
	if err != nil {
		t.Fatalf("containerRows: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("got %d rows, want 1", len(rows))
	}
	row := rows[0]
	if row.State != StateStopped.String() {
		t.Errorf("state = %q, want %q", row.State, StateStopped.String())
	}
	if row.LastExitStatus == nil || *row.LastExitStatus != 0 {
		t.Errorf("last-exit-status = %v, want 0", row.LastExitStatus)
	}
	if !strings.Contains(row.Reason, "on-failure") {
		t.Errorf("reason %q does not name policy on-failure", row.Reason)
	}

	findings, err := sup.answerDoctorCheck("container-stopped")
	if err != nil {
		t.Fatalf("answerDoctorCheck: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("got %d stopped findings for clean exit 0, want 0: %+v", len(findings), findings)
	}
}

// TestUnknownContainerNameRefused proves `show container list | limit name`
// refuses unknown names with the E-1 message, closest suggestion, why, and
// exact fix `ze show container list`, and rejects duplicate limit name filters.
//
// VALIDATES: spec-container-4-operator-surface Table E-1 (unknown container name).
// PREVENTS: returning an empty list silently for a mistyped container name.
func TestUnknownContainerNameRefused(t *testing.T) {
	sup := newSupervisor(slogutil.DiscardLogger(), &fakeLibrary{events: &eventLog{}}, storeFactoryOf(&fakeStore{}), nil)
	if err := sup.install(configOf(instanceConfig{name: "redis", image: "redis", enabled: false})); err != nil {
		t.Fatalf("install: %v", err)
	}
	status, _, err := handleCommandWithPipe(context.Background(), sup, cmdShowList, nil, []sdk.PipeOperation{
		{Name: pipeOpLimit, Args: []string{leafName, "redsi"}},
	})
	if status != rpc.StatusError {
		t.Fatalf("status = %q, want %q", status, rpc.StatusError)
	}
	opErr, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("err = %T (%v), want *opererr.Error", err, err)
	}
	if !strings.Contains(opErr.Problem(), "no container named redsi is configured") {
		t.Errorf("problem = %q, missing unknown name text", opErr.Problem())
	}
	if !strings.Contains(opErr.Problem(), "redis") {
		t.Errorf("problem = %q, missing closest configured name redis", opErr.Problem())
	}
	if opErr.Why() != "the command acts on configured containers only" {
		t.Errorf("why = %q", opErr.Why())
	}
	if opErr.Fix() != fixShowList {
		t.Errorf("fix = %q, want %q", opErr.Fix(), fixShowList)
	}

	// Multiple | limit name filters must also be refused.
	status, _, err = handleCommandWithPipe(context.Background(), sup, cmdShowList, nil, []sdk.PipeOperation{
		{Name: pipeOpLimit, Args: []string{leafName, "redis"}},
		{Name: pipeOpLimit, Args: []string{leafName, "other"}},
	})
	if status != rpc.StatusError || err == nil {
		t.Fatalf("expected error for duplicate limit name, got status=%s err=%v", status, err)
	}
}
