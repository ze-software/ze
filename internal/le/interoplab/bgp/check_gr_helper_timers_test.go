// Design: docs/architecture/testing/interop.md -- unit tests for the helper scenarios and the hard clear of FRR.
// Related: check_gr_helper_timers_predicate.go -- the predicates these tests feed good and bad observations.
// Related: check_gr_notification_frr.go -- the predicates of the hard clear.
// Related: prepare_gr_helper_timers.go -- the preparation verified here.
// Related: speaker_gr_helper.go -- the second source verified here.
package bgp

import (
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	grHelperTestPeer   = "172.30.0.3"
	grHelperTestSource = "172.30.0.10"
)

func grHelperTestAnnounce(prefix netip.Prefix, path string) string {
	return "announce " + prefix.String() + " " + path + "\n"
}

func grHelperTestWithdraw(prefix netip.Prefix) string {
	return "withdraw " + prefix.String() + "\n"
}

// grHelperTestRow is one received row of Ze. marks is what a stale one has more.
func grHelperTestRow(prefix netip.Prefix, peer, marks string) string {
	return `{"prefix":"` + prefix.String() + `","family":"ipv4/unicast","attributes":{"peer":"` + peer + `","direction":"received"` + marks + `}}`
}

func grHelperTestReceived(rows ...string) string {
	return zePipedRowsDocument(zeRIBRowsKey, zePipeReceived, "["+strings.Join(rows, ",")+"]")
}

// TestGRHelperClientRecord judges the record of a client of Ze.
// VALIDATES: a record passes when the client is left with the wanted routes and paths,
// and read the wanted withdrawals alone.
// PREVENTS: a green run where a client lost the shared prefix for a moment, still has the
// route of the source that withdrew it, or never got a route.
func TestGRHelperClientRecord(t *testing.T) {
	own := []grHelperRoute{{grHelperKept, grHelperPath}, {grHelperShared, grHelperPath}}
	dropped := []netip.Prefix{grHelperDropped}
	start := "established\n" + grHelperTestAnnounce(grHelperKept, grHelperPath) + grHelperTestAnnounce(grHelperShared, grHelperPath) + "end-of-rib\n"
	moved := start + grHelperTestAnnounce(grHelperShared, grHelperSourcePath)
	back := moved + grHelperTestAnnounce(grHelperShared, grHelperPath)
	extra := start + grHelperTestAnnounce(grHelperDropped, grHelperPath)

	for name, err := range map[string]error{
		"the first table":             requireGRHelperClient(start, own, nil),
		"the better route":            requireGRHelperClient(moved, []grHelperRoute{own[0], {grHelperShared, grHelperSourcePath}}, nil),
		"the retained route is back":  requireGRHelperClient(back, own, nil),
		"after the End-of-RIB":        requireGRHelperClient(extra+grHelperTestWithdraw(grHelperDropped), own, dropped),
		"a client left with no route": requireGRHelperClient("established\n", nil, nil),
	} {
		if err != nil {
			t.Errorf("%s refused: %v", name, err)
		}
	}
	requireGRMarkerRefusals(t, []grMarkerTestRefusal{
		{"withdrawn and back", requireGRHelperClient(moved+grHelperTestWithdraw(grHelperShared)+grHelperTestAnnounce(grHelperShared, grHelperPath), own, nil), "withdrawal of 10.88.3.0/24, which it must keep"},
		{"still on the withdrawn route", requireGRHelperClient(moved, own, nil), `10.88.3.0/24 with AS_PATH "65004", want "65002 65002"`},
		{"a missing route", requireGRHelperClient("established\n"+grHelperTestAnnounce(grHelperKept, grHelperPath), own, nil), "holds no route for 10.88.3.0/24"},
		{"a route too many", requireGRHelperClient(extra, own, nil), "holds 3 routes, want 2"},
		{"the dropped prefix still held", requireGRHelperClient(extra, own, dropped), "1 of 1 prefixes are missing"},
		{"withdrawn twice", requireGRHelperClient(extra+grHelperTestWithdraw(grHelperDropped)+grHelperTestWithdraw(grHelperDropped), own, dropped), "a second withdrawal of 10.88.2.0/24"},
		{"no session", requireGRHelperClient("", own, nil), "no session"},
	})
}

// TestGRHelperSessionRows judges Ze's row of the restarting neighbor.
// VALIDATES: each phase passes only with its session count, Restart Time and End-of-RIB
// count, and with no NOTIFICATION. A return after the Restart Time is refused.
// PREVENTS: a run that says something of a neighbor which did not wait, which sent a
// NOTIFICATION, or whose Restart Time was over before it came back.
func TestGRHelperSessionRows(t *testing.T) {
	want := grHelperUp{established: 2, restartTime: grHelperAfterRestartTime, endOfRIB: 1}
	good := grRetentionPeerDetail{state: peerStateEstablished, established: 2, dropped: 1, eorReceived: 1, hasGR: true, grRestartTime: grHelperAfterRestartTime}
	if err := requireGRHelperUp(&good, want); err != nil {
		t.Errorf("the returned neighbor refused: %v", err)
	}
	lost := grRetentionPeerDetail{state: "connect", established: 2, dropped: 2}
	if err := requireGRHelperLost(&lost, 2); err != nil {
		t.Errorf("the lost neighbor refused: %v", err)
	}
	limit := time.Duration(grHelperRestartTime) * time.Second
	if err := requireGRHelperReturned(limit - time.Second); err != nil {
		t.Errorf("a return in time refused: %v", err)
	}

	up := func(change func(*grRetentionPeerDetail)) error {
		detail := good
		change(&detail)
		return requireGRHelperUp(&detail, want)
	}
	requireGRMarkerRefusals(t, []grMarkerTestRefusal{
		{"no session", up(func(d *grRetentionPeerDetail) { d.state = "connect" }), `"connect", want established`},
		{"the first session", up(func(d *grRetentionPeerDetail) { d.established = 1 }), "connections-established = 1, want 2"},
		{"lost once more", up(func(d *grRetentionPeerDetail) { d.dropped = 2 }), "connections-dropped = 2, want 1"},
		{"no graceful restart", up(func(d *grRetentionPeerDetail) { d.hasGR = false }), "negotiated no graceful restart"},
		{"the first configuration", up(func(d *grRetentionPeerDetail) { d.grRestartTime = grHelperRestartTime }), "restart-time = 120, want 10"},
		{"an early End-of-RIB", up(func(d *grRetentionPeerDetail) { d.eorReceived = 2 }), "eor-received = 2, want 1"},
		{"a NOTIFICATION", up(func(d *grRetentionPeerDetail) { d.notificationsSent = 1 }), "sent 1 NOTIFICATION"},
		{"not lost", requireGRHelperLost(&good, 1), "still established"},
		{"lost once", requireGRHelperLost(&lost, 1), "connections-dropped = 2, want 1"},
		{"lost by a NOTIFICATION", requireGRHelperLost(&grRetentionPeerDetail{state: "idle", dropped: 1, notificationsReceived: 1}, 1), "received 1 NOTIFICATION"},
		{"back too late", requireGRHelperReturned(limit), "nothing is proven"},
	})
}

// TestGRHelperLongLivedRoutes judges the received routes of Ze in the long-lived period.
// VALIDATES: the routes pass at stale level 2, and their absence passes beside the route
// of another neighbor.
// PREVENTS: a conventional stale route that passes as a long-lived one, and an empty or
// foreign answer that passes as an absence.
func TestGRHelperLongLivedRoutes(t *testing.T) {
	const longLived = `,"stale":true,"stale-level":2`
	prefixes := grHelperTexts([]netip.Prefix{grHelperKept, grHelperShared})
	witness := grHelperTestRow(grHelperFence, grHelperTestSource, "")
	kept, shared := grHelperTestRow(grHelperKept, grHelperTestPeer, longLived), grHelperTestRow(grHelperShared, grHelperTestPeer, longLived)
	both := grHelperTestReceived(kept, shared, witness)
	if err := requireGRHelperLongLived(both, grHelperTestPeer, prefixes); err != nil {
		t.Errorf("the long-lived routes refused: %v", err)
	}
	gone := func(output string) error {
		return requireGRHelperGone(output, grHelperTestPeer, grHelperTestSource, grHelperFence.String())
	}
	if err := gone(grHelperTestReceived(witness)); err != nil {
		t.Errorf("the end of the routes refused: %v", err)
	}
	level := func(marks string) error {
		return requireGRHelperLongLived(grHelperTestReceived(kept, grHelperTestRow(grHelperShared, grHelperTestPeer, marks)), grHelperTestPeer, prefixes)
	}
	requireGRMarkerRefusals(t, []grMarkerTestRefusal{
		{"conventional stale", level(`,"stale":true,"stale-level":1`), "at stale-level 1, want 2"},
		{"fresh", level(""), "with no stale-level, want 2"},
		{"one route gone", requireGRHelperLongLived(grHelperTestReceived(kept), grHelperTestPeer, prefixes), "no longer holds 10.88.3.0/24"},
		{"a route too many", requireGRHelperLongLived(both, grHelperTestPeer, prefixes[:1]), "holds 2 routes from 172.30.0.3, want 1"},
		{"still held", gone(both), "still holds 2 routes"},
		{"an empty table", gone(grHelperTestReceived()), "proves no absence"},
		{"no answer", gone(""), ""},
	})
}

// TestGRHelperLimit judges when the long-lived period ended.
// VALIDATES: an end 30 seconds after the loss passes: 10 of Restart Time and 20 of
// max-stale-time. So does one that Ze had to repeat for half a minute.
// PREVENTS: a green run where the routes went with the Restart Time, or stayed for the
// time that the neighbor asked for.
func TestGRHelperLimit(t *testing.T) {
	lost := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	at := func(held, gone int) error {
		return requireGRHelperLimit(&grHelperExpiry{
			lost: lost, down: lost.Add(time.Second),
			held: lost.Add(time.Duration(held) * time.Second), gone: lost.Add(time.Duration(gone) * time.Second),
		})
	}
	if err := at(30, 31); err != nil {
		t.Errorf("an end at the limit refused: %v", err)
	}
	if err := at(61, 62); err != nil {
		t.Errorf("a removal that ze repeated for 31 seconds refused: %v", err)
	}
	if latest := time.Duration(grHelperAfterRestartTime)*time.Second + time.Duration(grHelperStaleLimit)*time.Second + grHelperLimitMargin; latest >= grHelperTimeout {
		t.Errorf("the latest end is %s after the loss, want less than the %s of waitLimit", latest, grHelperTimeout)
	}
	requireGRMarkerRefusals(t, []grMarkerTestRefusal{
		{"at the end of the restart time", at(10, 11), "gone 11s after the loss, want at least 30s"},
		{"long after the limit", at(80, 81), "1m19s after the loss, want at most 1m15s"},
	})
}

// TestGRHelperLoweredLog reads the line of bgp-gr that names the limit.
// VALIDATES: a line for each loss with the neighbor, the family and both times passes, with
// its values quoted or not.
// PREVENTS: a line about another neighbor or another time that passes as this one, and the
// line of the first loss that passes for the second.
func TestGRHelperLoweredLog(t *testing.T) {
	const line = `time=2026-12-30T09:00:00Z level=INFO msg="long-lived stale time of the peer lowered to max-stale-time" subsystem=bgp.gr network-instance="" peer=172.30.0.3 name=restarter group="" family=ipv4/unicast received-seconds=3600 limit-seconds=20`
	both := "start\n" + line + "\nbetween\n" + line + "\nend"
	for _, good := range []string{both, strings.ReplaceAll(both, "family=ipv4/unicast", `family="ipv4/unicast"`)} {
		if err := requireGRHelperLoweredLog(good, grHelperTestPeer); err != nil {
			t.Errorf("the lines refused: %v", err)
		}
	}
	otherLimit := strings.Replace(line, "limit-seconds=20", "limit-seconds=200", 1)
	requireGRMarkerRefusals(t, []grMarkerTestRefusal{
		{"no line", requireGRHelperLoweredLog("level=INFO msg=started\n", grHelperTestPeer), "did not log"},
		{"the first loss alone", requireGRHelperLoweredLog(line, grHelperTestPeer), "ze logged 1 lines with the fields"},
		{"another neighbor", requireGRHelperLoweredLog(both, "172.30.0.30"), "ze logged 0 lines with the fields"},
		{"another limit", requireGRHelperLoweredLog(otherLimit+"\n"+otherLimit, grHelperTestPeer), "ze logged 0 lines with the fields"},
		{"another limit at the second loss", requireGRHelperLoweredLog(line+"\n"+otherLimit, grHelperTestPeer), "ze logged 1 lines with the fields"},
	})
}

// TestGRNotificationPredicates judges the observations around the hard clear of FRR.
// VALIDATES: the clear passes with a received NOTIFICATION 6/4, no retention, and the
// withdrawal of FRR's route at the observer.
// PREVENTS: a session that ended in another way, a bound that the Restart Time of FRR
// explains too, and an observer that never held the route.
func TestGRNotificationPredicates(t *testing.T) {
	ready := grRetentionPeerDetail{state: peerStateEstablished, hasGR: true, grRestartTime: 120}
	cleared := grRetentionPeerDetail{state: "idle", dropped: 1, hasLastNotification: true, lastNotifDirection: "received", lastNotifCode: 6, lastNotifSubcode: 4}
	announced := "established\n" + grHelperTestAnnounce(grHelperKept, "65001 65004") + grHelperTestAnnounce(grNotificationRoute, grNotificationPath)
	for name, err := range map[string]error{
		"the session before":    requireGRNotificationReady(&ready),
		"the cleared session":   requireGRNotificationReceived(&cleared, 1),
		"no retention":          requireGRNotificationNoRetention(grRetentionRIBStatus{}),
		"the route before":      requireGRNotificationObserver(announced, false),
		"the withdrawn route":   requireGRNotificationObserver(announced+grHelperTestWithdraw(grNotificationRoute), true),
		"another one withdrawn": requireGRNotificationObserver(announced+grHelperTestWithdraw(grHelperKept), false),
	} {
		if err != nil {
			t.Errorf("%s refused: %v", name, err)
		}
	}

	was := func(change func(*grRetentionPeerDetail)) error {
		detail := cleared
		change(&detail)
		return requireGRNotificationReceived(&detail, 1)
	}
	restart := uint16(120)
	requireGRMarkerRefusals(t, []grMarkerTestRefusal{
		{"not up", requireGRNotificationReady(&cleared), `"idle", want established`},
		{"no graceful restart", requireGRNotificationReady(&grRetentionPeerDetail{state: peerStateEstablished}), "nothing to retain"},
		{"a short restart time", requireGRNotificationReady(&grRetentionPeerDetail{state: peerStateEstablished, hasGR: true, grRestartTime: 79}), "want at least 1m20s"},
		{"still up", was(func(d *grRetentionPeerDetail) { d.state = peerStateEstablished }), "still established"},
		{"not dropped", was(func(d *grRetentionPeerDetail) { d.dropped = 0 }), "connections-dropped = 0, want 1"},
		{"no NOTIFICATION", was(func(d *grRetentionPeerDetail) { d.hasLastNotification = false }), "recorded no NOTIFICATION"},
		{"a sent one", was(func(d *grRetentionPeerDetail) { d.lastNotifDirection = "sent" }), "was sent, want received"},
		{"another subcode", was(func(d *grRetentionPeerDetail) { d.lastNotifSubcode = 2 }), "was 6/2, want 6/4"},
		{"retained", requireGRNotificationNoRetention(grRetentionRIBStatus{grRestartTime: &restart}), "want no gr-state"},
		{"never announced", requireGRNotificationObserver("established\n"+grHelperTestWithdraw(grNotificationRoute), true), "never got 10.20.0.0/24"},
		{"still held", requireGRNotificationObserver(announced, true), "still holds 10.20.0.0/24"},
		{"lost before", requireGRNotificationObserver(announced+grHelperTestWithdraw(grNotificationRoute), false), "before FRR cleared"},
		{"another path", requireGRNotificationObserver(strings.Replace(announced, grNotificationPath, "65001 65005", 1), false), `AS_PATH "65001 65005"`},
	})
}

// TestGRHelperPrepare prepares the peers of both helper scenarios.
// VALIDATES: the second start of FRR adds -K to bgpd, that of BIRD runs with -R, and the
// third speaker is the second one at another address with the arguments of its own file.
// PREVENTS: a restart with the Forwarding State bit clear, which makes Ze drop the routes
// at the return, and a client that is missing without an error.
func TestGRHelperPrepare(t *testing.T) {
	rendered := t.TempDir()
	for file, content := range map[string]string{
		grMemberASChangeAfterFile: "router bgp 65002\n", grRetentionBIRDAfterFile: "protocol device {}\n",
		speaker3ArgsFile: "--asn 65001 --test gr-marker-sink\n",
	} {
		writeFixture(t, filepath.Join(rendered, file), content)
	}
	base := []string{"test", "interop-bgp", "speaker", "--connect", "172.30.0.2:179"}
	peers := func() []interoplab.PeerConfig {
		return []interoplab.PeerConfig{
			{Name: peerFRR, Mounts: []interoplab.Mount{{Source: "frr.conf", Target: frrConfigPath}, {Source: "daemons", Target: frrDaemonsPath}}},
			{Name: peerBIRD},
			{Name: peerSpeaker2, Container: containerName(peerSpeaker2, "x1"), Host: 11, Command: slices.Concat(base, []string{"--asn", "65006"})},
		}
	}
	for _, scenario := range []string{scenarioGRHelperTimersFRR, scenarioGRHelperTimersBIRD, scenarioGracefulRestartFRR} {
		prepared, err := prepareRegisteredPeers(peers(), rendered, scenario)
		if err != nil {
			t.Fatalf("%s: %v", scenario, err)
		}
		third := prepared[len(prepared)-1]
		if third.Name != peerSpeaker3 {
			t.Fatalf("%s: the last peer is %q, want the third speaker", scenario, third.Name)
		}
		if third.Container != containerName(peerSpeaker3, "x1") {
			t.Errorf("%s: the third speaker runs in %q", scenario, third.Container)
		}
		if third.Host != grHelperThirdHost {
			t.Errorf("%s: the third speaker is at host %d", scenario, third.Host)
		}
		if want := slices.Concat(base, []string{"--asn", "65001", "--test", "gr-marker-sink"}); !slices.Equal(third.Command, want) {
			t.Errorf("%s: the third speaker runs %q, want %q", scenario, third.Command, want)
		}
		if want := slices.Concat(base, []string{"--asn", "65006"}); !slices.Equal(prepared[2].Command, want) {
			t.Errorf("%s: the second speaker runs %q now, want %q", scenario, prepared[2].Command, want)
		}
	}

	prepared, err := prepareGRHelperTimersFRR(peers(), rendered)
	if err != nil {
		t.Fatal(err)
	}
	if target := prepared[0].Mounts[1].Target; target != grHelperFRRDaemons {
		t.Errorf("the daemons file is mounted at %s, where the copy cannot replace it", target)
	}
	if want := "if [ -f " + grMemberASChangeFlag + " ]; then\necho 'bgpd_options=\"-K\"' >>" + frrDaemonsPath + "\nfi\n"; !strings.HasSuffix(prepared[0].Prestart, want) {
		t.Errorf("the prestart of FRR ends with no -K for the second start:\n%s", prepared[0].Prestart)
	}

	unmounted := peers()
	unmounted[0].Mounts = unmounted[0].Mounts[:1]
	_, noDaemons := prepareGRHelperTimersFRR(unmounted, rendered)
	_, noSecond := addThirdSpeaker(peers()[:2], rendered)
	_, noArguments := addThirdSpeaker(peers(), t.TempDir())
	short := peers()
	short[2].Command = nil
	_, noCommand := addThirdSpeaker(short, rendered)
	unnamed := peers()
	unnamed[2].Container = "other"
	_, noContainer := addThirdSpeaker(unnamed, rendered)
	requireGRMarkerRefusals(t, []grMarkerTestRefusal{
		{"no daemons file", noDaemons, "mounts no FRR daemons file"},
		{"no second speaker", noSecond, "has no " + speaker2ArgsFile},
		{"no arguments", noArguments, "missing " + speaker3ArgsFile},
		{"no command", noCommand, "has no command"},
		{"no container", noContainer, "no lab container name"},
	})
}

// TestGRHelperScenarioFiles reads the committed speaker arguments.
// VALIDATES: each speaker runs the oracle that the checker orders or reads, and records
// where the checker looks.
// PREVENTS: a record that nobody writes, which would only show as a timeout in the lab.
func TestGRHelperScenarioFiles(t *testing.T) {
	type speaker struct {
		scenario, file, oracle, result string
	}
	speakers := []speaker{{scenarioGracefulRestartFRR, speaker3ArgsFile, grMarkerSinkOracle, grNotificationRecord}}
	for _, scenario := range []string{scenarioGRHelperTimersFRR, scenarioGRHelperTimersBIRD} {
		speakers = append(speakers,
			speaker{scenario, speakerArgsFile, grHelperSourceOracle, ""},
			speaker{scenario, speaker2ArgsFile, grMarkerSinkOracle, grHelperClientRecord},
			speaker{scenario, speaker3ArgsFile, grMarkerSinkOracle, grHelperClientRecord})
	}
	for _, want := range speakers {
		arguments, err := readArguments(filepath.Join("..", "..", "..", "..", "test", "interop", "scenarios", want.scenario), want.file)
		if err != nil {
			t.Fatal(err)
		}
		options, err := parseSpeakerOptions(slices.Concat([]string{"--connect", "172.30.0.2:179"}, arguments))
		if err != nil {
			t.Fatalf("%s %s: %v", want.scenario, want.file, err)
		}
		if options.test != want.oracle {
			t.Errorf("%s %s runs %q, want %q", want.scenario, want.file, options.test, want.oracle)
		}
		if speakerRunners[options.test] == nil {
			t.Errorf("%s %s: the oracle %q is not registered", want.scenario, want.file, options.test)
		}
		if options.result != want.result {
			t.Errorf("%s %s records in %q, want %q", want.scenario, want.file, options.result, want.result)
		}
	}
}

// TestGRHelperSourceOrders runs one session of the second source over loopback TCP.
// VALIDATES: the source announces nothing by itself. SIGUSR1 announces the shared prefix,
// the next one withdraws it, and SIGUSR2 announces the fence.
// PREVENTS: a source that offers the shared prefix before the clients hold the route of
// the restarting neighbor.
func TestGRHelperSourceOrders(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	orders := make(chan os.Signal, 1)
	source := &grHelperSource{options: speakerOptions{asn: 65004, routerID: grHelperTestSource}, orders: orders}
	connection, router := grMarkerTestPair(t)
	type outcome struct {
		established bool
		err         error
	}
	ended := make(chan outcome, 1)
	go func() {
		established, err := source.session(ctx, connection)
		ended <- outcome{established, err}
	}()
	grMarkerTestEstablish(t, router, deadline)
	if table := grMarkerTestTableOf(t, router, deadline); len(table) != 0 {
		t.Fatalf("the source announced %v before its first order", table)
	}
	for _, step := range []struct {
		order os.Signal
		want  string
	}{
		{syscall.SIGUSR1, "announce 10.88.3.0/24 65004\n"},
		{syscall.SIGUSR1, "withdraw 10.88.3.0/24\n"},
		{syscall.SIGUSR2, "announce 10.88.9.0/24 65004\n"},
	} {
		orders <- step.order
		kind, body := grMarkerTestRead(t, router, deadline)
		for kind != bgpUpdate {
			kind, body = grMarkerTestRead(t, router, deadline)
		}
		lines, err := grMarkerSinkLines(body)
		if err != nil {
			t.Fatal(err)
		}
		if lines != step.want {
			t.Fatalf("the source sent %q after %s, want %q", lines, step.order, step.want)
		}
	}
	if err := router.Close(); err != nil {
		t.Fatal(err)
	}
	got := <-ended
	if !got.established {
		t.Fatalf("the source had no session: %v", got.err)
	}
	if got.err == nil {
		t.Fatal("the source does not say why its session ended")
	}
}
