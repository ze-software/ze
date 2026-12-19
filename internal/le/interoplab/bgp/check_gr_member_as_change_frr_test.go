// Design: docs/architecture/testing/interop.md -- unit tests for the scenario where another AS takes a retained member's address.
// Related: check_gr_member_as_change_frr_predicate.go -- the predicates these tests exercise in both polarities.
// Related: prepare_gr_member_as_change_frr.go -- the peer preparation verified here.
package bgp

import (
	"net/netip"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// grMemberASChangeFRRCheckerBranches drives every predicate branch of
// bgp-gr-dynamic-member-as-change-frr in both polarities.
// VALIDATES: BIRD's table is accepted only with the wanted route, its exact
// AS_PATH and without the other route; FRR's answer only for the wanted AS with
// its session Established; the log only with the Forwarding State bit FRR sent;
// Ze's row and RIB status only in the state each step waits for.
// PREVENTS: a pass where BIRD holds the departed router's route beside the new
// one, where FRR still runs its first configuration, or where bgp-gr, the idle
// time or the Restart Time ended the retention instead of the engine.
func grMemberASChangeFRRCheckerBranches(t *testing.T) {
	t.Run("bird-table", grMemberASChangeTableBranches)
	t.Run("frr-session", grMemberASChangeSessionBranches)
	t.Run("frr-forwarding-bit", grMemberASChangeForwardingBranches)
	t.Run("ze-peer-row", grMemberASChangePeerRowBranches)
	t.Run("ze-retention", grMemberASChangeRetainedBranches)
	t.Run("margin", grMemberASChangeMarginBranches)
	t.Run("prepare", grMemberASChangePrepareBranches)
	t.Run("scenario-files", grMemberASChangeScenarioFiles)
}

// grMemberASChangeCase is one answer a predicate refuses, and why.
type grMemberASChangeCase struct {
	name   string
	err    error
	reason string
}

func requireGRMemberASChangeRefusals(t *testing.T, cases []grMemberASChangeCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.err == nil {
				t.Fatal("accepted")
			}
			if !strings.Contains(tc.err.Error(), tc.reason) {
				t.Fatalf("refused for %q, want %q", tc.err, tc.reason)
			}
		})
	}
}

func grMemberASChangeTableBranches(t *testing.T) {
	const head = "BIRD 3.4.0 ready.\nTable master4:\n"
	const first = "10.89.1.0/24         unicast [ze_peer 08:00:00.000 from 172.30.0.2] * (100) [AS65002i]\n" +
		"\tvia 172.30.0.3 on eth0\n\tpreference: 100\n\tsource: BGP\n\tbgp_origin: Incomplete\n\tbgp_path: 65002\n\tbgp_next_hop: 172.30.0.3\n"
	const second = "10.89.2.0/24         unicast [ze_peer 08:01:00.000 from 172.30.0.2] * (100) [AS65004i]\n" +
		"\tvia 172.30.0.3 on eth0\n\tpreference: 100\n\tsource: BGP\n\tbgp_origin: Incomplete\n\tbgp_path: 65004\n\tbgp_next_hop: 172.30.0.3\n"
	wantFirst := func(output string) error {
		return requireGRMemberASChangeTable(output, grMemberASChangeFirstPrefix, grMemberASChangeFirstPath, grMemberASChangeSecondPrefix)
	}
	wantSecond := func(output string) error {
		return requireGRMemberASChangeTable(output, grMemberASChangeSecondPrefix, grMemberASChangeSecondPath, grMemberASChangeFirstPrefix)
	}
	if err := wantFirst(head + first); err != nil {
		t.Fatalf("the first router's route alone was refused: %v", err)
	}
	if err := wantSecond(head + second); err != nil {
		t.Fatalf("the second router's route alone was refused: %v", err)
	}
	requireGRMemberASChangeRefusals(t, []grMemberASChangeCase{
		{"route withdrawn at the loss", wantFirst(head), "holds no route for 10.89.1.0/24"},
		{"departed route kept beside the new one", wantSecond(head + first + second), "BIRD holds 10.89.1.0/24 beside"},
		{"departed route kept alone", wantSecond(head + first), "holds no route for 10.89.2.0/24"},
		{"route of the other router", wantSecond(head + strings.Replace(second, "bgp_path: 65004", "bgp_path: 65002", 1)), `AS_PATH "65002"`},
		{"route server prepended itself", wantFirst(head + strings.Replace(first, "bgp_path: 65002", "bgp_path: 65001 65002", 1)), `AS_PATH "65001 65002"`},
		{"empty answer", wantSecond(""), "holds no route"},
	})
}

func grMemberASChangeSessionBranches(t *testing.T) {
	const ze = "172.30.0.2"
	const up = `{"172.30.0.2":{"remoteAs":65001,"localAs":65004,"bgpState":"Established"}}`
	if err := requireGRMemberASChangeSession(up, ze, grMemberASChangeSecondAS); err != nil {
		t.Fatalf("an Established session of the second router was refused: %v", err)
	}
	judge := func(output string) error {
		return requireGRMemberASChangeSession(output, ze, grMemberASChangeSecondAS)
	}
	requireGRMemberASChangeRefusals(t, []grMemberASChangeCase{
		{"first configuration still runs", judge(strings.Replace(up, "65004", "65002", 1)), "runs as AS 65002, want AS 65004"},
		{"session not up", judge(strings.Replace(up, stateEstablished, "Active", 1)), `is "Active"`},
		{"state missing", judge(`{"172.30.0.2":{"localAs":65004}}`), `is ""`},
		{"AS missing", judge(`{"172.30.0.2":{"bgpState":"Established"}}`), "no localAs"},
		{"other neighbor", judge(strings.Replace(up, ze, "172.30.0.9", 1)), "holds no neighbor"},
		{"not JSON", judge("% No such neighbor"), "decode FRR neighbor JSON"},
	})
}

func grMemberASChangeForwardingBranches(t *testing.T) {
	const sent = "2026/12/19 08:01:00 BGP: [ABCDE-FGHIJ] ... F-bit SET for IPv4 Unicast\n"
	const received = "2026/12/19 08:01:01 BGP: [KLMNO-PQRST] 172.30.0.2(ze) F-bit NOT-SET for IPv4 Unicast\n"
	if err := requireGRMemberASChangeForwarding(sent + received); err != nil {
		t.Fatalf("a sent capability with the bit set was refused: %v", err)
	}
	requireGRMemberASChangeRefusals(t, []grMemberASChangeCase{
		{"bit clear in one OPEN", requireGRMemberASChangeForwarding(sent + strings.Replace(sent, "SET", "NOT-SET", 1)), "bit clear"},
		{"only Ze's own bit", requireGRMemberASChangeForwarding(strings.Replace(received, "NOT-SET", "SET", 1)), "logged no"},
		{"nothing logged", requireGRMemberASChangeForwarding(""), "logged no"},
	})
}

func grMemberASChangePeerRowBranches(t *testing.T) {
	first := grRetentionPeerDetail{state: peerStateEstablished, established: 1, hasGR: true, grRestartTime: grMemberASChangeRestartTime}
	lost := grRetentionPeerDetail{state: "connect", established: 1, dropped: 1}
	second := grRetentionPeerDetail{state: peerStateEstablished, established: 2, dropped: 1}
	if err := requireGRMemberASChangeFirstUp(&first); err != nil {
		t.Fatalf("the first router's row was refused: %v", err)
	}
	if err := requireGRMemberASChangeLost(&lost); err != nil {
		t.Fatalf("a loss without NOTIFICATION was refused: %v", err)
	}
	if err := requireGRMemberASChangeSecondUp(&second); err != nil {
		t.Fatalf("the second router's row was refused: %v", err)
	}
	firstWith := func(change func(*grRetentionPeerDetail)) error {
		detail := first
		change(&detail)
		return requireGRMemberASChangeFirstUp(&detail)
	}
	lostWith := func(change func(*grRetentionPeerDetail)) error {
		detail := lost
		change(&detail)
		return requireGRMemberASChangeLost(&detail)
	}
	secondWith := func(change func(*grRetentionPeerDetail)) error {
		detail := second
		change(&detail)
		return requireGRMemberASChangeSecondUp(&detail)
	}
	requireGRMemberASChangeRefusals(t, []grMemberASChangeCase{
		{"first not up", firstWith(func(d *grRetentionPeerDetail) { d.state = "active" }), `is "active"`},
		{"first came back", firstWith(func(d *grRetentionPeerDetail) { d.established = 2 }), "connections-established = 2, want 1"},
		{"no Graceful Restart", firstWith(func(d *grRetentionPeerDetail) { d.hasGR = false }), "no Graceful Restart"},
		{"short restart time", firstWith(func(d *grRetentionPeerDetail) { d.grRestartTime = 120 }), "restart-time = 120, want 3600"},
		{"still up", lostWith(func(d *grRetentionPeerDetail) { d.state = peerStateEstablished }), "still established"},
		{"never dropped", lostWith(func(d *grRetentionPeerDetail) { d.dropped = 0 }), "connections-dropped = 0, want 1"},
		{"NOTIFICATION received", lostWith(func(d *grRetentionPeerDetail) { d.notificationsReceived = 1 }), "received 1 NOTIFICATION"},
		{"NOTIFICATION sent", lostWith(func(d *grRetentionPeerDetail) { d.notificationsSent = 1 }), "sent 1 NOTIFICATION"},
		{"second not up", secondWith(func(d *grRetentionPeerDetail) { d.state = "openconfirm" }), `is "openconfirm"`},
		{"member built again", secondWith(func(d *grRetentionPeerDetail) { d.established = 1 }), "connections-established = 1, want 2"},
		{"second dropped", secondWith(func(d *grRetentionPeerDetail) { d.dropped = 2 }), "connections-dropped = 2, want 1"},
		{"End-of-RIB received", secondWith(func(d *grRetentionPeerDetail) { d.eorReceived = 1 }), "eor-received = 1, want 0"},
	})
}

func grMemberASChangeRetainedBranches(t *testing.T) {
	restart := grMemberASChangeRestartTime
	short := uint16(120)
	if err := requireGRMemberASChangeRetained(grRetentionRIBStatus{staleRoutes: 1, grRestartTime: &restart}); err != nil {
		t.Fatalf("one retained route was refused: %v", err)
	}
	requireGRMemberASChangeRefusals(t, []grMemberASChangeCase{
		{"route dropped at the loss", requireGRMemberASChangeRetained(grRetentionRIBStatus{grRestartTime: &restart}), "stale-routes = 0, want 1"},
		{"no retention", requireGRMemberASChangeRetained(grRetentionRIBStatus{staleRoutes: 1}), "names no retention"},
		{"short retention", requireGRMemberASChangeRetained(grRetentionRIBStatus{staleRoutes: 1, grRestartTime: &short}), "restart-time = 120, want 3600"},
	})
}

func grMemberASChangeMarginBranches(t *testing.T) {
	limit := time.Duration(grMemberASChangeRestartTime) * time.Second
	if err := requireGRMemberASChangeMargin(limit - time.Second); err != nil {
		t.Fatalf("a run shorter than the restart time was refused: %v", err)
	}
	requireGRMemberASChangeRefusals(t, []grMemberASChangeCase{
		{"as long as the restart time", requireGRMemberASChangeMargin(limit), "the expiry explains it too"},
	})
}

func grMemberASChangePrepareBranches(t *testing.T) {
	rendered := t.TempDir()
	after := filepath.Join(rendered, grMemberASChangeAfterFile)
	writeFixture(t, after, "router bgp 65004\n")
	peers := func() []interoplab.PeerConfig {
		return []interoplab.PeerConfig{
			{Name: "ze", Host: zeHostNumber},
			{Name: peerFRR, Host: frrHostNumber, Mounts: []interoplab.Mount{{Source: "frr.conf", Target: frrConfigPath, ReadOnly: true}}},
		}
	}
	prepared, err := prepareGRMemberASChangeFRR(peers(), rendered)
	if err != nil {
		t.Fatalf("prepareGRMemberASChangeFRR failed: %v", err)
	}
	frr := prepared[1]
	want := []interoplab.Mount{
		{Source: "frr.conf", Target: grMemberASChangeFirstConfig, ReadOnly: true},
		{Source: after, Target: grMemberASChangeSecondConfig, ReadOnly: true},
	}
	if !slices.Equal(frr.Mounts, want) {
		t.Fatalf("FRR mounts = %+v, want %+v: a mount at %s would refuse the copy", frr.Mounts, want, frrConfigPath)
	}
	wantScript := "if [ -f " + grMemberASChangeFlag + " ]; then\ncp " + grMemberASChangeSecondConfig + " " + frrConfigPath +
		"\nelse\ncp " + grMemberASChangeFirstConfig + " " + frrConfigPath + "\nfi\n"
	if frr.Prestart != wantScript {
		t.Fatalf("FRR prestart = %q, want %q", frr.Prestart, wantScript)
	}

	_, noFRR := prepareGRMemberASChangeFRR(peers()[:1], rendered)
	_, noAfter := prepareGRMemberASChangeFRR(peers(), t.TempDir())
	unmounted := peers()
	unmounted[1].Mounts = nil
	_, noConfig := prepareGRMemberASChangeFRR(unmounted, rendered)
	requireGRMemberASChangeRefusals(t, []grMemberASChangeCase{
		{"no FRR peer", noFRR, "no prepared FRR role"},
		{"no second configuration", noAfter, "missing " + grMemberASChangeAfterFile},
		{"no first configuration", noConfig, "mounts no FRR configuration"},
	})
}

// grMemberASChangeScenarioFiles reads the scenario's own files.
// VALIDATES: both FRR configurations advertise the Restart Time the checker's
// margin uses, under the AS it waits for, and Ze's group keeps a disconnected
// member that long.
// PREVENTS: a timer shortened in one file, whose expiry would then explain the
// end of the retention while the margin still names the old value.
func grMemberASChangeScenarioFiles(t *testing.T) {
	network := interoplab.Network{Name: "lab", IPv4: netip.MustParsePrefix("172.30.44.0/24")}
	source := filepath.Join("..", "..", "..", "..", "test", "interop", "scenarios", scenarioGRMemberASChangeFRR)
	rendered := t.TempDir()
	if _, err := renderScenario(source, rendered, network); err != nil {
		t.Fatal(err)
	}
	seconds := strconv.Itoa(int(grMemberASChangeRestartTime))

	for _, file := range []struct {
		name string
		as   uint32
	}{{frrConfigFile, grMemberASChangeFirstAS}, {grMemberASChangeAfterFile, grMemberASChangeSecondAS}} {
		words, err := readArguments(rendered, file.name)
		if err != nil {
			t.Fatal(err)
		}
		// One space between words, so a statement is compared whole.
		text := " " + strings.Join(words, " ") + " "
		for _, statement := range []string{
			" router bgp " + strconv.FormatUint(uint64(file.as), 10) + " ",
			" bgp graceful-restart restart-time " + seconds + " ",
			" bgp graceful-restart disable-eor ",
		} {
			if !strings.Contains(text, statement) {
				t.Errorf("%s does not state %q", file.name, strings.TrimSpace(statement))
			}
		}
	}

	tree, err := readZeConfig(filepath.Join(rendered, zeConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	group := tree.GetContainer("bgp").GetList("group")["ix"]
	if group == nil {
		t.Fatal("ze.conf holds no group ix")
	}
	timer := group.GetContainer("timer")
	if timer == nil {
		t.Fatal("group ix sets no timer, so Ze removes a disconnected member after the default 120 seconds")
	}
	if retry, _ := timer.Get("connect-retry"); retry != seconds {
		t.Errorf("group ix connect-retry = %q, want %s", retry, seconds)
	}
}
