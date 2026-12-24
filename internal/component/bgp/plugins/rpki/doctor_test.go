// Design: docs/features/ai-first.md -- the readiness check this plugin owns
// Detail: doctor.go -- checkRPKICacheServers and its registration

package rpki

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/yang"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

type cacheProbeCall struct {
	addr   string
	source string
}

// withCacheProbe stands in the TCP probe for one test and records every
// address and source it was asked about.
func withCacheProbe(t *testing.T, reachable bool) *[]cacheProbeCall {
	t.Helper()
	previous := rpkiTCPReachable
	var asked []cacheProbeCall
	rpkiTCPReachable = func(addr, source string, _ time.Duration) bool {
		asked = append(asked, cacheProbeCall{addr: addr, source: source})
		return reachable
	}
	t.Cleanup(func() { rpkiTCPReachable = previous })
	return &asked
}

// cacheServerTree builds a config with one RPKI cache at the given address,
// with a port leaf when port is not empty.
func cacheServerTree(addr, port string) *config.Tree {
	return cacheServerTreeWithSource(addr, port, "auto")
}

func cacheServerTreeWithSource(addr, port, source string) *config.Tree {
	tree := config.NewTree()
	rpki := tree.GetOrCreateContainer("bgp").GetOrCreateContainer("rpki")
	server := config.NewTree()
	server.Set("trusted-network", "true")
	if port != "" {
		server.Set("port", port)
	}
	if source != "" {
		server.Set("source-address", source)
	}
	rpki.AddListEntry("cache-server", addr, server)
	return tree
}

// TestCheckRPKICacheServersReportsUnreachableCaches drives the check over a
// cache that refuses the connection.
//
// VALIDATES: AC-10 external service reachability (RPKI). The diagnostic is a
// warning under doctor-rpki-unreachable, and the probe was given the address
// and the port the config names.
// PREVENTS: an RTR client that never synchronizes with nothing in the report
// to say why.
func TestCheckRPKICacheServersReportsUnreachableCaches(t *testing.T) {
	asked := withCacheProbe(t, false)

	diags := checkRPKICacheServers(diagnostic.DoctorCheckContext{Tree: cacheServerTree("192.0.2.1", "8282")})

	require.Len(t, diags, 1)
	assert.Equal(t, codeRPKIUnreachable, diags[0].Code)
	assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
	assert.Equal(t, []cacheProbeCall{{addr: "192.0.2.1:8282", source: "auto"}}, *asked)
}

// TestCheckRPKICacheServersProbesTheRTRDefaultPort drives a cache entry that
// names no port.
//
// VALIDATES: the probe goes to port 323, the port the plugin itself connects
// to for such an entry (rpki_config.go).
// PREVENTS: the check probing a port the plugin never uses, so its verdict
// says nothing about the session the daemon will open.
func TestCheckRPKICacheServersProbesTheRTRDefaultPort(t *testing.T) {
	asked := withCacheProbe(t, true)

	assert.Empty(t, checkRPKICacheServers(diagnostic.DoctorCheckContext{Tree: cacheServerTree("192.0.2.1", "")}))
	assert.Equal(t, []cacheProbeCall{{addr: "192.0.2.1:323", source: "auto"}}, *asked)
}

// TestCheckRPKICacheServersIsSilentWithoutCaches is the negative half.
//
// VALIDATES: no diagnostic for a config without an rpki block, without a bgp
// block, without a tree, and for one whose cache answers.
// PREVENTS: a warning on every box that runs no RTR client.
func TestCheckRPKICacheServersIsSilentWithoutCaches(t *testing.T) {
	asked := withCacheProbe(t, false)

	assert.Empty(t, checkRPKICacheServers(diagnostic.DoctorCheckContext{}))
	assert.Empty(t, checkRPKICacheServers(diagnostic.DoctorCheckContext{Tree: config.NewTree()}))
	noRPKI := config.NewTree()
	noRPKI.GetOrCreateContainer("bgp")
	assert.Empty(t, checkRPKICacheServers(diagnostic.DoctorCheckContext{Tree: noRPKI}))
	emptyRPKI := config.NewTree()
	emptyRPKI.GetOrCreateContainer("bgp").GetOrCreateContainer("rpki")
	assert.Empty(t, checkRPKICacheServers(diagnostic.DoctorCheckContext{Tree: emptyRPKI}))
	assert.Empty(t, *asked, "a config that names no cache probes nothing")

	rpkiTCPReachable = func(string, string, time.Duration) bool { return true }
	assert.Empty(t, checkRPKICacheServers(diagnostic.DoctorCheckContext{Tree: cacheServerTree("192.0.2.1", "323")}))
}

// TestDoctorProbeSource verifies AC-33 for RPKI cache servers: missing,
// invalid, unspecified, or family-mismatched source-address skips probing and
// reports doctor-service-not-started with the fix; a valid source probes with
// that exact address.
func TestDoctorProbeSource(t *testing.T) {
	for _, tc := range []struct {
		name   string
		addr   string
		source string
		want   []cacheProbeCall
		code   string
	}{
		{name: "missing", addr: "192.0.2.1", source: "", code: codeDoctorServiceNotStarted},
		{name: "unspecified", addr: "192.0.2.1", source: "0.0.0.0", code: codeDoctorServiceNotStarted},
		{name: "family mismatch", addr: "192.0.2.1", source: "2001:db8::1", code: codeDoctorServiceNotStarted},
		{name: "explicit", addr: "192.0.2.1", source: "192.0.2.10", want: []cacheProbeCall{{addr: "192.0.2.1:8282", source: "192.0.2.10"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asked := withCacheProbe(t, true)
			diags := checkRPKICacheServers(diagnostic.DoctorCheckContext{
				Tree: cacheServerTreeWithSource(tc.addr, "8282", tc.source),
			})
			assert.Equal(t, tc.want, *asked)
			if tc.code == "" {
				assert.Empty(t, diags)
				return
			}
			require.Len(t, diags, 1)
			assert.Equal(t, tc.code, diags[0].Code)
			assert.Equal(t, "set bgp rpki cache-server "+tc.addr+" source-address auto", diags[0].Fix)
		})
	}
}

// TestRPKIDoctorCheckRegistered asks the registry the doctor runner reads
// whether it holds this plugin's check, at the phase and order declared, and
// whether the code it emits resolves for `ze show diagnostic`.
//
// VALIDATES: the init() in register.go installed the check and the registry
// accepted it.
// PREVENTS: a check that `ze doctor` stopped running while its unit tests
// stayed green.
func TestRPKIDoctorCheckRegistered(t *testing.T) {
	var found *diagnostic.DoctorCheck
	checks := diagnostic.DoctorChecksForPhase(rpkiDoctorCheck.Phase)
	for i := range checks {
		if checks[i].Name == rpkiDoctorCheck.Name {
			found = &checks[i]
			break
		}
	}
	require.NotNilf(t, found, "doctor check %q is not registered for phase %q", rpkiDoctorCheck.Name, rpkiDoctorCheck.Phase)
	assert.Equal(t, rpkiDoctorCheck.Order, found.Order)
	assert.Equal(t, rpkiDoctorCheck.Component, found.Component)

	diagnostic.RegisterBuiltinCodes()
	assert.NotNil(t, diagnostic.Lookup(codeRPKIUnreachable), "diagnostic code is not registered")
}

type recordingRPKIIssuePublisher struct {
	mu     sync.Mutex
	raised []sdk.Issue
}

func (p *recordingRPKIIssuePublisher) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	p.mu.Lock()
	p.raised = append(p.raised, issue)
	p.mu.Unlock()
	return nil
}

func (p *recordingRPKIIssuePublisher) ClearIssue(_ context.Context, _, _ string) error {
	return nil
}

func (p *recordingRPKIIssuePublisher) issues() []sdk.Issue {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]sdk.Issue, len(p.raised))
	copy(out, p.raised)
	return out
}

func newTestRPKIIssueQueue(t *testing.T) (*recordingRPKIIssuePublisher, *issuequeue.Queue) {
	t.Helper()
	pub := &recordingRPKIIssuePublisher{}
	q := issuequeue.Start(pub)
	t.Cleanup(q.Stop)
	return pub, q
}

func captureRPKILogs(t *testing.T, level slog.Level) *bytes.Buffer {
	t.Helper()
	previous := logger()
	t.Cleanup(func() { setLogger(previous) })
	var buf bytes.Buffer
	setLogger(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: level})))
	return &buf
}

func mustCIDR(t *testing.T, cidr string) net.IPNet {
	t.Helper()
	_, ipnet, err := net.ParseCIDR(cidr)
	require.NoError(t, err)
	return *ipnet
}

// TestDoctorRuntimeRPKITableFull proves AC-61: overflowing any of the four RPKI
// tables (VRP cache, ASPA cache, ASPA route tracker, origin route tracker)
// emits SeverityError under doctor-rpki-table-full naming each table and its
// size, tags its Warn line, and returns clean once cleared.
//
// VALIDATES: AC-61 cap-hit reporting across all four tables and clean state.
// PREVENTS: silent dropping of VRPs, ASPA records, or revalidation routes at capacity.
func TestDoctorRuntimeRPKITableFull(t *testing.T) {
	logBuf := captureRPKILogs(t, slog.LevelWarn)

	rp := &rPKIPlugin{
		cache:         newROACache(),
		aspaCache:     newASPACache(),
		aspaTracker:   newASPATracker(),
		originTracker: newOriginTracker(),
	}
	rp.cache.maxEntries = 2
	rp.aspaCache.maxEntries = 2
	rp.aspaTracker.maxEntries = 2
	rp.originTracker.maxEntries = 2

	// Healthy before cap is exceeded.
	diags, err := rp.doctorCheck(rpkiRuntimeDoctorName)
	require.NoError(t, err)
	assert.Empty(t, diags)

	// Unknown check name is refused.
	_, err = rp.doctorCheck("bgp-rpki-unknown")
	require.Error(t, err)

	// Overflow VRP cache (2 limit, 3rd triggers overflow).
	rp.cache.Add(VRP{Prefix: mustCIDR(t, "192.0.2.0/24"), MaxLength: 24, ASN: 65001})
	rp.cache.Add(VRP{Prefix: mustCIDR(t, "198.51.100.0/24"), MaxLength: 24, ASN: 65002})
	rp.cache.Add(VRP{Prefix: mustCIDR(t, "203.0.113.0/24"), MaxLength: 24, ASN: 65003})

	// Overflow ASPA cache.
	rp.aspaCache.Set(65001, []uint32{65100})
	rp.aspaCache.Set(65002, []uint32{65100})
	rp.aspaCache.Set(65003, []uint32{65100})

	// Overflow ASPA route tracker.
	rp.aspaTracker.Track(trackedRoute{key: routeKey{peerAddr: "10.0.0.1", family: "ipv4/unicast", prefix: "192.0.2.0/24"}, path: []uint32{65001}})
	rp.aspaTracker.Track(trackedRoute{key: routeKey{peerAddr: "10.0.0.1", family: "ipv4/unicast", prefix: "198.51.100.0/24"}, path: []uint32{65002}})
	rp.aspaTracker.Track(trackedRoute{key: routeKey{peerAddr: "10.0.0.1", family: "ipv4/unicast", prefix: "203.0.113.0/24"}, path: []uint32{65003}})

	// Overflow origin route tracker.
	rp.originTracker.Track(routeKey{peerAddr: "10.0.0.1", family: "ipv4/unicast", prefix: "192.0.2.0/24"}, originRoute{originAS: 65001})
	rp.originTracker.Track(routeKey{peerAddr: "10.0.0.1", family: "ipv4/unicast", prefix: "198.51.100.0/24"}, originRoute{originAS: 65002})
	rp.originTracker.Track(routeKey{peerAddr: "10.0.0.1", family: "ipv4/unicast", prefix: "203.0.113.0/24"}, originRoute{originAS: 65003})

	assert.Equal(t, 4, strings.Count(logBuf.String(), "code="+codeDoctorRPKITableFull),
		"all four table overflow Warn lines must carry codeDoctorRPKITableFull")

	diags, err = rp.doctorCheck(rpkiRuntimeDoctorName)
	require.NoError(t, err)
	require.Len(t, diags, 4)

	wantTables := []string{"VRP cache", "ASPA cache", "ASPA route tracker", "origin route tracker"}
	for i, d := range diags {
		assert.Equal(t, codeDoctorRPKITableFull, d.Code)
		assert.NotNil(t, diagnostic.Lookup(d.Code))
		assert.Equal(t, string(diagnostic.SeverityError), d.Severity)
		assert.Contains(t, d.Message, wantTables[i])
		assert.Contains(t, d.Message, "size: 2")
		assert.NotEmpty(t, d.Fix)
		assert.NotContains(t, d.Fix, "\n")
	}

	// Clearing all four tables clears the runtime findings.
	rp.cache.Clear()
	rp.aspaCache.clear()
	rp.aspaTracker.clear()
	rp.originTracker.clear()
	diags, err = rp.doctorCheck(rpkiRuntimeDoctorName)
	require.NoError(t, err)
	assert.Empty(t, diags)
}

// TestDoctorCheckRPKIPeerConfigUnapplied proves AC-62: bgp-rpki-config is
// registered in the plugin registry and warns on an action override on a peer
// with no static remote IP or blackhole-exempt without a blackhole community.
//
// VALIDATES: AC-62 post-config doctor check registration, firing conditions,
// exact registered code, single-line Fix, and clean healthy config.
// PREVENTS: RPKI per-peer overrides being silently ignored.
func TestDoctorCheckRPKIPeerConfigUnapplied(t *testing.T) {
	found := false
	for _, check := range registry.PluginDoctorChecks() {
		if check.Name == rpkiConfigDoctorName {
			found = true
			assert.Equal(t, "bgp-rpki", check.PluginName)
			assert.Equal(t, rpc.DoctorPhasePostConfig, check.Phase)
			assert.Equal(t, []string{codeDoctorRPKIPeerConfigUnapplied, codeDoctorRPKIASPAAsTrans}, check.Codes)
		}
	}
	require.True(t, found, "bgp-rpki must register bgp-rpki-config post-config check")
	assert.NotNil(t, diagnostic.Lookup(codeDoctorRPKIPeerConfigUnapplied))

	// Healthy config: peer has static IP and blackhole community.
	// Build via config.Tree because the blackhole container YANG lives in bgp-rib
	// and bgp-rpki tests must not import another plugin package.
	healthyTree := config.NewTree()
	goodPeer := config.NewTree()
	goodPeer.GetOrCreateContainer("connection").GetOrCreateContainer("remote").Set("ip", "10.0.0.1")
	goodPeer.GetOrCreateContainer("session").GetOrCreateContainer("asn").Set("remote", "65001")
	goodPeer.GetOrCreateContainer("blackhole").Set("communities", "65535:666")
	goodRPKI := goodPeer.GetOrCreateContainer("rpki")
	goodRPKI.GetOrCreateContainer("action").Set("invalid", "reject")
	goodRPKI.Set("blackhole-exempt", "true")
	healthyTree.GetOrCreateContainer("bgp").AddListEntry("peer", "good", goodPeer)
	assert.Empty(t, checkRPKIPeerConfig(registry.DoctorCheckContext{Tree: healthyTree}))

	// Broken config: peer without static IP + peer with blackhole-exempt and no blackhole community.
	badTree := config.NewTree()
	bgpNode := badTree.GetOrCreateContainer("bgp")

	pNoIP := config.NewTree()
	pNoIP.GetOrCreateContainer("rpki").GetOrCreateContainer("action").Set("invalid", "reject")
	bgpNode.AddListEntry("peer", "no-ip-peer", pNoIP)

	pNoBH := config.NewTree()
	pNoBH.GetOrCreateContainer("connection").GetOrCreateContainer("remote").Set("ip", "10.0.0.2")
	pNoBH.GetOrCreateContainer("rpki").Set("blackhole-exempt", "true")
	bgpNode.AddListEntry("peer", "no-bh-peer", pNoBH)

	diags := checkRPKIPeerConfig(registry.DoctorCheckContext{Tree: badTree})
	require.Len(t, diags, 2)
	for _, d := range diags {
		assert.Equal(t, codeDoctorRPKIPeerConfigUnapplied, d.Code)
		assert.Equal(t, string(diagnostic.SeverityWarning), d.Severity)
		assert.NotEmpty(t, d.Fix)
		assert.NotContains(t, d.Fix, "\n")
	}
	assert.Contains(t, diags[0].Message, "no-bh-peer")
	assert.Contains(t, diags[0].Message, "rpki blackhole-exempt")
	assert.Contains(t, diags[1].Message, "no-ip-peer")
	assert.Contains(t, diags[1].Message, "rpki action invalid")
}

// TestDoctorCheckRPKIBlackholeAddressGroupAndParseError proves that
// bgp-rpki-config reads policy address-groups from the same pruned tree as BGP,
// recognizes default BLACKHOLE agreement from @group prefixes, warns when
// explicit none removes the last default agreement, and reports
// blackholecfg.Parse errors instead of discarding them.
//
// VALIDATES: bgp-rpki-config doctor resolution of blackhole @group prefixes,
// explicit none without default agreement, and blackholecfg parse error reporting.
// PREVENTS: rpki doctor silently discarding blackholecfg.Parse errors or
// failing to resolve @group authorizations.
func TestDoctorCheckRPKIBlackholeAddressGroupAndParseError(t *testing.T) {
	buildTree := func(groupCIDR []string, peerPrefixes []string) *config.Tree {
		tree := config.NewTree()
		if groupCIDR != nil {
			grp := config.NewTree()
			grp.SetSlice("cidr", groupCIDR)
			tree.GetOrCreateContainer("policy").AddListEntry("address-group", "victims", grp)
		}
		peer := config.NewTree()
		peer.GetOrCreateContainer("connection").GetOrCreateContainer("remote").Set("ip", "10.0.0.1")
		peer.GetOrCreateContainer("rpki").Set("blackhole-exempt", "true")
		peer.GetOrCreateContainer("blackhole").SetSlice("prefixes", peerPrefixes)
		tree.GetOrCreateContainer("bgp").AddListEntry("peer", "cust", peer)
		return tree
	}

	// Valid @victims implies default BLACKHOLE agreement -> clean.
	assert.Empty(t, checkRPKIPeerConfig(registry.DoctorCheckContext{
		Tree: buildTree([]string{"198.51.100.0/24"}, []string{"@victims"}),
	}))

	// Explicit none on @victims leaves no default agreement -> warns blackhole-exempt has no community.
	noneDiags := checkRPKIPeerConfig(registry.DoctorCheckContext{
		Tree: buildTree([]string{"none"}, []string{"@victims"}),
	})
	require.Len(t, noneDiags, 1)
	assert.Equal(t, codeDoctorRPKIPeerConfigUnapplied, noneDiags[0].Code)
	assert.Contains(t, noneDiags[0].Message, "without a blackhole community")

	// Parse error (@missing) reaches diagnostics instead of being silently discarded.
	errDiags := checkRPKIPeerConfig(registry.DoctorCheckContext{
		Tree: buildTree(nil, []string{"@missing"}),
	})
	require.Len(t, errDiags, 1)
	assert.Equal(t, codeDoctorRPKIPeerConfigUnapplied, errDiags[0].Code)
	assert.Contains(t, errDiags[0].Message, "could not parse RFC 7999 blackhole agreements")
	assert.Contains(t, errDiags[0].Message, "@missing")
	assert.Equal(t, fixRPKIConfigValidate, errDiags[0].Fix)
}

// TestDoctorCheckRPKIASPAAsTrans proves AC-63: bgp-rpki-config warns when a
// peer sets remote AS 23456 with asn4 disabled and global ASPA validation
// enabled, with Fix naming enabling asn4, and stays clean when asn4 is enabled
// or ASPA is disabled.
//
// VALIDATES: AC-63 post-config doctor check and aspa_verify Warn code tag.
// PREVENTS: silent ASPA Invalid marking on every route from an AS_TRANS peer.
func TestDoctorCheckRPKIASPAAsTrans(t *testing.T) {
	assert.NotNil(t, diagnostic.Lookup(codeDoctorRPKIASPAAsTrans))

	asTransTree, err := config.ParseTreeWithYANG(`
bgp {
    router-id 1.2.3.4;
    session { asn { local 65000 } }
    rpki {
        aspa { validation true; }
    }
    peer legacy {
        connection { remote { ip 10.0.0.9 } local { ip auto } }
        session {
            asn { remote 23456 }
            capability { asn4 disable; }
        }
    }
}
`, nil)
	require.NoError(t, err)

	diags := checkRPKIPeerConfig(registry.DoctorCheckContext{Tree: asTransTree})
	require.Len(t, diags, 1)
	assert.Equal(t, codeDoctorRPKIASPAAsTrans, diags[0].Code)
	assert.Equal(t, string(diagnostic.SeverityWarning), diags[0].Severity)
	assert.Contains(t, diags[0].Message, "legacy")
	assert.Contains(t, diags[0].Message, "23456")
	assert.Contains(t, diags[0].Message, "ASPA Invalid")
	assert.Equal(t, "set bgp peer legacy session capability asn4 enable", diags[0].Fix)
	assert.NotContains(t, diags[0].Fix, "\n")

	// Clean when asn4 is enabled.
	enabledTree, err := config.ParseTreeWithYANG(`
bgp {
    router-id 1.2.3.4;
    session { asn { local 65000 } }
    rpki {
        aspa { validation true; }
    }
    peer modern {
        connection { remote { ip 10.0.0.9 } local { ip auto } }
        session {
            asn { remote 23456 }
            capability { asn4 enable; }
        }
    }
}
`, nil)
	require.NoError(t, err)
	assert.Empty(t, checkRPKIPeerConfig(registry.DoctorCheckContext{Tree: enabledTree}))

	// Clean when ASPA validation is disabled.
	noASPATree, err := config.ParseTreeWithYANG(`
bgp {
    router-id 1.2.3.4;
    session { asn { local 65000 } }
    rpki {
        aspa { validation false; }
    }
    peer legacy {
        connection { remote { ip 10.0.0.9 } local { ip auto } }
        session {
            asn { remote 23456 }
            capability { asn4 disable; }
        }
    }
}
`, nil)
	require.NoError(t, err)
	assert.Empty(t, checkRPKIPeerConfig(registry.DoctorCheckContext{Tree: noASPATree}))

	// Runtime Warn line in aspa_verify.go carries codeDoctorRPKIASPAAsTrans.
	logBuf := captureRPKILogs(t, slog.LevelWarn)
	rp := &rPKIPlugin{}
	state := rp.verifyASPANeighbor(newASPANeighbor(23456, false), ASPAValid, []uint32{64496, 65010}, "10.0.0.9")
	assert.Equal(t, ASPAInvalid, state)
	assert.Contains(t, logBuf.String(), "code="+codeDoctorRPKIASPAAsTrans)
}

// TestDoctorRuntimeRPKICacheDown proves AC-64: when an active RTR session group
// has no cache in sync (never synced, serial expired, or latest refresh failed),
// runtimeDoctorCheck emits SeverityError under doctor-rpki-cache-down naming
// each cache, its retry time, and last sync; and stays clean once a cache syncs.
//
// VALIDATES: AC-64 runtime check for unsynced/stale/expired RTR cache groups.
// PREVENTS: an active RPKI router validating against empty or stale data unseen.
func TestDoctorRuntimeRPKICacheDown(t *testing.T) {
	assert.NotNil(t, diagnostic.Lookup(codeDoctorRPKICacheDown))

	stopCh := make(chan struct{})
	t.Cleanup(func() { close(stopCh) })

	cache := newROACache()
	aspa := newASPACache()
	lease := newRTRDataLease(cache, aspa, nil, nil)
	t.Cleanup(lease.stop)

	s1 := newRTRSession("192.0.2.1", 323, 1, "", cache, aspa, stopCh)
	s1.dataLease = lease
	s2 := newRTRSession("192.0.2.2", 324, 2, "", cache, aspa, stopCh)
	s2.dataLease = lease

	rp := &rPKIPlugin{
		cache:         cache,
		aspaCache:     aspa,
		aspaTracker:   newASPATracker(),
		originTracker: newOriginTracker(),
		dataLease:     lease,
		sessions:      []*RTRSession{s1, s2},
	}

	// Inactive (no caches active): clean.
	diags, err := rp.doctorCheck(rpkiRuntimeDoctorName)
	require.NoError(t, err)
	assert.Empty(t, diags)

	// Active with no synced cache: fires doctor-rpki-cache-down naming both caches.
	rp.active.Store(true)
	retry1 := time.Date(2026, 6, 1, 12, 10, 0, 0, time.UTC)
	s1.markSyncFailed(retry1)
	diags, err = rp.doctorCheck(rpkiRuntimeDoctorName)
	require.NoError(t, err)
	require.Len(t, diags, 1)
	assert.Equal(t, codeDoctorRPKICacheDown, diags[0].Code)
	assert.Equal(t, string(diagnostic.SeverityError), diags[0].Severity)
	assert.Contains(t, diags[0].Message, "192.0.2.1:323")
	assert.Contains(t, diags[0].Message, "192.0.2.2:324")
	assert.Contains(t, diags[0].Message, "last-sync: never")
	assert.Contains(t, diags[0].Message, retry1.Format(time.RFC3339))
	assert.Equal(t, fixShowRPKI, diags[0].Fix)
	assert.NotContains(t, diags[0].Fix, "\n")

	// Once s2 completes a sync, the group has a cache in sync -> clean!
	syncTime := time.Now().UTC().Truncate(time.Second)
	s2.startFullSync()
	_, err = s2.applyEndOfData(endOfDataParams{
		SerialNumber:    1,
		RefreshInterval: 3600,
		RetryInterval:   600,
		ExpireInterval:  7200,
	}, syncTime)
	require.NoError(t, err)

	diags, err = rp.doctorCheck(rpkiRuntimeDoctorName)
	require.NoError(t, err)
	assert.Empty(t, diags, "one synced non-stale cache in the group makes the group healthy")

	// If s2 later fails its refresh poll, its serial is stale -> fires with last-sync and retry time.
	retry2 := syncTime.Add(10 * time.Minute)
	s2.markSyncFailed(retry2)
	diags, err = rp.doctorCheck(rpkiRuntimeDoctorName)
	require.NoError(t, err)
	require.Len(t, diags, 1)
	assert.Equal(t, codeDoctorRPKICacheDown, diags[0].Code)
	assert.Contains(t, diags[0].Message, "last-sync: "+syncTime.Format(time.RFC3339))
	assert.Contains(t, diags[0].Message, "next-retry: "+retry2.Format(time.RFC3339))
}

// TestDoctorRPKICacheErrorReportRaisesEvent proves AC-65: non-fatal RTR Error
// Report PDUs keep the P0 "error-code" + "code" log line and raise a transient
// error event naming the cache and RTR error code.
//
// VALIDATES: AC-65 log tagging and RaiseIssue transient event delivery.
// PREVENTS: non-fatal RTR Error Reports being missed by show doctor.
func TestDoctorRPKICacheErrorReportRaisesEvent(t *testing.T) {
	assert.NotNil(t, diagnostic.Lookup(codeDoctorRPKICacheErrorReport))
	logBuf := captureRPKILogs(t, slog.LevelWarn)
	pub, q := newTestRPKIIssueQueue(t)

	s := newRTRSession("192.0.2.5", 323, 1, "", newROACache(), newASPACache(), make(chan struct{}))
	s.issues = q
	s.logNonFatalErrorReport(errNoDataAvail)
	q.Flush()

	logged := logBuf.String()
	assert.Contains(t, logged, "error-code=2")
	assert.Contains(t, logged, "code="+codeDoctorRPKICacheErrorReport)

	raised := pub.issues()
	require.Len(t, raised, 1)
	assert.Equal(t, rpc.ReportError, raised[0].Severity)
	assert.Equal(t, codeDoctorRPKICacheErrorReport, raised[0].Code)
	assert.Contains(t, raised[0].Message, "192.0.2.5:323")
	assert.Contains(t, raised[0].Message, "2")
	assert.Equal(t, fixShowRPKI, raised[0].Fix)
}

// TestDoctorRPKIVerdictUndeliveredRaisesEvent proves AC-67 on bgp-rpki: when
// EmitEvent or BatchValidate fails, the Warn line carries
// doctor-rpki-verdict-undelivered and a transient error event is raised stating
// the engine or subscribers miss validation state.
//
// VALIDATES: AC-67 log tagging and RaiseIssue for emit and batch-validate failures.
// PREVENTS: undelivered RPKI validation state going unseen in show doctor.
func TestDoctorRPKIVerdictUndeliveredRaisesEvent(t *testing.T) {
	assert.NotNil(t, diagnostic.Lookup(codeDoctorRPKIVerdictUndelivered))
	logBuf := captureRPKILogs(t, slog.LevelWarn)
	pub, q := newTestRPKIIssueQueue(t)

	rp, bridge := groupMemberPlugin(t)
	rp.issues = q
	bridge.SetEmitEvent(func(_, _, _, _, _ string) (int, error) {
		return 0, errors.New("event bus unavailable")
	})
	bridge.SetBatchValidate(func(_ []rpc.ValidationDecision) (*rpc.BatchValidateResult, error) {
		return nil, errors.New("adj-rib-in unreachable")
	})

	rp.emitRPKIEvent("192.0.2.1", "edge", 65001, 1, map[string]map[string]uint8{
		"ipv4/unicast": {"198.51.100.0/24": ValidationValid},
	}, false, aspaStateNone)

	rp.dispatchBatch([]validationRequest{{
		peerAddr: "192.0.2.1",
		family:   "ipv4/unicast",
		prefix:   "198.51.100.0/24",
		state:    ValidationValid,
	}})
	q.Flush()

	logged := logBuf.String()
	assert.Equal(t, 2, strings.Count(logged, "code="+codeDoctorRPKIVerdictUndelivered))

	raised := pub.issues()
	require.Len(t, raised, 2)
	for _, ev := range raised {
		assert.Equal(t, rpc.ReportError, ev.Severity)
		assert.Equal(t, codeDoctorRPKIVerdictUndelivered, ev.Code)
		assert.Equal(t, fixShowDoctor, ev.Fix)
	}
	assert.Contains(t, raised[0].Message, "subscribers miss validation state")
	assert.Contains(t, raised[1].Message, "engine misses validation state")
}

// TestDoctorRPKIInternalDefectsAndLogOnlyInfo proves AC-80, AC-82, and AC-83:
// engine-contract and panic-guard Warn lines carry doctor-internal-defect and
// raise transient error events, while log-only policy outputs log at Info.
//
// VALIDATES: AC-80, AC-82, AC-83.
// PREVENTS: log-only audit lines triggering doctor warnings, or internal defects
// bypassing doctor-internal-defect reporting.
func TestDoctorRPKIInternalDefectsAndLogOnlyInfo(t *testing.T) {
	pub, q := newTestRPKIIssueQueue(t)
	warnBuf := captureRPKILogs(t, slog.LevelWarn)

	// AC-80: invalid CIDR passed to ROACache.Validate.
	cache := newROACache()
	cache.issues = q
	assert.Equal(t, ValidationInvalid, cache.Validate("not-a-cidr", 65001))

	// AC-82: panic-guard reportInternalError with no PDU in flight.
	routerConn, peerConn := net.Pipe()
	t.Cleanup(func() {
		_ = routerConn.Close()
		_ = peerConn.Close()
	})
	s := newRTRSession("192.0.2.8", 323, 1, "", cache, newASPACache(), make(chan struct{}))
	s.issues = q
	s.reportInternalError(routerConn, pduInFlight{})
	q.Flush()

	assert.Equal(t, 2, strings.Count(warnBuf.String(), "code="+diagnostic.CodeDoctorInternalDefect))
	raised := pub.issues()
	require.Len(t, raised, 2)
	for _, ev := range raised {
		assert.Equal(t, rpc.ReportError, ev.Severity)
		assert.Equal(t, diagnostic.CodeDoctorInternalDefect, ev.Code)
	}

	// AC-83: log-only policy actions log at Info, NOT Warn.
	warnBuf.Reset()
	rp := &rPKIPlugin{cache: newROACache()}
	rp.originInvalidAction.Store(uint32(ASPAPolicyLogOnly))
	rp.originNotFoundAction.Store(uint32(ASPAPolicyLogOnly))
	rp.aspaInvalidAction.Store(uint32(ASPAPolicyLogOnly))
	rp.buildDecisions([]validationRequest{
		{peerAddr: "192.0.2.1", prefix: "198.51.100.0/24", state: ValidationInvalid, aspaState: ASPAInvalid},
		{peerAddr: "192.0.2.1", prefix: "203.0.113.0/24", state: ValidationNotFound, aspaState: aspaStateNone},
	})
	assert.Empty(t, warnBuf.String(), "AC-83: log-only policy output must not log at Warn")

	infoBuf := captureRPKILogs(t, slog.LevelInfo)
	rp.buildDecisions([]validationRequest{
		{peerAddr: "192.0.2.1", prefix: "198.51.100.0/24", state: ValidationInvalid, aspaState: ASPAInvalid},
		{peerAddr: "192.0.2.1", prefix: "203.0.113.0/24", state: ValidationNotFound, aspaState: aspaStateNone},
	})
	assert.Contains(t, infoBuf.String(), "Invalid origin retained under log-only policy")
	assert.Contains(t, infoBuf.String(), "NotFound origin retained under log-only policy")
	assert.Contains(t, infoBuf.String(), "ASPA log-only policy")
}
