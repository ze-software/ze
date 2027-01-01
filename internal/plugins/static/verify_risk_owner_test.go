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
