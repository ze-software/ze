// Design: docs/architecture/testing/interop.md -- fail-closed neighbor-flip observations.
// Related: check_rfc2545_neighbor_flip.go -- daemon/FRR scenario under test.
// RFC naming: untagged -- these tests validate the checker; its live scenario observes protocol behavior separately.
package bgp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/le/interoplab"
)

// TestRFC2545NeighborFlipMutationAcceptsSilentExit preserves the native ip
// command contract: silence is a successful mutation only after exit zero;
// execution errors and nonzero exits must stop the checker before observations.
func TestRFC2545NeighborFlipMutationAcceptsSilentExit(t *testing.T) {
	nativeFailure := errors.New("native execution unavailable")
	for name, test := range map[string]struct {
		result    interoplab.CommandResult
		failure   error
		wantError bool
	}{
		"silent success":    {},
		"nonzero exit":      {result: interoplab.CommandResult{ExitCode: 2, Stderr: "address exists"}, wantError: true},
		"execution failure": {failure: nativeFailure, wantError: true},
	} {
		t.Run(name, func(t *testing.T) {
			lab := &neighborFlipMutationLab{result: test.result, failure: test.failure}
			command := []string{"ip", "-6", ipObjectAddr, ipActionAdd, "fe80::2545:5642/64", ipOptionDevice, neighborFlipDevice, "nodad"}
			err := neighborFlipExec(t.Context(), lab, peerFRRSink, command)
			if (err != nil) != test.wantError {
				t.Fatalf("native mutation error = %v, want error=%t", err, test.wantError)
			}
			if test.failure != nil && !errors.Is(err, test.failure) {
				t.Fatalf("native execution failure lost: %v", err)
			}
			if lab.executions != 1 || lab.peer != peerFRRSink || !reflect.DeepEqual(lab.command, command) || len(lab.environment) != 0 {
				t.Fatalf("mutation did not execute its exact native command: %+v", lab)
			}
		})
	}
}

type neighborFlipMutationLab struct {
	interoplab.CheckerLab
	result      interoplab.CommandResult
	failure     error
	executions  int
	peer        string
	command     []string
	environment []interoplab.EnvironmentVariable
}

func (lab *neighborFlipMutationLab) Exec(_ context.Context, peer string, command []string, environment []interoplab.EnvironmentVariable) (interoplab.CommandResult, error) {
	lab.executions++
	lab.peer, lab.command, lab.environment = peer, command, environment
	return lab.result, lab.failure
}

// TestRFC2545NeighborFlipKernelInput refuses unreadable, unresolved and wrong
// router identities instead of blaming the missing re-advertisement for them.
func TestRFC2545NeighborFlipKernelInput(t *testing.T) {
	global := netip.MustParseAddr("fd00:1e::f")
	linkLocal := netip.MustParseAddr("fe80::f")
	mac, err := net.ParseMAC("02:42:00:00:00:0f")
	if err != nil {
		t.Fatal(err)
	}
	const unique = `[{"dst":"fd00:1e::f","lladdr":"02:42:00:00:00:0f","state":["PERMANENT"]},{"dst":"fe80::f","lladdr":"02:42:00:00:00:0f","state":["STALE"]}]`
	ambiguous := strings.TrimSuffix(unique, "]") + `,{"dst":"fe80::2545:5642","lladdr":"02:42:00:00:00:0f","state":["PERMANENT"]}]`
	if err := requireNeighborFlipOutcome(unique, global, linkLocal, mac, network.LinkLocalFound); err != nil {
		t.Fatal(err)
	}
	if err := requireNeighborFlipOutcome(ambiguous, global, linkLocal, mac, network.LinkLocalAmbiguous); err != nil {
		t.Fatal(err)
	}
	for name, output := range map[string]string{
		"unknown":           `[]`,
		"unreadable":        `not JSON`,
		"unresolved global": strings.Replace(unique, `"PERMANENT"`, `"FAILED"`, 1),
		"wrong global MAC":  strings.Replace(unique, `02:42:00:00:00:0f`, `02:42:00:00:00:ff`, 1),
		"wrong link-local":  strings.Replace(unique, `fe80::f`, `fe80::99`, 1),
		"extra link-local":  ambiguous,
	} {
		t.Run(name, func(t *testing.T) {
			if requireNeighborFlipOutcome(output, global, linkLocal, mac, network.LinkLocalFound) == nil {
				t.Fatalf("accepted unusable kernel input: %s", output)
			}
		})
	}
}

// TestRFC2545NeighborFlipForeignRoute requires the requested prefix and its
// complete pair, not a matching address detached from the subject route.
func TestRFC2545NeighborFlipForeignRoute(t *testing.T) {
	global := netip.MustParseAddr("fd00:1e::f")
	linkLocal := netip.MustParseAddr("fe80::f")
	const paired = `{"prefix":"2001:db8:5642::/48","paths":[{"nexthops":[{"scope":"global","ip":"fd00:1e::f"},{"scope":"link-local","ip":"fe80::f"}]}]}`
	const sole = `{"prefix":"2001:db8:5642::/48","paths":[{"nexthops":[{"scope":"global","ip":"fd00:1e::f"}]}]}`
	if err := requireNeighborFlipRoute(paired, neighborFlipSubject, global, linkLocal); err != nil {
		t.Fatal(err)
	}
	if err := requireNeighborFlipRoute(sole, neighborFlipSubject, global, netip.Addr{}); err != nil {
		t.Fatal(err)
	}
	for name, output := range map[string]string{
		"unanswered": "", "null": "null", "unrelated": `{}`,
		"wrong prefix": strings.Replace(paired, neighborFlipSubject, neighborFlipUniqueControl, 1),
		"wrong global": strings.Replace(paired, `fd00:1e::f`, `fd00:1e::2`, 1),
		"wrong local":  strings.Replace(paired, `fe80::f`, `fe80::99`, 1),
		"no pair":      sole,
		"no route":     `{"prefix":"2001:db8:5642::/48","paths":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if requireNeighborFlipRoute(output, neighborFlipSubject, global, linkLocal) == nil {
				t.Fatalf("accepted an unrelated or incomplete foreign route: %s", output)
			}
		})
	}
	if requireNeighborFlipRoute(paired, neighborFlipSubject, global, netip.Addr{}) == nil {
		t.Fatal("the global-only baseline accepted a paired next hop")
	}
}

// TestRFC2545NeighborFlipRetentionPrerequisite refuses a remote observation
// without the daemon's exact sent route. A failure here is not a trigger red.
func TestRFC2545NeighborFlipRetentionPrerequisite(t *testing.T) {
	global := netip.MustParseAddr("fd00:1e::f")
	const peer = "fd00:1e::3"
	// The facts of the subject row captured by ed3f0b43's first native sent-RIB
	// query, in the row bgp-rib writes now: the core keys at the top, the
	// route's own facts and path attributes under `attributes` (showRow). The
	// other two native rows differ only in prefix.
	const route = `{"attributes":{"as-path":{"optional":false,"partial":false,"transitive":true,"value":[65001]},"direction":"sent","origin":{"optional":false,"partial":false,"transitive":true,"value":"igp"},"peer":"fd00:1e::3"},"family":"ipv6/unicast","next-hop":"fd00:1e::f","prefix":"2001:db8:5642::/48"}`
	// The document `show rib bgp | advertised | json` prints: the rows under
	// their envelope beside the chain that shaped them (decodeZePipedRows).
	sent := func(rows string) string { return zePipedRowsDocument(zeRIBRowsKey, zePipeAdvertised, rows) }
	answer := sent(`[` + route + `]`)
	if err := requireNeighborFlipRetained(answer, peer, global); err != nil {
		t.Fatal(err)
	}
	controls := strings.Replace(route, neighborFlipSubject, neighborFlipUniqueControl, 1) + `,` +
		strings.Replace(route, neighborFlipSubject, neighborFlipAmbigControl, 1)
	if err := requireNeighborFlipRetained(sent(`[`+controls+`,`+route+`]`), peer, global); err != nil {
		t.Fatalf("the native three-row census must retain exactly one subject: %v", err)
	}
	for name, output := range map[string]string{
		"empty":             "",
		"null":              "null",
		"null row":          sent(`[null]`),
		"malformed":         strings.TrimSuffix(answer, "}"),
		"no retained route": sent(`[]`),
		"only controls":     sent(`[` + controls + `]`),
		"bare array":        `[` + route + `]`,
		"received chain":    zePipedRowsDocument(zeRIBRowsKey, zePipeReceived, `[`+route+`]`),
		"another envelope":  zePipedRowsDocument(zePeerRowsKey, zePipeAdvertised, `[`+route+`]`),
		"wrong owner":       strings.Replace(answer, peer, "fd00:1e::4", 1),
		"received only":     strings.Replace(answer, `"sent"`, `"received"`, 1),
		"wrong family":      strings.Replace(answer, `ipv6/unicast`, `ipv4/unicast`, 1),
		"wrong prefix":      strings.Replace(answer, neighborFlipSubject, neighborFlipUniqueControl, 1),
		"wrong next hop":    strings.Replace(answer, `"next-hop":"fd00:1e::f"`, `"next-hop":"fd00:1e::99"`, 1),
		"missing owner":     strings.Replace(answer, `,"peer":"fd00:1e::3"`, "", 1),
		"missing next hop":  strings.Replace(answer, `"next-hop":"fd00:1e::f",`, "", 1),
		"unparseable hop":   strings.Replace(answer, `fd00:1e::f`, `not-an-address`, 1),
		"duplicate":         sent(`[` + route + `,` + route + `]`),
		"RPC envelope":      `{"routes":[` + route + `]}`,
		"wrong row type":    sent(`[42]`),
		"unrelated":         `{}`,
	} {
		t.Run(name, func(t *testing.T) {
			if requireNeighborFlipRetained(output, peer, global) == nil {
				t.Fatalf("accepted an unproven retained subject: %s", output)
			}
		})
	}
}

// neighborFlipObservationLab records the queried surface while retaining the
// shared fake lab's complete interface. It owns no process or background work.
type neighborFlipObservationLab struct {
	recordingLab
	peers    []string
	commands [][]string
}

func (lab *neighborFlipObservationLab) Query(ctx context.Context, peer string, command []string, environment []interoplab.EnvironmentVariable) (string, error) {
	lab.peers = append(lab.peers, peer)
	lab.commands = append(lab.commands, command)
	return lab.recordingLab.Query(ctx, peer, command, environment)
}

// TestRFC2545NeighborFlipWaitNeverResends proves the decisive wait remains a
// foreign observation even when it fails: no native API send can hide a gap.
func TestRFC2545NeighborFlipWaitNeverResends(t *testing.T) {
	for _, complete := range []bool{false, true} {
		t.Run(fmt.Sprint(complete), func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			output := `{"prefix":"2001:db8:5642::/48","paths":[{"nexthops":[{"scope":"global","ip":"fd00:1e::f"}]}]}`
			if complete {
				output = `{"prefix":"2001:db8:5642::/48","paths":[{"nexthops":[{"scope":"global","ip":"fd00:1e::f"},{"scope":"link-local","ip":"fe80::f"}]}]}`
			}
			lab := &neighborFlipObservationLab{output: output, afterQuery: cancel}
			err := waitNeighborFlipRoute(ctx, lab, neighborFlipSubject,
				netip.MustParseAddr("fd00:1e::f"), netip.MustParseAddr("fe80::f"))
			if (err == nil) != complete {
				t.Fatalf("foreign transition verdict = %v, want complete=%t", err, complete)
			}
			if !reflect.DeepEqual(lab.peers, []string{peerFRR}) {
				t.Fatalf("the wait queried %v; it must query FRR alone", lab.peers)
			}
			want := [][]string{{cmdVtysh, "-c", "show bgp ipv6 unicast " + neighborFlipSubject + " json"}}
			if !reflect.DeepEqual(lab.commands, want) {
				t.Fatalf("the wait ran %v, want exactly %v", lab.commands, want)
			}
		})
	}
}

// TestRFC2545NeighborFlipWaitFailureKeepsBothCauses ensures a validation
// failure remains inspectable without hiding the wait failure, and a nil
// optional verdict cannot erase cancellation or produce a nil-wrap diagnostic.
func TestRFC2545NeighborFlipWaitFailureKeepsBothCauses(t *testing.T) {
	verdict := errors.New("FRR still has the old next hop")
	combined := neighborFlipWaitFailure(context.DeadlineExceeded, verdict)
	if !errors.Is(combined, context.DeadlineExceeded) || !errors.Is(combined, verdict) {
		t.Fatalf("wait failure lost a cause: %v", combined)
	}
	unchanged := neighborFlipWaitFailure(context.Canceled, nil)
	require.Same(t, context.Canceled, unchanged, "nil verdict changed the wait failure")
}

// TestRFC2545NeighborFlipControlRefusesSubject protects the distinction
// between repeatable setup controls and the one-shot retained subject.
func TestRFC2545NeighborFlipControlRefusesSubject(t *testing.T) {
	lab := &recordingLab{}
	err := neighborFlipControl(t.Context(), lab, neighborFlipSubject,
		netip.MustParseAddr("fd00:1e::f"), netip.MustParseAddr("fe80::f"))
	if err == nil {
		t.Fatal("the repeated control admitted the subject prefix")
	}
	if lab.reads != 0 {
		t.Fatalf("the refused subject still ran %d commands", lab.reads)
	}
}

const (
	neighborFlipTestZeAddress  = "fd00:1e:0::2"
	neighborFlipTestEnhancedRR = `"enhancedRouteRefresh":"advertisedAndReceived"`
)

func neighborFlipFRRNeighborFixture(routeRefreshRecv string) string {
	return `{"` + neighborFlipTestZeAddress + `":{` +
		`"bgpState":"Established",` +
		`"neighborCapabilities":{` +
		neighborFlipTestEnhancedRR + `,` +
		`"multiprotocolExtensions":{"ipv6Unicast":{"advertisedAndReceived":true}},` +
		`"gracefulRestart":"advertisedAndReceived",` +
		`"addressFamiliesByPeer":{"ipv6Unicast":{}}` +
		`},` +
		`"gracefulRestartInfo":{"endOfRibRecv":{"ipv6Unicast":true}},` +
		`"messageStats":{"updatesRecv":3,"routeRefreshSent":0,"routeRefreshRecv":` + routeRefreshRecv + `}` +
		`}}`
}

// VALIDATES: requireNeighborFlipRefreshCapabilities accepts valid FRR 10.7.1
// neighbor JSON and returns messageStats.routeRefreshRecv, while refusing any
// missing or one-sided capability, missing GR IPv6 family, unreceived EoR,
// missing counter, wrong neighbor key, or invalid JSON.
// PREVENTS: evaluating post-refresh control routes when FRR's per-family nsf
// flag is clear or BoRR would be ignored before End-of-RIB.
func TestRFC2545NeighborFlipRefreshCapabilities(t *testing.T) {
	validZero := neighborFlipFRRNeighborFixture("0")
	gotZero, err := requireNeighborFlipRefreshCapabilities(validZero, neighborFlipTestZeAddress)
	require.NoError(t, err)
	require.Equal(t, uint64(0), gotZero)

	validFour := neighborFlipFRRNeighborFixture("4")
	gotFour, err := requireNeighborFlipRefreshCapabilities(validFour, neighborFlipTestZeAddress)
	require.NoError(t, err)
	require.Equal(t, uint64(4), gotFour)

	for name, output := range map[string]string{
		"empty":                                  "",
		"null":                                   "null",
		"invalid JSON":                           `not JSON`,
		"wrong neighbor address":                 strings.Replace(validZero, neighborFlipTestZeAddress, "fd00:1e:0::9", 1),
		"missing neighborCapabilities":           `{"` + neighborFlipTestZeAddress + `":{"gracefulRestartInfo":{"endOfRibRecv":{"ipv6Unicast":true}},"messageStats":{"routeRefreshRecv":0}}}`,
		"missing enhancedRouteRefresh":           strings.Replace(validZero, neighborFlipTestEnhancedRR+",", "", 1),
		"one-sided enhancedRouteRefresh adv":     strings.Replace(validZero, neighborFlipTestEnhancedRR, `"enhancedRouteRefresh":"advertised"`, 1),
		"one-sided enhancedRouteRefresh rcv":     strings.Replace(validZero, neighborFlipTestEnhancedRR, `"enhancedRouteRefresh":"received"`, 1),
		"missing multiprotocol ipv6Unicast":      strings.Replace(validZero, `"ipv6Unicast":{"advertisedAndReceived":true}`, `"ipv4Unicast":{"advertisedAndReceived":true}`, 1),
		"null multiprotocol ipv6Unicast":         strings.Replace(validZero, `"ipv6Unicast":{"advertisedAndReceived":true}`, `"ipv6Unicast":null`, 1),
		"multiprotocol ipv6Unicast false":        strings.Replace(validZero, `"advertisedAndReceived":true`, `"advertisedAndReceived":false`, 1),
		"multiprotocol ipv6Unicast omitted flag": strings.Replace(validZero, `"advertisedAndReceived":true`, `"advertised":true`, 1),
		"missing gracefulRestart":                strings.Replace(validZero, `"gracefulRestart":"advertisedAndReceived",`, "", 1),
		"one-sided gracefulRestart adv":          strings.Replace(validZero, `"gracefulRestart":"advertisedAndReceived"`, `"gracefulRestart":"advertised"`, 1),
		"one-sided gracefulRestart rcv":          strings.Replace(validZero, `"gracefulRestart":"advertisedAndReceived"`, `"gracefulRestart":"received"`, 1),
		"missing addressFamiliesByPeer":          strings.Replace(validZero, `,"addressFamiliesByPeer":{"ipv6Unicast":{}}`, "", 1),
		"missing addressFamiliesByPeer ipv6":     strings.Replace(validZero, `"addressFamiliesByPeer":{"ipv6Unicast":{}}`, `"addressFamiliesByPeer":{"ipv4Unicast":{}}`, 1),
		"missing gracefulRestartInfo":            strings.Replace(validZero, `"gracefulRestartInfo":{"endOfRibRecv":{"ipv6Unicast":true}},`, "", 1),
		"missing endOfRibRecv ipv6Unicast":       strings.Replace(validZero, `"endOfRibRecv":{"ipv6Unicast":true}`, `"endOfRibRecv":{"ipv4Unicast":true}`, 1),
		"endOfRibRecv ipv6Unicast false":         strings.Replace(validZero, `"endOfRibRecv":{"ipv6Unicast":true}`, `"endOfRibRecv":{"ipv6Unicast":false}`, 1),
		"missing messageStats":                   strings.Replace(validZero, `,"messageStats":{"updatesRecv":3,"routeRefreshSent":0,"routeRefreshRecv":0}`, "", 1),
		"missing messageStats routeRefreshRecv":  strings.Replace(validZero, `,"routeRefreshRecv":0`, "", 1),
		"null messageStats routeRefreshRecv":     strings.Replace(validZero, `"routeRefreshRecv":0`, `"routeRefreshRecv":null`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := requireNeighborFlipRefreshCapabilities(output, neighborFlipTestZeAddress); err == nil {
				t.Fatalf("accepted invalid FRR neighbor JSON (%s): %s", name, output)
			}
		})
	}
}

// VALIDATES: requireNeighborFlipRefreshBracket requires routeRefreshRecv to
// advance by at least two messages (BoRR and EoRR) from the pre-flip baseline
// while keeping all capability and End-of-RIB preconditions intact.
// PREVENTS: reading FRR's control routes before EoRR triggers stale-path purge.
func TestRFC2545NeighborFlipRefreshBracket(t *testing.T) {
	for name, tc := range map[string]struct {
		before    uint64
		output    string
		wantError bool
	}{
		"no messages yet":          {before: 0, output: neighborFlipFRRNeighborFixture("0"), wantError: true},
		"only BoRR received":       {before: 0, output: neighborFlipFRRNeighborFixture("1"), wantError: true},
		"BoRR and EoRR from zero":  {before: 0, output: neighborFlipFRRNeighborFixture("2"), wantError: false},
		"BoRR and EoRR after two":  {before: 2, output: neighborFlipFRRNeighborFixture("4"), wantError: false},
		"more than two after two":  {before: 2, output: neighborFlipFRRNeighborFixture("5"), wantError: false},
		"only one after two":       {before: 2, output: neighborFlipFRRNeighborFixture("3"), wantError: true},
		"counter decreased":        {before: 2, output: neighborFlipFRRNeighborFixture("1"), wantError: true},
		"lost capability at EoRR":  {before: 0, output: strings.Replace(neighborFlipFRRNeighborFixture("2"), neighborFlipTestEnhancedRR, `"enhancedRouteRefresh":"advertised"`, 1), wantError: true},
		"missing routeRefreshRecv": {before: 0, output: strings.Replace(neighborFlipFRRNeighborFixture("2"), `,"routeRefreshRecv":2`, "", 1), wantError: true},
	} {
		t.Run(name, func(t *testing.T) {
			err := requireNeighborFlipRefreshBracket(tc.output, neighborFlipTestZeAddress, tc.before)
			if tc.wantError {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

// VALIDATES: waitNeighborFlipRefreshBracket queries FRR's neighbor JSON alone
// and never issues any Ze command during the read-only observation window.
// PREVENTS: a Ze command inside the bracket wait masking a missing refresh.
func TestRFC2545NeighborFlipWaitRefreshBracketNeverSendsZeCommand(t *testing.T) {
	for _, complete := range []bool{false, true} {
		t.Run(fmt.Sprint(complete), func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			output := neighborFlipFRRNeighborFixture("1")
			if complete {
				output = neighborFlipFRRNeighborFixture("2")
			}
			lab := &neighborFlipObservationLab{
				output:     output,
				afterQuery: cancel,
			}
			err := waitNeighborFlipRefreshBracket(ctx, lab, neighborFlipTestZeAddress, 0)
			if complete {
				require.NoError(t, err)
			}
			if !complete {
				require.Error(t, err)
			}
			require.Equal(t, []string{peerFRR}, lab.peers)
			want := [][]string{{cmdVtysh, "-c", "show bgp neighbors " + neighborFlipTestZeAddress + " json"}}
			require.Equal(t, want, lab.commands)
		})
	}
}
