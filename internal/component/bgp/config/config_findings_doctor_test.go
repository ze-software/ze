// Design: docs/architecture/doctor-and-health-checks.md -- BGP problems the configuration alone shows
// Related: config_findings_doctor.go -- the checks under test

package bgpconfig

import (
	"bytes"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// requireFixIsCommand holds AC-61: a finding's fix is a ze command or a set,
// delete or update path, never empty.
func requireFixIsCommand(t *testing.T, fix string) {
	t.Helper()
	require.NotEmpty(t, fix)
	for _, verb := range []string{"set ", "delete ", "update ", "ze "} {
		if strings.HasPrefix(fix, verb) {
			return
		}
	}
	t.Fatalf("fix %q is not a ze command or a set/delete path", fix)
}

// onePeerConfig is the smallest config the engine resolves, with one peer and
// the given session and family bodies.
func onePeerConfig(session, family string) string {
	return `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65001; } }
	peer peer1 {
		connection {
			remote { ip 10.0.0.2; }
			local { ip 10.0.0.1; }
		}
		session {
			` + session + `
			family { ipv4/unicast { ` + family + ` prefix { maximum 10000; } } }
		}
	}
}
`
}

// VALIDATES: `ze doctor` reports a family whose prefix limit data is over
// 180 days old under doctor-bgp-prefix-stale, naming peer, family and date,
// with the refresh command; fresh data is not reported (AC-18).
// MUTATION: doctorCheckBGPPrefixData returns nil.
func TestDoctorBGPPrefixStale(t *testing.T) {
	stale := strings.Replace(onePeerConfig("asn { remote 65002; }", ""), "maximum 10000;", "maximum 10000; updated 2020-01-01;", 1)
	findings := doctorCheckBGPPrefixData(diagnosticContext(parsedTree(t, stale)))
	require.Len(t, findings, 1)
	assert.Equal(t, reactor.CodeDoctorBGPPrefixStale, findings[0].Code)
	assert.Equal(t, diagnostic.SeverityWarning, findings[0].Severity)
	assert.Contains(t, findings[0].Message, "bgp peer peer1")
	assert.Contains(t, findings[0].Message, "ipv4/unicast")
	assert.Contains(t, findings[0].Message, "2020-01-01")
	assert.Equal(t, "update bgp peer 10.0.0.2 prefix", findings[0].Fix)
	requireFixIsCommand(t, findings[0].Fix)

	fresh := strings.Replace(onePeerConfig("asn { remote 65002; }", ""), "maximum 10000;",
		"maximum 10000; updated "+time.Now().Format(time.DateOnly)+";", 1)
	assert.Empty(t, doctorCheckBGPPrefixData(diagnosticContext(parsedTree(t, fresh))))
}

// VALIDATES: the config reader installed on the reactor reports exactly the
// stale family and default-originate condition that the saved checks found.
func TestSavedBGPDoctorFindingsMatchConfigPhase(t *testing.T) {
	content := onePeerConfig("asn { remote 65002; }", "default-originate true; default-originate-filter bad;")
	content = strings.Replace(content, "maximum 10000;", "maximum 10000; updated 2020-01-01;", 1)
	ctx := diagnosticContext(parsedTree(t, content))
	saved := savedBGPDoctorFindings(ctx)
	for _, check := range []diagnostic.DoctorCheckFunc{doctorCheckBGPPrefixData, doctorCheckBGPDefaultOriginate} {
		rows := check(ctx)
		require.Len(t, rows, 1)
		var matches int
		for _, finding := range saved {
			if finding.Code == rows[0].Code {
				matches++
				assert.Equal(t, rows[0].Fix, finding.Fix)
				assert.Equal(t, "ipv4/unicast", finding.Family)
			}
		}
		assert.Equal(t, 1, matches)
	}
	assert.Empty(t, savedBGPDoctorFindings(diagnostic.DoctorCheckContext{}))
}

// VALIDATES: a peer with no remote AS is an error under
// doctor-bgp-peer-incomplete naming the peer and the missing path, with the
// set of that path; `ip dynamic` on a peer names its delete; a complete peer
// is not reported (AC-20).
// MUTATION: doctorCheckBGPPeerComplete returns nil.
func TestDoctorBGPPeerIncomplete(t *testing.T) {
	findings := doctorCheckBGPPeerComplete(diagnosticContext(parsedTree(t, onePeerConfig("", ""))))
	require.Len(t, findings, 1)
	assert.Equal(t, reactor.CodeDoctorBGPPeerIncomplete, findings[0].Code)
	assert.Equal(t, diagnostic.SeverityError, findings[0].Severity)
	assert.Contains(t, findings[0].Message, "bgp peer peer1")
	assert.Contains(t, findings[0].Message, "session asn remote")
	assert.Equal(t, "set bgp peer peer1 session asn remote <value>", findings[0].Fix)
	requireFixIsCommand(t, findings[0].Fix)

	dynamic := strings.Replace(onePeerConfig("asn { remote 65002; }", ""), "ip 10.0.0.2;", "ip dynamic;", 1)
	findings = doctorCheckBGPPeerComplete(diagnosticContext(parsedTree(t, dynamic)))
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, "ip dynamic")
	assert.Equal(t, "delete bgp peer peer1 connection remote ip", findings[0].Fix)

	assert.Empty(t, doctorCheckBGPPeerComplete(diagnosticContext(parsedTree(t, onePeerConfig("asn { remote 65002; }", "")))))
}

// VALIDATES: the incomplete peer line the startup path logs is an Error under
// doctor-bgp-peer-incomplete with the set of the missing path (AC-20), and
// startup is still not refused.
// MUTATION: CheckRequiredFields logs at Warn again, or without its code.
func TestCheckRequiredFieldsLogsAtError(t *testing.T) {
	var sink bytes.Buffer
	prev := configLogger
	configLogger = func() *slog.Logger {
		return slog.New(slog.NewTextHandler(&sink, &slog.HandlerOptions{Level: slog.LevelError}))
	}
	t.Cleanup(func() { configLogger = prev })

	bgpTree, err := ResolveBGPTree(parsedTree(t, onePeerConfig("", "")))
	require.NoError(t, err)
	require.NoError(t, CheckRequiredFields(testSchema(t), bgpTree, configRootBGP), "an incomplete peer never refuses startup")

	line := sink.String()
	assert.Contains(t, line, "level=ERROR")
	assert.Contains(t, line, "incomplete peer definition")
	assert.Contains(t, line, "code="+reactor.CodeDoctorBGPPeerIncomplete)
	assert.Contains(t, line, `fix="set bgp peer peer1 session asn remote <value>"`)
}

// VALIDATES: a dynamic group whose members resolve no router-id is an error
// under doctor-bgp-dynamic-peer-refused naming the group, fix the set of the
// global router-id; with the router-id configured it is not (AC-21).
// MUTATION: doctorCheckBGPDynamicGroup returns nil.
func TestDoctorBGPDynamicGroupNoRouterID(t *testing.T) {
	const group = `
bgp {
	%s
	session { asn { local 65001; } }
	group ix {
		connection {
			remote { ip dynamic; connect false; range 10.0.0.0/8; }
			local { ip 10.0.0.1; accept true; }
		}
		session { family { ipv4/unicast { prefix { maximum 100; } } } }
	}
}
`
	findings := doctorCheckBGPDynamicGroup(diagnosticContext(parsedTree(t, fmt.Sprintf(group, ""))))
	require.Len(t, findings, 1)
	assert.Equal(t, reactor.CodeDoctorBGPDynamicPeerRefused, findings[0].Code)
	assert.Equal(t, diagnostic.SeverityError, findings[0].Severity)
	assert.Contains(t, findings[0].Message, "bgp group ix")
	assert.Contains(t, findings[0].Message, "router-id")
	assert.Equal(t, "set bgp router-id <address>", findings[0].Fix)
	requireFixIsCommand(t, findings[0].Fix)

	assert.Empty(t, doctorCheckBGPDynamicGroup(diagnosticContext(parsedTree(t, fmt.Sprintf(group, "router-id 1.2.3.4;")))))
}

// withBFDProfile adds a top-level bfd profile to a parsed tree, with auth when
// asked. It is added rather than parsed for the reason withBFDEngine gives.
func withBFDProfile(tree *config.Tree, name string, auth bool) *config.Tree {
	profile := config.NewTree()
	if auth {
		block := config.NewTree()
		block.Set("type", "meticulous-keyed-sha1")
		block.Set("key-id", "7")
		block.Set("secret-hex", "01020304") // secret-scan: allow -- synthetic BFD test key.
		profile.SetContainer("auth", block)
	}
	engine := config.NewTree()
	engine.AddListEntry("profile", name, profile)
	tree.SetContainer("bfd", engine)
	return tree
}

// bfdPeerConfig is one EBGP or IBGP peer with BFD through profile "edge".
func bfdPeerConfig(remoteAS string) string {
	return strings.Replace(onePeerConfig("asn { remote "+remoteAS+"; }", ""), "local { ip 10.0.0.1; }",
		"local { ip 10.0.0.1; }\n\t\t\tbfd { enabled true; profile edge; }", 1)
}

// VALIDATES: an EBGP peer BFD advises through a profile with no auth is a
// warning under doctor-bgp-bfd-ebgp-no-auth naming peer and profile, with the
// profile's auth set; with auth, or on an IBGP peer, it is not (AC-22).
// MUTATION: doctorCheckBGPBFDAuth returns nil.
func TestDoctorBGPBFDEBGPNoAuth(t *testing.T) {
	findings := doctorCheckBGPBFDAuth(diagnosticContext(withBFDProfile(parsedTree(t, bfdPeerConfig("65002")), "edge", false)))
	require.Len(t, findings, 1)
	assert.Equal(t, reactor.CodeDoctorBGPBFDEBGPNoAuth, findings[0].Code)
	assert.Equal(t, diagnostic.SeverityWarning, findings[0].Severity)
	assert.Contains(t, findings[0].Message, "bgp peer peer1")
	assert.Contains(t, findings[0].Message, "edge")
	assert.Equal(t, "set bfd profile edge auth type <peer-auth-type>\n"+
		"set bfd profile edge auth key-id <peer-key-id>\n"+
		"set bfd profile edge auth secret-hex <shared-key-hex>", findings[0].Fix)
	requireFixIsCommand(t, findings[0].Fix)

	assert.Empty(t, doctorCheckBGPBFDAuth(diagnosticContext(withBFDProfile(parsedTree(t, bfdPeerConfig("65002")), "edge", true))))
	assert.Empty(t, doctorCheckBGPBFDAuth(diagnosticContext(withBFDProfile(parsedTree(t, bfdPeerConfig("65001")), "edge", false))),
		"RFC 5882 Section 10.2 names EBGP: an IBGP peer is not reported")
}

// registerTestPlugin registers reg for the test and restores the registry after.
func registerTestPlugin(t *testing.T, reg *registry.Registration) {
	t.Helper()
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	reg.RunEngine = func(net.Conn) int { return 0 }
	reg.CLIHandler = func([]string) int { return 0 }
	require.NoError(t, registry.Register(*reg))
}

// VALIDATES: a default-originate filter that reads the raw UPDATE is an error
// under doctor-bgp-default-originate-not-sent naming peer, family and filter,
// with the set of the family's default-originate-filter; a filter reading
// route fields is not reported (AC-24).
// MUTATION: doctorCheckBGPDefaultOriginate returns nil.
func TestDoctorBGPDefaultOriginateShape(t *testing.T) {
	registerTestPlugin(t, &registry.Registration{
		Name: "gate-owner",
		Filters: []rpc.FilterDecl{
			{Name: "raw-gate", Direction: rpc.FilterBoth, Reads: []string{rpc.FilterFieldRaw}},
			{Name: "field-gate", Direction: rpc.FilterBoth},
		},
	})
	originate := func(filter string) string {
		return onePeerConfig("asn { remote 65002; }", "default-originate true; default-originate-filter "+filter+";")
	}
	findings := doctorCheckBGPDefaultOriginate(diagnosticContext(parsedTree(t, originate("gate-owner:raw-gate"))))
	require.Len(t, findings, 1)
	assert.Equal(t, reactor.CodeDoctorBGPDefaultOriginateNotSent, findings[0].Code)
	assert.Equal(t, diagnostic.SeverityError, findings[0].Severity)
	assert.Contains(t, findings[0].Message, "bgp peer peer1")
	assert.Contains(t, findings[0].Message, "ipv4/unicast")
	assert.Contains(t, findings[0].Message, "raw")
	assert.Equal(t, "set bgp peer peer1 session family ipv4/unicast default-originate-filter <plugin>:<filter>", findings[0].Fix)
	requireFixIsCommand(t, findings[0].Fix)

	assert.Empty(t, doctorCheckBGPDefaultOriginate(diagnosticContext(parsedTree(t, originate("gate-owner:field-gate")))))
}

// routeServerTree is an rs-fast-path peer beside a route-server endpoint
// whose registration relays on the fast path, with peerBus as the peer's own
// bus block.
func routeServerTree(t *testing.T, peerBus string) *config.Tree {
	t.Helper()
	tree, err := config.ParseTreeForValidation(`bus {
  endpoint relay-owner { internal relay-owner; }
 }
 bgp {
  router-id 192.0.2.254; session { asn { local 65000; } }
  peer client {
   connection { remote { ip 192.0.2.1; } local { ip 192.0.2.254; } }
   session { asn { remote 65001; } }
   behavior { rs-fast-path true; }
   filter { import { final accept; } export { final accept; } }
   ` + peerBus + `
  }
 }`)
	require.NoError(t, err)
	return tree
}

// VALIDATES: an rs-fast-path peer whose bus block lets the route server send
// it no UPDATE is a warning under doctor-bgp-route-server-not-attached naming
// the peer and the missing grant, with the bus grant that fixes it, through
// the reactor's own walk over the graph config validation compiles; the peer
// with no restricting bus block is not reported (AC-25, A-7).
// MUTATION: doctorCheckBGPRouteServerAttach returns nil, or the reactor walk
// stops reading the graph.
func TestDoctorBGPRouteServerAttach(t *testing.T) {
	registerTestRelay(t)
	tree := routeServerTree(t, "bus { receive { allow [ bgp:refresh ]; } }")
	cloned := tree.Clone()
	peers, groups, resolved, err := buildPeerPopulationsWithResolved(cloned)
	require.NoError(t, err)
	require.Len(t, peers, 1)
	require.True(t, peers[0].RSFastPath)
	_, err = compileBGPBusContext(cloned, peers, groups, resolved, nil)
	require.NoError(t, err)
	findings := doctorCheckBGPRouteServerAttach(diagnosticContext(tree))
	require.NotEmpty(t, findings)
	var receiveGap bool
	for _, finding := range findings {
		assert.Equal(t, reactor.CodeDoctorBGPRouteServerNotAttached, finding.Code)
		assert.Equal(t, diagnostic.SeverityWarning, finding.Severity)
		assert.Contains(t, finding.Message, "bgp peer client")
		requireFixIsCommand(t, finding.Fix)
		if finding.Fix == "set bgp peer client bus receive allow bgp:update" {
			receiveGap = true
		}
	}
	assert.True(t, receiveGap, "the receive allow-list that leaves bgp:update out is widened with it: %+v", findings)

	assert.Empty(t, doctorCheckBGPRouteServerAttach(diagnosticContext(routeServerTree(t, ""))))
}

func registerTestRelay(t *testing.T) {
	t.Helper()
	require.NoError(t, events.RegisterNamespace("bgp", "update", "state", "refresh"))
	registerTestPlugin(t, &registry.Registration{
		Name:               "relay-owner",
		RelaysOnRSFastPath: true,
		Sends:              []rpc.MessageSendDecl{{Message: "bgp:update"}},
		Receives: []rpc.MessageReceiveDecl{
			{Message: "bgp:update", Tags: []rpc.MessageTagDecl{{Name: events.TagDirection, Values: []string{events.DirectionReceived}}}},
			{Message: "bgp:state"},
		},
	})
}

// Applying the reported edits clears the grant failure. An allow-list gains
// only UPDATE, and a target restriction on other messages stays in force.
func TestRouteServerDoctorFixPreservesRestrictedBus(t *testing.T) {
	registerTestRelay(t)
	schema := testSchema(t)
	for _, tc := range []struct {
		block string
		want  string
	}{
		{"receive { allow none; }", "receive { allow bgp:update; message bgp:update { from /bus/endpoint/relay-owner; } }"},
		{"send { allow none; }", "send { allow bgp:update; message bgp:update { to /bus/endpoint/relay-owner; } }"},
		{"receive { allow bgp:refresh; }", "receive { allow [ bgp:refresh bgp:update ]; }"},
		{"receive { from none; }", "receive { from none; message bgp:update { from /bus/endpoint/relay-owner; } }"},
		{"send { to none; }", "send { to none; message bgp:update { to /bus/endpoint/relay-owner; } }"},
		{"send { allow none; to none; }", "send { allow bgp:update; to none; message bgp:update { to /bus/endpoint/relay-owner; } }"},
		{"receive { message bgp:update { from none; } }", "receive { message bgp:update { from /bus/endpoint/relay-owner; } }"},
		{"send { message bgp:update { to none; } }", "send { message bgp:update { to /bus/endpoint/relay-owner; } }"},
	} {
		t.Run(tc.block, func(t *testing.T) {
			tree := routeServerTree(t, "bus { "+tc.block+" }")
			findings := doctorCheckBGPRouteServerAttach(diagnosticContext(tree))
			require.Len(t, findings, 1)
			changed, err := config.NewSetParser(schema).Parse(config.SerializeSet(tree, schema) + "\n" + findings[0].Fix)
			require.NoError(t, err)
			want := routeServerTree(t, "bus { "+tc.want+" }")
			require.Equal(t, want.ToMap(), changed.ToMap())
			require.Empty(t, doctorCheckBGPRouteServerAttach(diagnosticContext(changed)))
			peers, groups, resolved, err := buildPeerPopulationsWithResolved(changed)
			require.NoError(t, err)
			_, err = compileBGPBusContext(changed, peers, groups, resolved, nil)
			require.NoError(t, err)
		})
	}
}

// A peer-specific repair must preserve the inherited grants and leave the
// group's policy intact for its other clients.
func TestRouteServerDoctorFixPreservesGroupGrants(t *testing.T) {
	registerTestRelay(t)
	tree := routeServerTree(t, "bus { receive { allow bgp:refresh; } }")
	bgp := tree.GetContainer("bgp")
	peer := bgp.RemoveListEntry("peer", "client")
	group := config.NewTree()
	group.SetContainer("bus", peer.RemoveContainer("bus"))
	group.AddListEntry("peer", "client", peer)
	bgp.AddListEntry("group", "ix", group)
	findings := doctorCheckBGPRouteServerAttach(diagnosticContext(tree))
	require.Len(t, findings, 1)
	schema := testSchema(t)
	changed, err := config.NewSetParser(schema).Parse(config.SerializeSet(tree, schema) + "\n" + findings[0].Fix)
	require.NoError(t, err)
	groupAfter := changed.GetContainer("bgp").GetList("group")["ix"]
	require.Equal(t, group.GetContainer("bus").ToMap(), groupAfter.GetContainer("bus").ToMap())
	peerAfter := groupAfter.GetList("peer")["client"]
	require.Equal(t, []string{"bgp:refresh", "bgp:update"}, peerAfter.GetContainer("bus").GetContainer("receive").GetSlice("allow"))
	require.Empty(t, doctorCheckBGPRouteServerAttach(diagnosticContext(changed)))
}

// VALIDATES: every check of config_findings_doctor.go reaches the post-config
// runner with exactly the code it reports (AC-61, the gate's declaration).
// MUTATION: a table entry is removed from bgpDoctorChecks.
func TestConfigFindingChecksRegistered(t *testing.T) {
	want := map[string]string{
		"bgp-prefix-data":         reactor.CodeDoctorBGPPrefixStale,
		"bgp-peer-complete":       reactor.CodeDoctorBGPPeerIncomplete,
		"bgp-dynamic-group":       reactor.CodeDoctorBGPDynamicPeerRefused,
		"bgp-bfd-auth":            reactor.CodeDoctorBGPBFDEBGPNoAuth,
		"bgp-default-originate":   reactor.CodeDoctorBGPDefaultOriginateNotSent,
		"bgp-route-server-attach": reactor.CodeDoctorBGPRouteServerNotAttached,
	}
	for _, check := range diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhasePostConfig) {
		code, ok := want[check.Name]
		if !ok {
			continue
		}
		assert.Equal(t, []string{code}, check.Codes, check.Name)
		delete(want, check.Name)
	}
	assert.Empty(t, want, "checks missing from the post-config registry")
}
