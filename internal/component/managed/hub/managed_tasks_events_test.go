// VALIDATES: a configuration write or a device's answer to one closes only tasks that
// wait for a configuration version, and the text a device puts in a task is bounded.
// PREVENTS: a configuration push ending a running diagnostic, and one device filling
// the memory of the hub with its refusals.

package hub

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/fleet"
)

func TestConfigurationEventsLeaveCommandsRunning(t *testing.T) {
	const device = "edge-01"
	const hubVersion = "v2"
	served := func(string) (string, bool, error) { return hubVersion, true, nil }

	write := func(ev PushWriteEvent) func(*testing.T, *ManagedTaskStore, time.Time) {
		return func(t *testing.T, s *ManagedTaskStore, now time.Time) {
			t.Helper()
			ev.Device = device
			ev.WriteAt = now
			require.NoError(t, s.ApplyPushWrite(ev, PushDeviceFact{}, served))
		}
	}
	answer := func(ev PushAnswerEvent) func(*testing.T, *ManagedTaskStore, time.Time) {
		return func(t *testing.T, s *ManagedTaskStore, now time.Time) {
			t.Helper()
			ev.Device = device
			ev.At = now
			require.NoError(t, s.ApplyPushAnswer(ev, served))
		}
	}
	events := map[string]func(*testing.T, *ManagedTaskStore, time.Time){
		"write while connected":  write(PushWriteEvent{Version: hubVersion, VersionKnown: true, Connected: true}),
		"write while away":       write(PushWriteEvent{Version: hubVersion, VersionKnown: true}),
		"awaiting a rollout":     write(PushWriteEvent{NoVersionKind: NoVersionAwaitingRollout, Connected: true}),
		"template not rendered":  write(PushWriteEvent{NoVersionKind: NoVersionTemplateNotRendered, Connected: true}),
		"nothing assigned":       write(PushWriteEvent{NoVersionKind: NoVersionNothingAssigned, Connected: true}),
		"ack of the hub version": answer(PushAnswerEvent{OK: true, Version: hubVersion}),
		"already current":        answer(PushAnswerEvent{IsCurrent: true, Version: hubVersion}),
		"fetch error":            answer(PushAnswerEvent{IsFetchErr: true, Reason: "config-fetch: read failed"}),
		"uncompared refusal":     answer(PushAnswerEvent{Uncompared: true, Reason: "could not compare"}),
		"divergence decision": func(t *testing.T, s *ManagedTaskStore, _ time.Time) {
			t.Helper()
			_, err := s.StartDivergenceDecisionTask(DivergenceDecisionSpec{
				Device: device, Actor: "bob", Action: DivergenceActionRevert, WantedVersion: hubVersion, Connected: true,
			})
			require.NoError(t, err)
		},
	}
	for name, apply := range events {
		for _, kind := range []string{TaskKindDiagnosticRun, TaskKindRelayedCommand} {
			t.Run(name+"/"+kind, func(t *testing.T) {
				s, clk := newMemoryTaskStoreForTest(t, 200)
				running, err := s.StartOperatorTask(FleetTaskStartSpec{
					Kind:    kind,
					Actor:   "alice",
					Targets: []FleetTaskTargetInput{{Device: device, State: TaskTargetRunning}},
				})
				require.NoError(t, err)
				apply(t, s, clk.Now())
				got, err := s.GetTask(running.ID)
				require.NoError(t, err)
				require.Equal(t, TaskTargetRunning, got.Targets[0].State)
				require.Empty(t, got.Targets[0].Reason)
			})
		}
	}
}

// A decision for a device that left the hub can never be answered, so it ends as the
// pushes of that device do. A command that runs on it ends by itself.
func TestDeviceRemovalEndsEveryTaskThatWaitsForAVersion(t *testing.T) {
	s, clk := newMemoryTaskStoreForTest(t, 200)
	decision, err := s.StartDivergenceDecisionTask(DivergenceDecisionSpec{
		Device: "edge-01", Actor: "bob", Action: DivergenceActionRevert, WantedVersion: "v2",
	})
	require.NoError(t, err)
	running, err := s.StartOperatorTask(FleetTaskStartSpec{
		Kind:    TaskKindDiagnosticRun,
		Actor:   "alice",
		Targets: []FleetTaskTargetInput{{Device: "edge-01", State: TaskTargetRunning}},
	})
	require.NoError(t, err)

	s.ApplyPushReloadRemoved(map[string]bool{"edge-02": true}, clk.Now())

	got, err := s.GetTask(decision.ID)
	require.NoError(t, err)
	require.Equal(t, TaskTargetSkipped, got.Targets[0].State)
	got, err = s.GetTask(running.ID)
	require.NoError(t, err)
	require.Equal(t, TaskTargetRunning, got.Targets[0].State)
}

func requireBoundedTaskReason(t *testing.T, reason, prefix string) {
	t.Helper()
	require.True(t, strings.HasPrefix(reason, prefix), "the reason keeps its beginning")
	require.LessOrEqual(t, len(reason), FleetTaskReasonJSONMax)
	require.True(t, utf8.ValidString(reason))
}

// A device that is not ours, or is compromised, sends what it wants in its ack.
func TestDeviceRefusalTextIsBounded(t *testing.T) {
	srv, addr := startTestManagedServer(t)
	mc := dialTestClient(t, addr, testClientName, testClientSecret)
	_ = fetch(t, mc, "")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	version := fleet.VersionHash([]byte(testClientConfig))
	require.NoError(t, srv.tasks.ApplyPushWrite(PushWriteEvent{
		Device: testClientName, Version: version, VersionKnown: true, Connected: true,
		WriteAt: time.Now().Add(-time.Second),
	}, PushDeviceFact{}, nil))

	// Every second byte starts no rune, so a cut by bytes alone would break one.
	refusal := "x" + strings.Repeat("é", 300_000)
	_, err := mc.CallRPC(ctx, fleet.VerbConfigAck, fleet.ConfigAck{Version: version, Error: refusal})
	require.NoError(t, err)
	require.NoError(t, srv.FlushPushTasks(ctx))

	_, target := findOnlyPushTarget(t, srv.tasks, testClientName)
	require.Equal(t, TaskTargetFailed, target.State)
	requireBoundedTaskReason(t, target.Reason, "xé")
	fact := srv.readDevicePushFact(testClientName)
	require.NotNil(t, fact.LastAnswer)
	requireBoundedTaskReason(t, fact.LastAnswer.reason, "xé")

	// An identifier is refused and not cut: a cut one would name another version.
	tooLong := strings.Repeat("a", 65)
	_, err = mc.CallRPC(ctx, fleet.VerbConfigAck, fleet.ConfigAck{Version: tooLong, OK: true})
	require.ErrorContains(t, err, "longer than 64 bytes")
	_, err = mc.CallRPC(ctx, fleet.VerbConfigFetch, fleet.ConfigFetchRequest{Version: tooLong})
	require.ErrorContains(t, err, "longer than 64 bytes")
	require.Equal(t, version, fetch(t, mc, "").Version, "the session goes on")
}

// A relayed command and a notice that was refused carry text of the device too.
func TestEveryTaskReasonIsBounded(t *testing.T) {
	long := "x" + strings.Repeat("é", 300_000)
	s, clk := newMemoryTaskStoreForTest(t, 200)
	relayed, err := s.StartOperatorTask(FleetTaskStartSpec{
		Kind:    TaskKindRelayedCommand,
		Actor:   "alice",
		Targets: []FleetTaskTargetInput{{Device: "edge-01", State: TaskTargetRunning}},
	})
	require.NoError(t, err)
	require.NoError(t, s.UpdateTarget(relayed.ID, "edge-01", FleetTaskTargetUpdate{State: TaskTargetFailed, Reason: long}))
	got, err := s.GetTask(relayed.ID)
	require.NoError(t, err)
	requireBoundedTaskReason(t, got.Targets[0].Reason, "xé")

	require.NoError(t, s.ApplyPushWrite(PushWriteEvent{
		Device: "edge-02", Version: "v1", VersionKnown: true, Connected: true, WriteAt: clk.Now(),
	}, PushDeviceFact{}, nil))
	require.NoError(t, s.ApplyPushNoticeOutcome(PushNoticeOutcomeEvent{Device: "edge-02", TakenAt: clk.Now(), SendErr: long}))
	_, target := findOnlyPushTarget(t, s, "edge-02")
	require.Equal(t, TaskTargetFailed, target.State)
	requireBoundedTaskReason(t, target.Reason, "xé")
}
