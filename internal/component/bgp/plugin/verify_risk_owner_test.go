package plugin

import (
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/retainedroutes"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/test/sessionroute"
	"github.com/ze-software/ze/pkg/plugin/rpc"

	// Registers ipv4/mpls-vpn, which the peer that gives an imported route carries.
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/vpn"
)

// riskPeer is one top-level peer of a configuration.
func riskPeer(name, address, description string) string {
	return `
	peer ` + name + ` {
		description ` + description + `;
		connection { local { ip auto; } remote { ip ` + address + `; } }
		session { asn { remote 65002; } }
	}`
}

// riskInstances has the BGP block with these peers in the default instance and in mgmt.
func riskInstances(peers string) string {
	block := `bgp { router-id 10.0.0.1; session { asn { local 65001; } }` + peers + ` }`
	return block + ` network { instance mgmt { table 1002; ` + block + ` } }`
}

// VALIDATES: a BGP config is judged only when its network instance is the one of the
// session, for the default instance and for a named one.
// PREVENTS: a warning about the peers of an instance that does not carry the session.
func TestBGPRiskJudgesTheSessionInstance(t *testing.T) {
	running := riskTrees(t, riskInstances(riskPeer("transit", "192.0.2.1", "old")))
	candidate := riskTrees(t, riskInstances(""))
	for _, test := range []struct {
		judged, session string
		want            int
	}{
		{"", "", 1},
		{"mgmt", "mgmt", 1},
		{"", "mgmt", 0},
		{"mgmt", "", 0},
	} {
		origin := &rpc.VerifyOrigin{RemoteAddr: sessionroute.Remote, NetworkInstance: test.session, SessionRoute: &rpc.SessionRoute{
			VRF: test.session, RoutePrefix: sessionroute.Prefix, RouteProtocol: "bgp", NextHop: "192.0.2.1",
		}}
		if warnings := checkBGPInstanceRiskWarnings(test.judged, running[test.judged], candidate[test.judged], origin); len(warnings) != test.want {
			t.Errorf("config of %q, session in %q: warnings = %+v, want %d", test.judged, test.session, warnings, test.want)
		}
	}
}

// VALIDATES: AC-33: when the hub could not resolve the route, each peer of the session's
// instance is judged. A change that keeps the routes of a peer gives no warning, and
// neither does a change of another instance.
// PREVENTS: a plain `commit now` that removes the peer of the session with no warning,
// because nobody could tell the next hop.
func TestBGPRiskWithoutRouteJudgesEachPeer(t *testing.T) {
	spare := riskPeer("spare", "192.0.2.8", "old")
	transit := riskPeer("transit", "192.0.2.1", "old")
	running := riskTrees(t, riskInstances(transit+spare+riskPeer("other", "192.0.2.9", "old")))
	removed := riskTrees(t, riskInstances(transit+spare))
	described := riskTrees(t, riskInstances(riskPeer("transit", "192.0.2.1", "new")+spare+riskPeer("other", "192.0.2.9", "new")))

	inDefault := &rpc.VerifyOrigin{RemoteAddr: sessionroute.Remote}
	inInstance := &rpc.VerifyOrigin{RemoteAddr: sessionroute.Remote, NetworkInstance: "mgmt", SessionRoute: &rpc.SessionRoute{VRF: "mgmt"}}
	for _, test := range []struct {
		name      string
		judged    string
		origin    *rpc.VerifyOrigin
		candidate map[string]map[string]any
		want      int
	}{
		{"peer removed", "", inDefault, removed, 1},
		{"peer removed in the instance of the session", "mgmt", inInstance, removed, 1},
		{"peer removed in another instance", "mgmt", inDefault, removed, 0},
		{"peer removed in the default instance", "", inInstance, removed, 0},
		{"description changed", "", inDefault, described, 0},
		{"description changed in the instance of the session", "mgmt", inInstance, described, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			warnings := checkBGPInstanceRiskWarnings(test.judged, running[test.judged], test.candidate[test.judged], test.origin)
			if len(warnings) != test.want {
				t.Fatalf("warnings = %+v, want %d", warnings, test.want)
			}
			if test.want == 0 {
				return
			}
			if warnings[0].Code != riskCodeBGPPeerRemoved || warnings[0].Subject != "peer other" {
				t.Fatalf("warning = %+v, want the removal of the peer other", warnings[0])
			}
			if want := "removes BGP peer other that may carry the session route"; warnings[0].Message != want {
				t.Fatalf("message = %q, want %q", warnings[0].Message, want)
			}
		})
	}
}

// TestBGPRiskFollowsRouteOwner starts from the data-plane answer, where the route
// carries the mark of the FIB writer and the next hop is the gateway it forwards to.
// TestPluginRiskWarnings is given the name "bgp" by hand, which no lookup of a route Ze
// installed answers.
//
// VALIDATES: removing the peer that gave the route to the committing session is a risk
// when the Loc-RIB says BGP owns the route and when nobody can tell, also when the
// gateway is no peer, and not when another protocol owns the route.
// PREVENTS: a plain `commit now` that cuts a remote operator off with no warning.
func TestBGPRiskFollowsRouteOwner(t *testing.T) {
	other := riskPeer("other", "192.0.2.9", "old")
	running := riskTrees(t, riskInstances(riskPeer("transit", "192.0.2.1", "old")+other))[""]
	candidate := riskTrees(t, riskInstances(other))[""]

	for _, test := range []struct {
		name    string
		source  redistevents.ProtocolID
		gateway string
		want    int
	}{
		{"BGP owns the route of the peer", retainedroutes.Source, "192.0.2.1", 1},
		{"BGP owns a route whose gateway is no peer", retainedroutes.Source, "192.0.2.254", 1},
		{"BGP owns the route of another peer", retainedroutes.Source, "192.0.2.9", 0},
		{"nobody can tell the owner", redistevents.ProtocolUnspecified, "192.0.2.1", 1},
		{"another protocol owns the route", redistevents.RegisterProtocol("static"), "192.0.2.1", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			origin := sessionroute.Origin(t, sessionroute.Route{Source: test.source, Device: "eth0", NextHop: test.gateway})
			warnings := checkBGPInstanceRiskWarnings("", running, candidate, origin)
			if len(warnings) != test.want {
				t.Fatalf("warnings = %+v, want %d for the session route %+v", warnings, test.want, *origin.SessionRoute)
			}
			if test.want == 1 && warnings[0].Code != riskCodeBGPPeerRemoved {
				t.Fatalf("code = %q, want %q", warnings[0].Code, riskCodeBGPPeerRemoved)
			}
		})
	}
}

// TestBGPRiskJudgesTheGiverOfAnImportedRoute puts the route of a session in the Loc-RIB
// of its network instance, as the import of a VPN route does.
//
// VALIDATES: AC-32: a default peer with a VPN address family is judged when the instance
// imported the route from the default one, and when nobody can tell. It is not judged for
// a route that a peer of the instance gave, and a peer without that family never is.
// PREVENTS: a plain `commit now` that removes the VPN peer of a session in an instance
// with no warning, and a warning about that peer for a session it does not carry.
func TestBGPRiskJudgesTheGiverOfAnImportedRoute(t *testing.T) {
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "mgmt", TableID: 1002}})
	if err != nil {
		t.Fatal(err)
	}
	previous := ni.GetRegistry()
	ni.SetRegistry(registry)
	t.Cleanup(func() { ni.SetRegistry(previous) })

	core := riskEdit(t, riskPeer("core", "192.0.2.7", "old"), "asn { remote 65002; }",
		"asn { remote 65001; } family { ipv4/mpls-vpn { prefix { maximum 1000; } } }")
	transit := riskPeer("transit", "192.0.2.1", "old")
	running := riskTrees(t, riskInstances(core+transit))[""]
	withoutCore := riskTrees(t, riskInstances(transit))[""]
	withoutTransit := riskTrees(t, riskInstances(core))[""]

	static := redistevents.RegisterProtocol("static")
	for _, test := range []struct {
		name      string
		installed bool
		path      locrib.Path
		protocol  string
		candidate map[string]any
		want      int
	}{
		{"VPN peer removed, route imported", true, locrib.Path{Source: retainedroutes.Source, NextHopTableID: ni.DefaultTableID}, "bgp", withoutCore, 1},
		{"VPN peer removed, nobody can tell the route", false, locrib.Path{}, "", withoutCore, 1},
		{"VPN peer removed, route of a peer of the instance", true, locrib.Path{Source: retainedroutes.Source}, "bgp", withoutCore, 0},
		{"VPN peer removed, static route", true, locrib.Path{Source: static}, "static", withoutCore, 0},
		{"other peer removed, route imported", true, locrib.Path{Source: retainedroutes.Source, NextHopTableID: ni.DefaultTableID}, "bgp", withoutTransit, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			if test.installed {
				rib, err := locrib.DefaultTables().Table(1002)
				if err != nil {
					t.Fatal(err)
				}
				prefix := netip.MustParsePrefix(sessionroute.Prefix)
				test.path.NextHop = netip.MustParseAddr("192.0.2.77")
				rib.Insert(family.IPv4Unicast, prefix, test.path)
				t.Cleanup(func() { rib.Remove(family.IPv4Unicast, prefix, test.path.Source, 0) })
			}
			origin := &rpc.VerifyOrigin{RemoteAddr: sessionroute.Remote, NetworkInstance: "mgmt", SessionRoute: &rpc.SessionRoute{
				VRF: "mgmt", RoutePrefix: sessionroute.Prefix, RouteProtocol: test.protocol, NextHop: "192.0.2.77",
			}}
			warnings := checkBGPInstanceRiskWarnings("", running, test.candidate, origin)
			if len(warnings) != test.want {
				t.Fatalf("warnings = %+v, want %d", warnings, test.want)
			}
			if test.want == 1 && warnings[0].Subject != "peer core" {
				t.Fatalf("warning = %+v, want the one about the peer core", warnings[0])
			}
		})
	}
}
