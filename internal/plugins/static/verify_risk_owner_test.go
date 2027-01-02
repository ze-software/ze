package static

import (
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/core/redistevents"
	staticevents "github.com/ze-software/ze/internal/plugins/static/events"
	"github.com/ze-software/ze/internal/test/sessionroute"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: AC-32 and AC-33: a static route of a network instance, as the parser of the
// configuration builds it, is judged for a session in that instance alone, when static
// owns the route and when the hub could not resolve it. The main table holds the same
// prefix, and is judged for a session in the default instance alone.
// PREVENTS: a plain `commit now` that changes the route of an operator in an instance
// with no warning, and a warning about the table of another instance.
func TestStaticRiskJudgesTheSessionInstance(t *testing.T) {
	const instance = "red"
	// config has the route to the session in the main table and in the instance.
	config := func(t *testing.T, mainGateway, instanceGateway string) []staticRoute {
		t.Helper()
		routes, err := parseInstanceStaticRoutes(instanceSection(instance, 1001,
			`"`+sessionroute.Prefix+`":{"next":{"hop":{"`+instanceGateway+`":{}}}}`))
		if err != nil {
			t.Fatal(err)
		}
		if len(routes) != 1 {
			t.Fatalf("routes = %+v, want the one of the instance", routes)
		}
		return append(routes, staticRoute{
			Prefix:   netip.MustParsePrefix(sessionroute.Prefix),
			Action:   actionForward,
			NextHops: []nextHop{{Address: netip.MustParseAddr(mainGateway)}},
		})
	}
	running := config(t, "192.0.2.2", "192.0.2.2")
	mainChanged := config(t, "192.0.2.99", "192.0.2.2")
	instanceChanged := config(t, "192.0.2.2", "192.0.2.99")

	for _, lookup := range []struct {
		name  string
		route rpc.SessionRoute
	}{
		{"static owns the route", rpc.SessionRoute{RoutePrefix: sessionroute.Prefix, RouteProtocol: staticevents.Namespace}},
		{"the hub resolved no route", rpc.SessionRoute{}},
	} {
		for _, test := range []struct {
			name      string
			session   string
			candidate []staticRoute
			want      int
		}{
			{"session in the changed instance", instance, instanceChanged, 1},
			{"session in the instance, main table changed", instance, mainChanged, 0},
			{"session in the instance, nothing changed", instance, running, 0},
			{"session in the default instance, main table changed", "", mainChanged, 1},
			{"session in the default instance, instance changed", "", instanceChanged, 0},
		} {
			t.Run(lookup.name+", "+test.name, func(t *testing.T) {
				route := lookup.route
				route.VRF = test.session
				origin := &rpc.VerifyOrigin{Surface: "ssh", RemoteAddr: sessionroute.Remote, NetworkInstance: test.session, SessionRoute: &route}
				warnings := checkStaticRiskWarnings(running, test.candidate, origin)
				if len(warnings) != test.want {
					t.Fatalf("warnings = %+v, want %d", warnings, test.want)
				}
				if test.want == 1 && warnings[0].Code != riskCodeStaticChanged {
					t.Fatalf("code = %q, want %q", warnings[0].Code, riskCodeStaticChanged)
				}
			})
		}
	}
}

// VALIDATES: AC-32: a new static route that covers the address of the session and is at
// least as specific as its route gives a warning, whatever protocol owns that route. When
// the route is unknown, each new route that covers the address does. No other new route
// gives one.
// PREVENTS: a plain `commit now` that sends the answers to the operator to another next
// hop with no warning, because static did not own the route before.
func TestStaticRiskWarnsOfANewRouteThatTakesOver(t *testing.T) {
	routes := func(t *testing.T, added, addedInInstance, addedInTable string) []staticRoute {
		t.Helper()
		route := func(prefix string) string {
			if prefix == "" {
				return ""
			}
			return "route " + prefix + " { next { hop 192.0.2.99 { } } }"
		}
		sections := buildStaticVerifySections(t, `
static { table default { route 203.0.113.0/24 { next { hop 192.0.2.2 { } } } `+route(added)+` } }
network { instance mgmt { table 1002; static { route 203.0.113.0/24 { next { hop 192.0.2.2 { } } } `+route(addedInInstance)+` } } }
routing { table mgmt { id 100; static { route 203.0.113.0/24 { next { hop 192.0.2.2 { } } } `+route(addedInTable)+` } } }
`)
		parsed, _, err := verifyCandidateStatic(sections)
		if err != nil {
			t.Fatal(err)
		}
		return parsed
	}
	running := routes(t, "", "", "")

	for _, test := range []struct {
		name                         string
		protocol, prefix, vrf        string
		inDefault, inInstance, named string
		want                         string
	}{
		{"more specific than the BGP route", "bgp", sessionroute.Prefix, "", sessionroute.Remote + "/32", "", "", sessionroute.Remote + "/32"},
		{"as specific as the BGP route", "bgp", sessionroute.Prefix, "", sessionroute.Prefix, "", "", sessionroute.Prefix},
		{"more specific than the static default route", "static", "0.0.0.0/0", "", sessionroute.Prefix, "", "", sessionroute.Prefix},
		{"the route of the session is unknown", "", "", "", "0.0.0.0/0", "", "", "0.0.0.0/0"},
		{"in the instance of the session", "bgp", sessionroute.Prefix, "mgmt", "", sessionroute.Prefix, "", sessionroute.Prefix},

		{"less specific", "bgp", sessionroute.Prefix, "", "198.51.0.0/16", "", "", ""},
		{"elsewhere", "bgp", sessionroute.Prefix, "", "192.168.0.0/24", "", "", ""},
		{"elsewhere, with a static session route", "static", "0.0.0.0/0", "", "192.168.0.0/24", "", "", ""},
		{"in another instance", "bgp", sessionroute.Prefix, "", "", sessionroute.Prefix, "", ""},
		{"in a routing table with the name of the instance", "bgp", sessionroute.Prefix, "mgmt", "", "", sessionroute.Prefix, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			origin := &rpc.VerifyOrigin{Surface: "ssh", RemoteAddr: sessionroute.Remote, NetworkInstance: test.vrf, SessionRoute: &rpc.SessionRoute{
				RouteProtocol: test.protocol, RoutePrefix: test.prefix, VRF: test.vrf,
			}}
			warnings := checkStaticRiskWarnings(running, routes(t, test.inDefault, test.inInstance, test.named), origin)
			if test.want == "" {
				if len(warnings) != 0 {
					t.Fatalf("warnings = %+v, want none", warnings)
				}
				return
			}
			if len(warnings) != 1 {
				t.Fatalf("warnings = %+v, want one", warnings)
			}
			if warnings[0].Code != riskCodeStaticAdded || warnings[0].Subject != test.want {
				t.Fatalf("warning = %+v, want %s for %s", warnings[0], riskCodeStaticAdded, test.want)
			}
		})
	}

	added := routes(t, sessionroute.Prefix, "", "")
	t.Run("first static routes of the running configuration", func(t *testing.T) {
		origin := &rpc.VerifyOrigin{Surface: "ssh", RemoteAddr: sessionroute.Remote}
		if warnings := checkStaticRiskWarnings(nil, added, origin); len(warnings) != 1 {
			t.Fatalf("warnings = %+v, want one", warnings)
		}
	})
	t.Run("session from the router itself", func(t *testing.T) {
		for _, origin := range []*rpc.VerifyOrigin{nil, {LocalVerified: true, RemoteAddr: sessionroute.Remote}, {RemoteAddr: "127.0.0.1"}} {
			if warnings := checkStaticRiskWarnings(running, routes(t, "0.0.0.0/0", "", ""), origin); len(warnings) != 0 {
				t.Fatalf("origin %+v: warnings = %+v, want none", origin, warnings)
			}
		}
	})
}

// TestStaticRiskFollowsRouteOwner starts from the data-plane answer, where the route
// carries the mark of the FIB writer. TestPluginRiskWarnings is given the name "static"
// by hand, which no lookup of a main-table route answers.
//
// VALIDATES: changing the next hop of the static route that leads to the committing
// session is a risk when the Loc-RIB says static owns it and when nobody can tell, and
// not when another protocol owns it.
// PREVENTS: a plain `commit now` that cuts a remote operator off with no warning.
func TestStaticRiskFollowsRouteOwner(t *testing.T) {
	route := func(gateway string) []staticRoute {
		return []staticRoute{{
			Prefix:   netip.MustParsePrefix(sessionroute.Prefix),
			Action:   actionForward,
			NextHops: []nextHop{{Address: netip.MustParseAddr(gateway)}},
		}}
	}
	for _, test := range []struct {
		name   string
		source redistevents.ProtocolID
		want   int
	}{
		{"static owns the route", staticevents.ProtocolID, 1},
		{"nobody can tell the owner", redistevents.ProtocolUnspecified, 1},
		{"another protocol owns the route", redistevents.RegisterProtocol("bgp"), 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			origin := sessionroute.Origin(t, sessionroute.Route{Source: test.source, Device: "eth0", NextHop: "192.0.2.2"})
			warnings := checkStaticRiskWarnings(route("192.0.2.2"), route("192.0.2.99"), origin)
			if len(warnings) != test.want {
				t.Fatalf("warnings = %+v, want %d for the session route %+v", warnings, test.want, *origin.SessionRoute)
			}
			if test.want == 1 && warnings[0].Severity != rpc.VerifyWarningSeverityRisk {
				t.Fatalf("severity = %q, want risk", warnings[0].Severity)
			}
		})
	}

	t.Run("the hub resolved no route, and the route stays", func(t *testing.T) {
		origin := &rpc.VerifyOrigin{Surface: "ssh", RemoteAddr: sessionroute.Remote}
		if warnings := checkStaticRiskWarnings(route("192.0.2.2"), route("192.0.2.2"), origin); len(warnings) != 0 {
			t.Fatalf("warnings = %+v, want none for a route that stays", warnings)
		}
	})

	t.Run("the hub resolved no route", func(t *testing.T) {
		origin := &rpc.VerifyOrigin{Surface: "ssh", RemoteAddr: sessionroute.Remote}
		if warnings := checkStaticRiskWarnings(route("192.0.2.2"), route("192.0.2.99"), origin); len(warnings) != 1 {
			t.Fatalf("warnings = %+v, want the risk judged by the address of the session", warnings)
		}
	})
}
