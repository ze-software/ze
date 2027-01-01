package plugin

import (
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/retainedroutes"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/test/sessionroute"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: a BGP config is judged only when its network instance is the one of the
// session, for the default instance and for a named one.
// PREVENTS: a warning about the peers of an instance that does not carry the session.
func TestBGPRiskJudgesTheSessionInstance(t *testing.T) {
	running := map[string]any{bgpKeyPeer: map[string]any{
		"transit": map[string]any{bgpKeyConnection: map[string]any{bgpKeyRemote: map[string]any{"ip": "192.0.2.1"}}},
	}}
	candidate := map[string]any{bgpKeyPeer: map[string]any{}}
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
		if warnings := checkBGPInstanceRiskWarnings(test.judged, running, candidate, origin); len(warnings) != test.want {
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
	peer := func(address, description string) map[string]any {
		return map[string]any{
			"description":    description,
			bgpKeyConnection: map[string]any{bgpKeyRemote: map[string]any{"ip": address}},
		}
	}
	peers := func(entries map[string]any) map[string]any { return map[string]any{bgpKeyPeer: entries} }
	running := peers(map[string]any{"transit": peer("192.0.2.1", "old"), "other": peer("192.0.2.9", "old")})
	removed := peers(map[string]any{"transit": peer("192.0.2.1", "old")})
	described := peers(map[string]any{"transit": peer("192.0.2.1", "new"), "other": peer("192.0.2.9", "new")})

	inDefault := &rpc.VerifyOrigin{RemoteAddr: sessionroute.Remote}
	inInstance := &rpc.VerifyOrigin{RemoteAddr: sessionroute.Remote, NetworkInstance: "mgmt", SessionRoute: &rpc.SessionRoute{VRF: "mgmt"}}
	for _, test := range []struct {
		name      string
		judged    string
		origin    *rpc.VerifyOrigin
		candidate map[string]any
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
			warnings := checkBGPInstanceRiskWarnings(test.judged, running, test.candidate, test.origin)
			if len(warnings) != test.want {
				t.Fatalf("warnings = %+v, want %d", warnings, test.want)
			}
			if test.want == 0 {
				return
			}
			if warnings[0].Code != riskCodeBGPPeerRemoved || warnings[0].Subject != "peer other" {
				t.Fatalf("warning = %+v, want the removal of the peer other", warnings[0])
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
	peer := func(address string) map[string]any {
		return map[string]any{bgpKeyConnection: map[string]any{bgpKeyRemote: map[string]any{"ip": address}}}
	}
	running := map[string]any{bgpKeyPeer: map[string]any{"transit": peer("192.0.2.1"), "other": peer("192.0.2.9")}}
	candidate := map[string]any{bgpKeyPeer: map[string]any{"other": peer("192.0.2.9")}}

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
			warnings := checkBGPRiskWarnings(running, candidate, origin)
			if len(warnings) != test.want {
				t.Fatalf("warnings = %+v, want %d for the session route %+v", warnings, test.want, *origin.SessionRoute)
			}
			if test.want == 1 && warnings[0].Code != riskCodeBGPPeerRemoved {
				t.Fatalf("code = %q, want %q", warnings[0].Code, riskCodeBGPPeerRemoved)
			}
		})
	}
}
