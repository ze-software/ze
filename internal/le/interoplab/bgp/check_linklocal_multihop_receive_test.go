// Design: docs/architecture/testing/interop.md -- the Link-Local-only multihop receive scenario.
// Related: check_linklocal_multihop_receive.go -- the predicates and the preparation judged here.
package bgp

import (
	"maps"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// linkLocalMultihopReceiveCheckerBranches drives the checker's predicates in both
// polarities.
//
// VALIDATES: the received rows answer one next hop per prefix of the injector, and
// the doctor finding must name that peer.
// PREVENTS: another peer's row, a line whose `received` scope never reached the
// daemon, or another peer's refusal passing for the injector's.
func linkLocalMultihopReceiveCheckerBranches(t *testing.T) {
	const (
		subjectOpen  = `{"prefix":"2001:db8:5701::/48","family":"ipv6/unicast","next-hop":"`
		subjectClose = `","hidden":true,"hidden-reason":"next-hop-unresolvable","attributes":{"peer":"10.255.0.9","direction":"received"}}`
		control      = `{"prefix":"2001:db8:5702::/48","family":"ipv6/unicast","next-hop":"2001:db8:9::9","hidden":true,"hidden-reason":"next-hop-unresolvable","attributes":{"peer":"10.255.0.9","direction":"received"}}`
		otherPeer    = `{"prefix":"2001:db8:5701::/48","family":"ipv6/unicast","next-hop":"2001:db8:9::9","hidden":false,"hidden-reason":null,"attributes":{"peer":"10.255.0.90","direction":"received"}}`
		linkLocal    = "fe80::9"
	)
	document := func(rows string) string {
		return `{"routes":[` + rows + `],"pipe":[{"op":"limit","arg":"protocol bgp"},{"op":"received"}]}`
	}
	for _, row := range []struct {
		name, output string
		want         map[string]string
	}{
		{"generation 1", document(subjectOpen + multihopReceiveGlobal + subjectClose), map[string]string{multihopReceiveSubject: multihopReceiveGlobal}},
		{"the Link-Local-only route kept", document(subjectOpen + linkLocal + subjectClose + "," + control), map[string]string{multihopReceiveSubject: linkLocal, multihopReceiveControl: multihopReceiveGlobal}},
		{"the Link-Local-only route refused", document(control), map[string]string{multihopReceiveControl: multihopReceiveGlobal}},
		{"another peer's row", document(otherPeer + "," + control), map[string]string{multihopReceiveControl: multihopReceiveGlobal}},
		{"no route", document(""), map[string]string{}},
	} {
		hops, err := receivedNextHops(row.output, injectMultihopLoopback)
		if err != nil {
			t.Fatalf("%s: %v", row.name, err)
		}
		if !maps.Equal(hops, row.want) {
			t.Errorf("%s: next hops %v, want %v", row.name, hops, row.want)
		}
	}
	for name, output := range map[string]string{
		"a line the received scope never shaped": `{"routes":[` + control + `],"pipe":[{"op":"limit","arg":"protocol bgp"}]}`,
		"a prefix held twice":                    document(control + "," + control),
		"a row with no next hop":                 document(subjectOpen + subjectClose),
		"no document":                            "not-json",
	} {
		if _, err := receivedNextHops(output, injectMultihopLoopback); err == nil {
			t.Errorf("%s was read as a measured answer", name)
		}
	}

	finding := func(code, peer string) string {
		return `{"diagnostics":[{"code":"` + code + `","severity":"warning","message":"BGP peer ` + peer + ` recorded 1 refusals. "}]}`
	}
	if err := requireReceivedRouteRefused(finding(receivedRouteRefusedCode, injectMultihopLoopback), injectMultihopLoopback); err != nil {
		t.Errorf("the injector's refusal was not read: %v", err)
	}
	for name, output := range map[string]string{
		"another peer's refusal": finding(receivedRouteRefusedCode, "10.255.0.90"),
		"another code":           finding("doctor-bgp-malformed-from-peer", injectMultihopLoopback),
		"no finding":             `{"diagnostics":[]}`,
		"no document":            "not-json",
	} {
		if err := requireReceivedRouteRefused(output, injectMultihopLoopback); err == nil {
			t.Errorf("%s passed for the injector's refusal", name)
		}
	}
}

// TestPrepareLinkLocalMultihopReceive prepares a scenario with an injector and one
// without.
//
// VALIDATES: the injector alone gets its session address, and the capability the
// kernel asks for to add it.
// PREVENTS: an address the container may not add, which would stop the injector,
// and a scenario without an injector passing silently.
func TestPrepareLinkLocalMultihopReceive(t *testing.T) {
	prepare, registered := peerPreparations[linkLocalMultihopReceiveScenario]
	if !registered {
		t.Fatalf("%s has no registered preparation", linkLocalMultihopReceiveScenario)
	}
	peers, err := prepare([]interoplab.PeerConfig{{Name: peerInject}, {Name: "ze"}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := "ip address add 10.255.0.9/32 dev lo\n"; peers[0].Prestart != want {
		t.Errorf("injector Prestart = %q, want %q", peers[0].Prestart, want)
	}
	if want := []string{capabilityNetAdmin}; !slices.Equal(peers[0].Capabilities, want) {
		t.Errorf("injector capabilities = %v, want %v", peers[0].Capabilities, want)
	}
	if peers[1].Prestart != "" {
		t.Errorf("ze Prestart = %q, want none", peers[1].Prestart)
	}
	if len(peers[1].Capabilities) != 0 {
		t.Errorf("ze capabilities = %v, want none added", peers[1].Capabilities)
	}
	if _, err := prepare([]interoplab.PeerConfig{{Name: "ze"}}, ""); err == nil {
		t.Error("a scenario with no injector was prepared")
	}
}
