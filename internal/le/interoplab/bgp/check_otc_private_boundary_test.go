package bgp

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// otcPrivateBoundaryLab simulates the FRR and Ze query surfaces that
// checkOTCPrivateBoundary and its helpers read.
type otcPrivateBoundaryLab struct {
	tableAnswers   []string
	tableCalls     int
	frrDetails     map[string]string
	zeReceivedJSON string
	zeMetricsJSON  string
	sessionState   string
}

func (l *otcPrivateBoundaryLab) Exec(context.Context, string, []string, []interoplab.EnvironmentVariable) (interoplab.CommandResult, error) {
	return interoplab.CommandResult{}, errors.New("unexpected Exec")
}

func (l *otcPrivateBoundaryLab) ExecDetached(context.Context, string, []string, []interoplab.EnvironmentVariable) error {
	return errors.New("unexpected ExecDetached")
}

func (l *otcPrivateBoundaryLab) Query(_ context.Context, peer string, command []string, _ []interoplab.EnvironmentVariable) (string, error) {
	joined := strings.Join(command, " ")
	if peer == peerFRR {
		if strings.Contains(joined, "show bgp neighbor ") {
			return l.sessionState, nil
		}
		if strings.Contains(joined, showTableJSON) {
			if len(l.tableAnswers) == 0 {
				return "", errors.New("no FRR table fixture configured")
			}
			index := min(l.tableCalls, len(l.tableAnswers)-1)
			l.tableCalls++
			return l.tableAnswers[index], nil
		}
		if strings.Contains(joined, otcPrivateBoundaryShowIPv4Prefix+otcPrivateBoundaryControlPrefix+" json") {
			return `{"prefix":"10.10.2.0/24","paths":[{}]}`, nil
		}
		for prefix, detail := range l.frrDetails {
			if strings.Contains(joined, otcPrivateBoundaryShowIPv4Prefix+prefix) {
				return detail, nil
			}
		}
		return "", errors.New("unexpected FRR query: " + joined)
	}
	if peer == "ze" {
		if strings.Contains(joined, otcPrivateBoundaryShowReceived) {
			return l.zeReceivedJSON, nil
		}
		if strings.Contains(joined, otcPrivateBoundaryShowMetrics) {
			return l.zeMetricsJSON, nil
		}
		return "", errors.New("unexpected ze query: " + joined)
	}
	return "", errors.New("unexpected peer query: " + peer)
}

func (l *otcPrivateBoundaryLab) Logs(context.Context, string, int) (interoplab.LogResult, error) {
	return interoplab.LogResult{}, nil
}

func (l *otcPrivateBoundaryLab) PeerPID(context.Context, string) (int, error) {
	return 1, nil
}

func (l *otcPrivateBoundaryLab) PeerImage(context.Context, string) (string, error) {
	return "", errors.New("unused")
}

func (l *otcPrivateBoundaryLab) Signal(context.Context, string, string) error { return nil }
func (l *otcPrivateBoundaryLab) Pause(context.Context, string) error          { return nil }
func (l *otcPrivateBoundaryLab) Unpause(context.Context, string) error        { return nil }
func (l *otcPrivateBoundaryLab) Start(context.Context, string) error          { return nil }
func (l *otcPrivateBoundaryLab) Stop(context.Context, string, int) error      { return nil }

func otcPrivateBoundaryMetricsReply(promText string) string {
	data, err := json.Marshal(struct {
		Metrics string `json:"metrics"`
	}{Metrics: promText})
	if err != nil {
		panic("BUG: marshal Prometheus fixture: " + err.Error())
	}
	return string(data)
}

// VALIDATES: rolePrivateOTCSuppressionCount and requireRolePrivateOTCSuppression
// parse Prometheus exposition text accurately for reason="private-otc" and reject
// zero, wrong-reason, non-default-instance, empty, or malformed replies.
// PREVENTS: a broken metrics parser accepting an unrelated suppression reason or
// missing Prometheus output as proof of AC-4 / AC-5.
func TestRolePrivateOTCSuppressionCount(t *testing.T) {
	const withDefaultInstance = "# TYPE ze_role_route_suppressions_total counter\n" +
		`ze_role_route_suppressions_total{network_instance="default",reason="otc-present"} 0` + "\n" +
		`ze_role_route_suppressions_total{network_instance="default",reason="private-otc"} 1` + "\n"
	count, err := rolePrivateOTCSuppressionCount(otcPrivateBoundaryMetricsReply(withDefaultInstance))
	if err != nil {
		t.Fatalf("valid default-instance metric refused: %v", err)
	}
	if count != 1 {
		t.Fatalf("count = %d, want 1", count)
	}
	if err := requireRolePrivateOTCSuppression(otcPrivateBoundaryMetricsReply(withDefaultInstance)); err != nil {
		t.Fatalf("requireRolePrivateOTCSuppression failed on count 1: %v", err)
	}

	const unlabeledInstance = "# TYPE ze_role_route_suppressions_total counter\n" +
		`ze_role_route_suppressions_total{reason="private-otc"} 2` + "\n"
	count, err = rolePrivateOTCSuppressionCount(otcPrivateBoundaryMetricsReply(unlabeledInstance))
	if err != nil {
		t.Fatalf("valid unlabeled-instance metric refused: %v", err)
	}
	if count != 2 {
		t.Fatalf("count = %d, want 2", count)
	}

	const otherReasonsOnly = "# TYPE ze_role_route_suppressions_total counter\n" +
		`ze_role_route_suppressions_total{network_instance="default",reason="otc-present"} 5` + "\n" +
		`ze_role_route_suppressions_total{network_instance="vrf-a",reason="private-otc"} 4` + "\n"
	count, err = rolePrivateOTCSuppressionCount(otcPrivateBoundaryMetricsReply(otherReasonsOnly))
	if err != nil {
		t.Fatalf("other-reason metric returned error: %v", err)
	}
	if count != 0 {
		t.Fatalf("other-reason count = %d, want 0", count)
	}
	if err := requireRolePrivateOTCSuppression(otcPrivateBoundaryMetricsReply(otherReasonsOnly)); err == nil {
		t.Fatal("other suppression reasons passed as private-otc")
	}

	const zeroPrivate = "# TYPE ze_role_route_suppressions_total counter\n" +
		`ze_role_route_suppressions_total{network_instance="default",reason="private-otc"} 0` + "\n"
	if err := requireRolePrivateOTCSuppression(otcPrivateBoundaryMetricsReply(zeroPrivate)); err == nil {
		t.Fatal("zero private-otc counter passed")
	}

	const unrelatedMetric = "# TYPE ze_bgp_updates_total counter\nze_bgp_updates_total 3\n"
	count, err = rolePrivateOTCSuppressionCount(otcPrivateBoundaryMetricsReply(unrelatedMetric))
	if err != nil {
		t.Fatalf("unstepped metric family returned error: %v", err)
	}
	if count != 0 {
		t.Fatalf("unstepped metric family count = %d, want 0", count)
	}
	if err := requireRolePrivateOTCSuppression(otcPrivateBoundaryMetricsReply(unrelatedMetric)); err == nil {
		t.Fatal("absent private-otc family passed")
	}

	for _, invalid := range []string{"", "not json", `{"metrics":""}`} {
		if _, err := rolePrivateOTCSuppressionCount(invalid); err == nil {
			t.Fatalf("invalid metrics reply %q did not fail", invalid)
		}
	}
}

// VALIDATES: requireZeReceivedPrefixes verifies that Ze's received BGP RIB
// holds both injected prefixes from the injector on ipv4/unicast and rejects
// missing prefixes, wrong peer/direction, or unpiped rows.
// PREVENTS: vacuous absence passes where P1 never reached Ze's RIB (A-1).
func TestRequireZeReceivedPrefixes(t *testing.T) {
	const injector = "172.30.44.9"
	bothRows := `[{"prefix":"10.10.1.0/24","family":"ipv4/unicast","attributes":{"peer":"` + injector + `","direction":"received"}},` +
		`{"prefix":"10.10.2.0/24","family":"ipv4/unicast","attributes":{"peer":"` + injector + `","direction":"received"}}]`
	if err := requireZeReceivedPrefixes(zePipedRowsDocument(zeRIBRowsKey, zePipeReceived, bothRows), injector, otcPrivateBoundaryPrivatePrefix, otcPrivateBoundaryControlPrefix); err != nil {
		t.Fatalf("valid received RIB rows failed: %v", err)
	}

	onlyControl := `[{"prefix":"10.10.2.0/24","family":"ipv4/unicast","attributes":{"peer":"` + injector + `","direction":"received"}}]`
	if err := requireZeReceivedPrefixes(zePipedRowsDocument(zeRIBRowsKey, zePipeReceived, onlyControl), injector, otcPrivateBoundaryPrivatePrefix, otcPrivateBoundaryControlPrefix); err == nil {
		t.Fatal("RIB missing P1 passed")
	}

	wrongPeer := `[{"prefix":"10.10.1.0/24","family":"ipv4/unicast","attributes":{"peer":"172.30.44.3","direction":"received"}},` +
		`{"prefix":"10.10.2.0/24","family":"ipv4/unicast","attributes":{"peer":"` + injector + `","direction":"received"}}]`
	if err := requireZeReceivedPrefixes(zePipedRowsDocument(zeRIBRowsKey, zePipeReceived, wrongPeer), injector, otcPrivateBoundaryPrivatePrefix, otcPrivateBoundaryControlPrefix); err == nil {
		t.Fatal("P1 from another peer passed as injector's")
	}

	if err := requireZeReceivedPrefixes(bothRows, injector, otcPrivateBoundaryPrivatePrefix, otcPrivateBoundaryControlPrefix); err == nil {
		t.Fatal("unpiped bare JSON array passed")
	}
}

// VALIDATES: holdFRRRouteWithheld polls across the full absence window, keeps
// passing when P2 stays present and P1 stays absent, and fails immediately with
// FRR's OTC detail and Ze's counter when P1 leaks onto FRR.
// PREVENTS: an absence check that exits before the window completes or hides
// the leaked OTC 64512 / zero counter in AC-6 red runs.
func TestHoldFRRRouteWithheld(t *testing.T) {
	const (
		cleanTable  = `{"routes":{"10.10.2.0/24":[{}]}}`
		leakedTable = `{"routes":{"10.10.1.0/24":[{}],"10.10.2.0/24":[{}]}}`
		zeroMetrics = "# TYPE ze_role_route_suppressions_total counter\n" +
			`ze_role_route_suppressions_total{network_instance="default",reason="private-otc"} 0` + "\n"
	)

	t.Run("held absent across window", func(t *testing.T) {
		lab := &otcPrivateBoundaryLab{tableAnswers: []string{cleanTable}}
		if err := holdFRRRouteWithheld(t.Context(), lab, otcPrivateBoundaryPrivatePrefix, otcPrivateBoundaryControlPrefix, 25*time.Millisecond, 10*time.Millisecond); err != nil {
			t.Fatalf("clean table failed absence window: %v", err)
		}
		if lab.tableCalls < 2 {
			t.Fatalf("table polled %d time(s), want at least 2 probes across the window", lab.tableCalls)
		}
	})

	t.Run("late leak caught mid-window", func(t *testing.T) {
		lab := &otcPrivateBoundaryLab{
			tableAnswers: []string{cleanTable, leakedTable},
			frrDetails: map[string]string{
				otcPrivateBoundaryPrivatePrefix: "BGP routing table entry for 10.10.1.0/24\n  OTC: 64512\n",
			},
			zeMetricsJSON: otcPrivateBoundaryMetricsReply(zeroMetrics),
		}
		err := holdFRRRouteWithheld(t.Context(), lab, otcPrivateBoundaryPrivatePrefix, otcPrivateBoundaryControlPrefix, 200*time.Millisecond, 5*time.Millisecond)
		if err == nil {
			t.Fatal("leaked P1 passed absence window")
		}
		text := err.Error()
		for _, want := range []string{"10.10.1.0/24", "OTC 64512", "private-otc suppressions 0"} {
			if !strings.Contains(text, want) {
				t.Errorf("leak error missing %q:\n%s", want, text)
			}
		}
	})

	t.Run("missing control fails vacuity guard", func(t *testing.T) {
		lab := &otcPrivateBoundaryLab{tableAnswers: []string{`{"routes":{}}`}}
		if err := holdFRRRouteWithheld(t.Context(), lab, "198.51.100.0/24", "203.0.113.0/24", 10*time.Millisecond, 5*time.Millisecond); err == nil {
			t.Fatal("empty FRR table without control prefix passed")
		}
	})
}

// VALIDATES: checkOTCPrivateBoundary fails fast at assertion 5 with FRR's
// leaked P1 OTC and zero counter when P1 appears in FRR's table, and refuses a
// wrong control OTC at assertion 3 or a missing IPv4 network at assertion 1.
// PREVENTS: broken assertion numbering or missing scenario name in discrimination
// records (`./le rfc record` cites literal fail(N, ...) sites).
func TestCheckOTCPrivateBoundaryFailureAssertions(t *testing.T) {
	network := interoplab.Network{
		IPv4: netip.MustParsePrefix("172.30.44.0/24"),
	}
	const injector = "172.30.44.9"
	bothRows := `[{"prefix":"10.10.1.0/24","family":"ipv4/unicast","attributes":{"peer":"` + injector + `","direction":"received"}},` +
		`{"prefix":"10.10.2.0/24","family":"ipv4/unicast","attributes":{"peer":"` + injector + `","direction":"received"}}]`
	const zeroMetrics = "# TYPE ze_role_route_suppressions_total counter\n" +
		`ze_role_route_suppressions_total{network_instance="default",reason="private-otc"} 0` + "\n"

	t.Run("no selected IPv4 network", func(t *testing.T) {
		requireNoNetworkRefused(t, checkOTCPrivateBoundary)
	})

	t.Run("wrong OTC on control P2 fails assertion 3", func(t *testing.T) {
		lab := &otcPrivateBoundaryLab{
			sessionState: "BGP state = Established",
			frrDetails: map[string]string{
				otcPrivateBoundaryControlPrefix: "BGP routing table entry for 10.10.2.0/24\n  OTC: 64512\n",
			},
		}
		err := checkOTCPrivateBoundary(t.Context(), &interoplab.CheckContext{Network: network, Lab: lab})
		if err == nil || !strings.Contains(err.Error(), "assertion 3") {
			t.Fatalf("err = %v, want assertion 3 failure", err)
		}
	})

	t.Run("leaked P1 fails assertion 5 immediately with OTC 64512 and zero counter", func(t *testing.T) {
		lab := &otcPrivateBoundaryLab{
			sessionState: "BGP state = Established",
			tableAnswers: []string{`{"routes":{"10.10.1.0/24":[{}],"10.10.2.0/24":[{}]}}`},
			frrDetails: map[string]string{
				otcPrivateBoundaryControlPrefix: "BGP routing table entry for 10.10.2.0/24\n  OTC: 64497\n",
				otcPrivateBoundaryPrivatePrefix: "BGP routing table entry for 10.10.1.0/24\n  OTC: 64512\n",
			},
			zeReceivedJSON: zePipedRowsDocument(zeRIBRowsKey, zePipeReceived, bothRows),
			zeMetricsJSON:  otcPrivateBoundaryMetricsReply(zeroMetrics),
		}
		err := checkOTCPrivateBoundary(t.Context(), &interoplab.CheckContext{Network: network, Lab: lab})
		if err == nil {
			t.Fatal("leaked P1 passed checkOTCPrivateBoundary")
		}
		text := err.Error()
		for _, want := range []string{otcPrivateBoundaryScenario, "assertion 5", "10.10.1.0/24", "OTC 64512", "private-otc suppressions 0"} {
			if !strings.Contains(text, want) {
				t.Errorf("checker failure missing %q:\n%s", want, text)
			}
		}
	})
}
