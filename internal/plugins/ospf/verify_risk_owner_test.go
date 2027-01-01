package ospf

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/redistevents"
	ospfspf "github.com/ze-software/ze/internal/plugins/ospf/spf"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	"github.com/ze-software/ze/internal/test/sessionroute"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: a session in a network instance is judged by the OSPF config of that
// instance, whose `ospf` block can also go away, and a session in the default instance by
// the default one.
// PREVENTS: a warning about the wrong instance, and none about the right one.
func TestOSPFRiskJudgesTheSessionInstance(t *testing.T) {
	config := func(enabled bool) ospfConfig {
		return ospfConfig{present: true, Interfaces: []interfaceConfig{{Name: "eth0", Enabled: enabled}}}
	}
	running := ospfTransactionConfig{cfg: config(true), instances: map[string]ospfInstanceTxConfig{"mgmt": {cfg: config(true)}}}
	defaultChanged := ospfTransactionConfig{cfg: config(false), instances: running.instances}
	instanceChanged := ospfTransactionConfig{cfg: config(true), instances: map[string]ospfInstanceTxConfig{"mgmt": {cfg: config(false)}}}
	instanceGone := ospfTransactionConfig{cfg: config(true)}

	for _, test := range []struct {
		name      string
		vrf       string
		candidate *ospfTransactionConfig
		want      int
	}{
		{"session in the changed default instance", "", &defaultChanged, 1},
		{"session in an instance, default changed", "mgmt", &defaultChanged, 0},
		{"session in the changed instance", "mgmt", &instanceChanged, 1},
		{"session in the default instance, another changed", "", &instanceChanged, 0},
		{"block of the instance removed", "mgmt", &instanceGone, 1},
		{"instance with no OSPF", "other", &instanceChanged, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			origin := &rpc.VerifyOrigin{RemoteAddr: sessionroute.Remote, NetworkInstance: test.vrf, SessionRoute: &rpc.SessionRoute{
				EgressInterface: "eth0", VRF: test.vrf, RoutePrefix: sessionroute.Prefix, RouteProtocol: "ospf",
			}}
			if warnings := ospfSessionRiskWarnings(&running, test.candidate, origin); len(warnings) != test.want {
				t.Fatalf("warnings = %+v, want %d", warnings, test.want)
			}
		})
	}
}

// VALIDATES: AC-33: when the hub could not resolve the route, each active interface of
// the session's instance is judged, and the warning names the interface without calling
// it the egress interface. An area gives one warning for all of its interfaces. A passive
// interface, and a change that keeps the adjacency, give none.
// PREVENTS: a plain `commit now` that disables OSPF on the interface of the session with
// no warning, because nobody could tell which interface that is.
func TestOSPFRiskWithoutEgressJudgesEachInterface(t *testing.T) {
	backbone, branch := types.AreaID{}, types.AreaID{0, 0, 0, 1}
	config := func(change func(*ospfConfig)) ospfConfig {
		cfg := ospfConfig{
			present: true,
			Areas:   []areaConfig{{AreaID: backbone, AreaType: types.AreaTypeNormal}, {AreaID: branch, AreaType: types.AreaTypeNormal}},
			Interfaces: []interfaceConfig{
				{Name: "uplink", AreaID: branch, Enabled: true},
				{Name: "backup", AreaID: branch, Enabled: true},
				{Name: "customers", AreaID: branch, Enabled: true, Passive: true},
			},
		}
		change(&cfg)
		return cfg
	}
	backup := func(change func(*interfaceConfig)) func(*ospfConfig) {
		return func(cfg *ospfConfig) { change(&cfg.Interfaces[1]) }
	}
	unchanged := config(func(*ospfConfig) {})
	const aboutBackup, aboutBranch = "ospfv2/interface/backup", "ospfv2/area/0.0.0.1"

	for _, test := range []struct {
		name          string
		change        func(*ospfConfig)
		code, subject string // empty for a change that must not warn
	}{
		{"disabled", backup(func(i *interfaceConfig) { i.Enabled = false }), ospfWarnInterface, aboutBackup},
		{"removed", func(cfg *ospfConfig) { cfg.Interfaces = []interfaceConfig{cfg.Interfaces[0], cfg.Interfaces[2]} }, ospfWarnInterface, aboutBackup},
		{"made passive", backup(func(i *interfaceConfig) { i.Passive = true }), ospfWarnInterface, aboutBackup},
		{"moved to another area", backup(func(i *interfaceConfig) { i.AreaID = backbone }), ospfWarnArea, aboutBackup},
		{"hello interval", backup(func(i *interfaceConfig) { i.HelloInterval = 5 }), ospfWarnInterface, aboutBackup},
		{"area type", func(cfg *ospfConfig) { cfg.Areas[1].AreaType = types.AreaTypeStub }, ospfWarnArea, aboutBranch},
		{"area removed with its interfaces", func(cfg *ospfConfig) { cfg.Areas, cfg.Interfaces = cfg.Areas[:1], nil }, ospfWarnArea, aboutBranch},
		{"cost", backup(func(i *interfaceConfig) { i.Cost = 20 }), "", ""},
		{"passive interface disabled", func(cfg *ospfConfig) { cfg.Interfaces[2].Enabled = false }, "", ""},
		{"nothing", func(*ospfConfig) {}, "", ""},
	} {
		changed := config(test.change)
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
				running := ospfTransactionConfig{cfg: unchanged, instances: map[string]ospfInstanceTxConfig{"mgmt": {cfg: unchanged}}}
				here := ospfTransactionConfig{cfg: changed, instances: running.instances}
				elsewhere := ospfTransactionConfig{cfg: unchanged, instances: map[string]ospfInstanceTxConfig{"mgmt": {cfg: changed}}}
				if session.inVRF {
					here, elsewhere = elsewhere, here
				}
				if warnings := ospfSessionRiskWarnings(&running, &elsewhere, session.origin); len(warnings) != 0 {
					t.Fatalf("a change of another instance: warnings = %+v, want none", warnings)
				}
				warnings := ospfSessionRiskWarnings(&running, &here, session.origin)
				if test.code == "" {
					if len(warnings) != 0 {
						t.Fatalf("warnings = %+v, want none", warnings)
					}
					return
				}
				if len(warnings) != 1 {
					t.Fatalf("warnings = %+v, want one", warnings)
				}
				if warnings[0].Code != test.code || warnings[0].Subject != test.subject {
					t.Fatalf("warning = %+v, want code %q about %s", warnings[0], test.code, test.subject)
				}
				if strings.Contains(warnings[0].Message, "egress") {
					t.Fatalf("message = %q names an egress interface that nobody knows", warnings[0].Message)
				}
				if test.subject == aboutBackup && !strings.Contains(warnings[0].Message, "may carry the committing session") {
					t.Fatalf("message = %q, want that the interface may carry the session", warnings[0].Message)
				}
			})
		}
	}

	t.Run("each interface gives its own warning", func(t *testing.T) {
		running := ospfTransactionConfig{cfg: unchanged}
		candidate := ospfTransactionConfig{cfg: config(func(cfg *ospfConfig) { cfg.Interfaces = nil })}
		warnings := ospfSessionRiskWarnings(&running, &candidate, &rpc.VerifyOrigin{RemoteAddr: sessionroute.Remote})
		if len(warnings) != 2 {
			t.Fatalf("warnings = %+v, want one for uplink and one for backup", warnings)
		}
	})
}

// VALIDATES: the warning about a known egress interface keeps its words.
// PREVENTS: a warning that is less sure than what the hub resolved.
func TestOSPFRiskNamesTheKnownEgress(t *testing.T) {
	config := func(enabled bool) *ospfConfig {
		return &ospfConfig{present: true, Interfaces: []interfaceConfig{{Name: "uplink", Enabled: enabled}}}
	}
	origin := &rpc.VerifyOrigin{RemoteAddr: sessionroute.Remote, SessionRoute: &rpc.SessionRoute{EgressInterface: "uplink"}}
	warnings := ospfRiskWarnings(config(true), config(false), origin)
	const want = "removing or disabling OSPF on the session egress interface may drop the committing session route (egress uplink)"
	if len(warnings) != 1 || warnings[0].Message != want {
		t.Fatalf("warnings = %+v, want the message %q", warnings, want)
	}
}

// TestOSPFRiskFollowsRouteOwner starts from the data-plane answer, where the route
// carries the mark of the FIB writer. TestPluginRiskWarnings is given the name "ospf"
// by hand, which no lookup of a route Ze installed answers.
//
// VALIDATES: disabling OSPF on the interface that leads to the committing session is a
// risk when the Loc-RIB says OSPF owns the route and when nobody can tell, by the device
// name and by the configured name, and not when another protocol owns the route.
// PREVENTS: a plain `commit now` that cuts a remote operator off with no warning.
func TestOSPFRiskFollowsRouteOwner(t *testing.T) {
	config := func(name string, enabled bool) *ospfConfig {
		return &ospfConfig{present: true, Interfaces: []interfaceConfig{{Name: name, Enabled: enabled}}}
	}
	for _, test := range []struct {
		name   string
		source redistevents.ProtocolID
		iface  string
		want   int
	}{
		{"OSPF owns the route", ospfspf.ProtocolID(), "eth0", 1},
		{"OSPF owns the route of a named interface", ospfspf.ProtocolID(), "uplink", 1},
		{"nobody can tell the owner", redistevents.ProtocolUnspecified, "eth0", 1},
		{"another protocol owns the route", redistevents.RegisterProtocol("static"), "eth0", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			origin := sessionroute.Origin(t, sessionroute.Route{
				Source: test.source, Device: "eth0", NextHop: "192.0.2.2",
				Devices: map[string]string{"uplink": "eth0"},
			})
			warnings := ospfRiskWarnings(config(test.iface, true), config(test.iface, false), origin)
			if len(warnings) != test.want {
				t.Fatalf("warnings = %+v, want %d for the session route %+v", warnings, test.want, *origin.SessionRoute)
			}
			if test.want == 1 && warnings[0].Code != ospfWarnInterface {
				t.Fatalf("code = %q, want %q", warnings[0].Code, ospfWarnInterface)
			}
		})
	}
}
