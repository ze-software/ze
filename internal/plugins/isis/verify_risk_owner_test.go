package isis

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/plugins/isis/spf"
	"github.com/ze-software/ze/internal/plugins/isis/types"
	"github.com/ze-software/ze/internal/test/sessionroute"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: a session in a network instance is judged by the IS-IS config of that
// instance, whose `isis` block can also go away, and a session in the default instance by
// the default one.
// PREVENTS: a warning about the wrong instance, and none about the right one.
func TestISISRiskJudgesTheSessionInstance(t *testing.T) {
	net, err := types.ParseNET("49.0001.1920.0200.1001.00")
	if err != nil {
		t.Fatal(err)
	}
	config := func(enabled bool) Config {
		return Config{NETs: []types.NET{net}, Level: LevelL1L2, Interfaces: []InterfaceConfig{{Name: "eth0", Enabled: enabled, Level: LevelL1L2}}}
	}
	running := runtimeConfig{cfg: config(true), instances: map[string]vrfRuntimeConfig{"mgmt": {cfg: config(true)}}}
	defaultChanged := runtimeConfig{cfg: config(false), instances: running.instances}
	instanceChanged := runtimeConfig{cfg: config(true), instances: map[string]vrfRuntimeConfig{"mgmt": {cfg: config(false)}}}
	instanceGone := runtimeConfig{cfg: config(true)}

	for _, test := range []struct {
		name      string
		vrf       string
		candidate *runtimeConfig
		want      int
	}{
		{"session in the changed default instance", "", &defaultChanged, 1},
		{"session in an instance, default changed", "mgmt", &defaultChanged, 0},
		{"session in the changed instance", "mgmt", &instanceChanged, 1},
		{"session in the default instance, another changed", "", &instanceChanged, 0},
		{"block of the instance removed", "mgmt", &instanceGone, 1},
		{"instance with no IS-IS", "other", &instanceChanged, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			origin := &rpc.VerifyOrigin{RemoteAddr: sessionroute.Remote, NetworkInstance: test.vrf, SessionRoute: &rpc.SessionRoute{
				EgressInterface: "eth0", VRF: test.vrf, RoutePrefix: sessionroute.Prefix, RouteProtocol: "isis",
			}}
			if warnings := isisSessionRiskWarnings(&running, test.candidate, origin); len(warnings) != test.want {
				t.Fatalf("warnings = %+v, want %d", warnings, test.want)
			}
		})
	}
}

// VALIDATES: AC-33: when the hub could not resolve the route, each active circuit of the
// session's instance is judged, and the warning names the circuit without calling it the
// egress interface. A passive circuit, and a change that keeps the adjacency, give none.
// PREVENTS: a plain `commit now` that disables IS-IS on the interface of the session with
// no warning, because nobody could tell which interface that is.
func TestISISRiskWithoutEgressJudgesEachCircuit(t *testing.T) {
	net, err := types.ParseNET("49.0001.1920.0200.1001.00")
	if err != nil {
		t.Fatal(err)
	}
	// circuits answers the config with change applied to its circuits.
	circuits := func(change func([]InterfaceConfig) []InterfaceConfig) Config {
		cfg := Config{NETs: []types.NET{net}, Level: LevelL1L2, Interfaces: []InterfaceConfig{
			{Name: "uplink", Enabled: true, Level: LevelL1L2, CircuitType: CircuitPointToPoint, AddressFamily: []string{"ipv4-unicast"}},
			{Name: "backup", Enabled: true, Level: LevelL1L2, CircuitType: CircuitPointToPoint, AddressFamily: []string{"ipv4-unicast"}},
			{Name: "customers", Enabled: true, Passive: true, Level: LevelL1L2},
		}}
		cfg.Interfaces = change(cfg.Interfaces)
		return cfg
	}
	edit := func(index int, change func(*InterfaceConfig)) func([]InterfaceConfig) []InterfaceConfig {
		return func(list []InterfaceConfig) []InterfaceConfig {
			change(&list[index])
			return list
		}
	}
	unchanged := circuits(edit(0, func(*InterfaceConfig) {}))

	for _, test := range []struct {
		name   string
		change func([]InterfaceConfig) []InterfaceConfig
		code   string // empty for a change that must not warn
	}{
		{"disabled", edit(1, func(c *InterfaceConfig) { c.Enabled = false }), isisWarnCircuit},
		{"removed", func(list []InterfaceConfig) []InterfaceConfig { return []InterfaceConfig{list[0], list[2]} }, isisWarnCircuit},
		{"made passive", edit(1, func(c *InterfaceConfig) { c.Passive = true }), isisWarnCircuit},
		{"level", edit(1, func(c *InterfaceConfig) { c.Level = LevelL2 }), isisWarnLevel},
		{"circuit type", edit(1, func(c *InterfaceConfig) { c.CircuitType = CircuitBroadcast }), isisWarnCircuit},
		{"metric", edit(1, func(c *InterfaceConfig) { c.Metric = 20 }), ""},
		{"passive circuit disabled", edit(2, func(c *InterfaceConfig) { c.Enabled = false }), ""},
		{"nothing", edit(0, func(*InterfaceConfig) {}), ""},
	} {
		changed := circuits(test.change)
		for _, session := range []struct {
			name   string
			origin *rpc.VerifyOrigin
			inVRF  bool
		}{
			{"default instance", &rpc.VerifyOrigin{RemoteAddr: sessionroute.Remote}, false},
			{"named instance", &rpc.VerifyOrigin{
				RemoteAddr: sessionroute.Remote, NetworkInstance: "mgmt", SessionRoute: &rpc.SessionRoute{VRF: "mgmt"},
			}, true},
		} {
			t.Run(test.name+", "+session.name, func(t *testing.T) {
				running := runtimeConfig{cfg: unchanged, instances: map[string]vrfRuntimeConfig{"mgmt": {cfg: unchanged}}}
				here := runtimeConfig{cfg: changed, instances: running.instances}
				elsewhere := runtimeConfig{cfg: unchanged, instances: map[string]vrfRuntimeConfig{"mgmt": {cfg: changed}}}
				if session.inVRF {
					here, elsewhere = elsewhere, here
				}
				if warnings := isisSessionRiskWarnings(&running, &elsewhere, session.origin); len(warnings) != 0 {
					t.Fatalf("a change of another instance: warnings = %+v, want none", warnings)
				}
				warnings := isisSessionRiskWarnings(&running, &here, session.origin)
				if test.code == "" {
					if len(warnings) != 0 {
						t.Fatalf("warnings = %+v, want none", warnings)
					}
					return
				}
				if len(warnings) != 1 {
					t.Fatalf("warnings = %+v, want one", warnings)
				}
				if warnings[0].Code != test.code || warnings[0].Subject != "isis/interface/backup" {
					t.Fatalf("warning = %+v, want code %q about the circuit backup", warnings[0], test.code)
				}
				if !strings.Contains(warnings[0].Message, "may carry the committing session") || strings.Contains(warnings[0].Message, "egress") {
					t.Fatalf("message = %q, want that the interface may carry the session", warnings[0].Message)
				}
			})
		}
	}

	t.Run("each circuit gives its own warning", func(t *testing.T) {
		running := runtimeConfig{cfg: unchanged}
		candidate := runtimeConfig{cfg: circuits(func([]InterfaceConfig) []InterfaceConfig { return nil })}
		warnings := isisSessionRiskWarnings(&running, &candidate, &rpc.VerifyOrigin{RemoteAddr: sessionroute.Remote})
		if len(warnings) != 2 {
			t.Fatalf("warnings = %+v, want one for uplink and one for backup", warnings)
		}
	})
}

// VALIDATES: the warning about a known egress circuit keeps its words.
// PREVENTS: a warning that is less sure than what the hub resolved.
func TestISISRiskNamesTheKnownEgress(t *testing.T) {
	net, err := types.ParseNET("49.0001.1920.0200.1001.00")
	if err != nil {
		t.Fatal(err)
	}
	config := func(enabled bool) *Config {
		return &Config{NETs: []types.NET{net}, Level: LevelL1L2, Interfaces: []InterfaceConfig{{Name: "uplink", Enabled: enabled, Level: LevelL1L2}}}
	}
	origin := &rpc.VerifyOrigin{RemoteAddr: sessionroute.Remote, SessionRoute: &rpc.SessionRoute{EgressInterface: "uplink"}}
	warnings := isisRiskWarnings(config(true), config(false), origin)
	const want = "removing or disabling IS-IS on the session egress circuit may drop the committing session route (egress uplink)"
	if len(warnings) != 1 || warnings[0].Message != want {
		t.Fatalf("warnings = %+v, want the message %q", warnings, want)
	}
}

// TestISISRiskFollowsRouteOwner starts from the data-plane answer, where the route
// carries the mark of the FIB writer. TestPluginRiskWarnings is given the name "isis"
// by hand, which no lookup of a route Ze installed answers.
//
// VALIDATES: disabling IS-IS on the circuit that leads to the committing session is a
// risk when the Loc-RIB says IS-IS owns the route and when nobody can tell, by the
// device name and by the configured name, and not when another protocol owns the route.
// PREVENTS: a plain `commit now` that cuts a remote operator off with no warning.
func TestISISRiskFollowsRouteOwner(t *testing.T) {
	net, err := types.ParseNET("49.0001.1920.0200.1001.00")
	if err != nil {
		t.Fatal(err)
	}
	config := func(name string, enabled bool) *Config {
		return &Config{NETs: []types.NET{net}, Level: LevelL1L2, Interfaces: []InterfaceConfig{{Name: name, Enabled: enabled, Level: LevelL1L2}}}
	}
	for _, test := range []struct {
		name   string
		source redistevents.ProtocolID
		iface  string
		want   int
	}{
		{"IS-IS owns the route", spf.ProtocolID(), "eth0", 1},
		{"IS-IS owns the route of a named interface", spf.ProtocolID(), "uplink", 1},
		{"nobody can tell the owner", redistevents.ProtocolUnspecified, "eth0", 1},
		{"another protocol owns the route", redistevents.RegisterProtocol("static"), "eth0", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			origin := sessionroute.Origin(t, sessionroute.Route{
				Source: test.source, Device: "eth0", NextHop: "192.0.2.2",
				Devices: map[string]string{"uplink": "eth0"},
			})
			warnings := isisRiskWarnings(config(test.iface, true), config(test.iface, false), origin)
			if len(warnings) != test.want {
				t.Fatalf("warnings = %+v, want %d for the session route %+v", warnings, test.want, *origin.SessionRoute)
			}
			if test.want == 1 && warnings[0].Code != isisWarnCircuit {
				t.Fatalf("code = %q, want %q", warnings[0].Code, isisWarnCircuit)
			}
		})
	}
}
