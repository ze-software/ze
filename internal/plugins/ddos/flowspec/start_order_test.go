// Design: docs/guide/ddos-mitigation.md -- the live-announcement record, withdrawn at start
// Related: register.go (runEngine OnConfigure, OnAllPluginsReady), exit_test.go (the engine-pair harness)

package flowspec

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/ddosevent"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestDetectionDuringTheHandshakeIsNotActedOn proves that a detection the bus
// delivers between configure and started reaches no responder: it sends no
// route command and no state call, and the start-time read of the record is
// the plugin's first state call. Once started, a detection is acted on.
//
// VALIDATES: the start-time withdrawal (withdrawRecordedAnnouncement, from
// OnAllPluginsReady) runs before any responder can announce. The daemon refuses a
// plugin's state calls until its handshake ends, so an announcement inside
// the handshake reads its record as unreadable and goes ahead: the update is
// then either refused, and the mitigation lost, or accepted with its record
// write refused, and OnAllPluginsReady then withdraws the previous run's record, which
// takes the live rule away when it names the same rule while show ddos flowspec
// still reports it.
// METHOD: runEngine over a real sdk.Plugin pair. The test drives the startup
// itself, emits one critical remote AttackDetected after the configure answer
// (the blackhole fallback announces it at once on a subscribed responder), and
// reads the engine stub's record before and after the rest of the startup.
// PREVENTS: a responder subscribed at configure, a startup stage before
// OnAllPluginsReady.
//
// MUTATION: with subscribe(bus, resp) moved back into the startup OnConfigure,
// the route commands inside the handshake hold one "/flow add ".
func TestDetectionDuringTheHandshakeIsNotActedOn(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	e, bus := launchEngineStub(ctx, t, newStubStore(nil), "")
	e.configure(ctx)

	if _, err := ddosevent.Detected.Emit(bus, &ddosevent.AttackDetected{
		Interface: "xe0",
		Target:    ddosevent.VectorTuple{DstPrefix: netip.MustParsePrefix(exitTestVictim), Proto: 17},
		Family:    ddosevent.FamilyUDPFlood,
		Severity:  ddosevent.SeverityCritical,
		Direction: ddosevent.DirectionRemote,
	}); err != nil {
		t.Fatalf("emit attack-detected: %v", err)
	}
	if cmds := e.routeCommands(); len(cmds) != 0 {
		t.Fatalf("route commands for a detection inside the handshake = %v, want none", cmds)
	}
	if calls := e.stateCalls(); len(calls) != 0 {
		t.Fatalf("state calls for a detection inside the handshake = %v, want none", calls)
	}

	e.finishStartup(ctx)

	calls := e.stateCalls()
	if len(calls) == 0 {
		t.Fatalf("the plugin made no state call at start, want the read of %s", announcementRecordKey)
	}
	if calls[0].method != rpc.MethodStateGet || calls[0].key != announcementRecordKey {
		t.Fatalf("first state call = %s %s, want %s %s: the start-time read comes first (state calls: %v)",
			calls[0].method, calls[0].key, rpc.MethodStateGet, announcementRecordKey, calls)
	}
	if cmds := e.routeCommands(); len(cmds) != 0 {
		t.Fatalf("route commands after the startup = %v, want none: the handshake detection was not seen", cmds)
	}

	// The survivor: a started plugin is subscribed, so the same detection now
	// announces.
	announceVictim(t, e, bus)
}

// TestRestartWaitsForAdmissionBeforeRecoveryAndDetection exercises the gap
// between runtime-ready and post-startup on a replacement connection.
//
// VALIDATES: a reload in the gap leaves the responder idle. Post-startup
// withdraws the orphan once before the next detection can announce.
// METHOD: drive real SDK callbacks over a pipe with a seeded record.
// PREVENTS: an early withdrawal refused by the daemon, or a config apply
// subscribing the replacement before it can recover the recorded rule.
func TestRestartWaitsForAdmissionBeforeRecoveryAndDetection(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	e := launchForkedEngine(ctx, t)
	record, err := encodeAnnouncementRecord(orphanTestMatch())
	if err != nil {
		t.Fatalf("encode the record: %v", err)
	}
	e.store.apply(rpc.MethodStatePut, announcementRecordKey, record)
	e.configure(ctx)
	e.waitRequest(ctx, "ze-plugin-engine:declare-capabilities")
	e.callback(ctx, "ze-plugin-callback:share-registry", rpc.ShareRegistryInput{})
	e.waitRequest(ctx, "ze-plugin-engine:ready")
	e.callback(ctx, rpc.MethodRuntimeReady, struct{}{})

	section := `{"ddos":{"flowspec":{"response-level":"enforce","action":"discard","blackhole-fallback":"true","hold-down":"600"}}}`
	status, reason := e.configStatus(ctx, "ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{
		Sections: []rpc.ConfigSection{{Root: configRoot, Data: section}},
	})
	if status != rpc.StatusOK {
		t.Fatalf("verify before admission: %s (%s)", status, reason)
	}
	status, reason = e.configStatus(ctx, "ze-plugin-callback:config-apply", rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRoot}},
	})
	if status != rpc.StatusOK {
		t.Fatalf("apply before admission: %s (%s)", status, reason)
	}

	detect := func() {
		e.deliverEvent(ctx, ddosevent.Namespace, ddosevent.Detected.EventType(), &ddosevent.AttackDetected{
			Interface: "xe0",
			Target:    ddosevent.VectorTuple{DstPrefix: netip.MustParsePrefix(exitTestVictim), Proto: 17},
			Family:    ddosevent.FamilyUDPFlood,
			Severity:  ddosevent.SeverityCritical,
			Direction: ddosevent.DirectionRemote,
		})
	}
	detect()
	if cmds := e.routeCommands(); len(cmds) != 0 {
		t.Fatalf("route commands before admission = %v, want none", cmds)
	}
	if calls := e.stateCalls(); len(calls) != 0 {
		t.Fatalf("state calls before admission = %v, want none", calls)
	}
	e.callback(ctx, "ze-plugin-callback:post-startup", struct{}{})
	cmds := e.routeCommands()
	if len(cmds) != 1 {
		t.Fatalf("post-startup commands = %v, want exactly one", cmds)
	}
	if countCommands(cmds, "/flow del ") != 1 {
		t.Fatalf("post-startup commands = %v, want only the orphan withdrawal", cmds)
	}
	if e.store.holdsAnnouncementRecord() {
		t.Fatal("successful recovery left the orphan recorded")
	}
	detect()
	e.callback(ctx, "ze-plugin-callback:post-startup", struct{}{})
	cmds = e.routeCommands()
	if len(cmds) != 2 {
		t.Fatalf("commands after fresh detection and repeated post-startup = %v, want exactly two", cmds)
	}
	if countCommands(cmds[1:], "/flow add ") != 1 {
		t.Fatalf("commands after fresh detection and repeated post-startup = %v, want withdrawal then announcement", cmds)
	}
	if !e.store.holdsAnnouncementRecord() {
		t.Fatal("fresh announcement lost its record")
	}
	e.bye(ctx)
	e.waitExit(ctx)
}
