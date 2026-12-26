// Design: docs/architecture/resolve.md -- daemon doctor-dns-no-server report and waiting-name tracking

package system

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/dnssource"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/report"
)

var testDNSNoServerOrigin = RegisterResolverOrigin("test-dns-no-server-dhcp", 55001)

func dnsNoServerWarnings() []report.Issue {
	var matched []report.Issue
	warnings := report.Warnings()
	for i := range warnings {
		if warnings[i].Code == CodeDoctorDNSNoServer {
			matched = append(matched, warnings[i])
		}
	}
	return matched
}

// TestDNSNoServerCodeAndCheckRegistered verifies doctor-dns-no-server is
// registered in diagnostic metadata, event codes, and the runtime doctor phase
// alone (never in config phases).
//
// VALIDATES: ze show diagnostic doctor-dns-no-server and show doctor both know
// doctor-dns-no-server, and local offline ze doctor never runs the runtime check.
// PREVENTS: unregistered doctor-dns-no-server code or running the daemon check
// over an empty local registry.
func TestDNSNoServerCodeAndCheckRegistered(t *testing.T) {
	diagnostic.RegisterBuiltinCodes()

	meta := diagnostic.Lookup(CodeDoctorDNSNoServer)
	require.NotNil(t, meta, "diagnostic code %s must be registered", CodeDoctorDNSNoServer)
	assert.Contains(t, meta.Examples, "ze show diagnostic doctor-dns-no-server")
	assert.True(t, slices.Contains(diagnostic.EventCodes(), CodeDoctorDNSNoServer),
		"%s must be registered as an event code", CodeDoctorDNSNoServer)

	found := false
	for _, check := range diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhaseRuntime) {
		if check.Name == dnsNoServerDoctorCheckName {
			found = true
			assert.Contains(t, check.Codes, CodeDoctorDNSNoServer)
		}
	}
	assert.True(t, found, "runtime doctor checks must include %s", dnsNoServerDoctorCheckName)

	for _, phase := range []diagnostic.DoctorCheckPhase{
		diagnostic.DoctorPhasePreConfig,
		diagnostic.DoctorPhaseMissingConfig,
		diagnostic.DoctorPhaseParsedConfig,
		diagnostic.DoctorPhasePostConfig,
	} {
		for _, check := range diagnostic.DoctorChecksForPhase(phase) {
			assert.NotEqual(t, dnsNoServerDoctorCheckName, check.Name,
				"%s must not run in config phase %s", dnsNoServerDoctorCheckName, phase)
		}
	}
}

// TestDaemonDNSStateAndNoServerReportAllFiveCases exercises all five daemon
// DaemonDNSState classifications, report-bus raising, show doctor findings,
// and automatic clearing once a usable server is selected (AC-4, AC-5, AC-25,
// AC-32).
//
// VALIDATES: AC-4, AC-5, AC-25, AC-32 -- exact cause, fix, report-bus warning,
// and automatic clear behavior across all 5 daemon DNS states.
// PREVENTS: a learned server clearing doctor-dns-no-server while configured
// name-servers lack source-address under first-usable, or stale findings after
// a usable DNS server arrives.
func TestDaemonDNSStateAndNoServerReportAllFiveCases(t *testing.T) {
	t.Run("case1_default_none_configured_or_learned_then_configured_clears", func(t *testing.T) {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		var r Resolvers
		r.SetReportNoServer(true)
		require.NoError(t, r.Prepare(nil, DefaultRouterDNSSource()))

		// Zero waiting names: no diagnostic and no report warning.
		_, ok := r.DNSNoServerDiagnostic()
		assert.False(t, ok)
		assert.Empty(t, dnsNoServerWarnings())

		refusal := r.RefuseNoServerLookup("radius.example.net")
		assert.Equal(t, "radius.example.net does not resolve: no DNS server is configured or learned", refusal.Problem())
		assert.Equal(t, "set system name-server 192.0.2.53 source-address auto", refusal.Fix())

		diag, ok := r.DNSNoServerDiagnostic()
		require.True(t, ok)
		assert.Equal(t, CodeDoctorDNSNoServer, diag.Code)
		assert.Contains(t, diag.Message, "no DNS server is configured or learned")
		assert.Contains(t, diag.Message, "radius.example.net")
		assert.Equal(t, "set system name-server 192.0.2.53 source-address auto", diag.Fix)

		warnings := dnsNoServerWarnings()
		require.Len(t, warnings, 1)
		assert.Equal(t, diag.Fix, warnings[0].Fix)
		assert.Contains(t, warnings[0].Message, "radius.example.net")

		// Committing a usable configured server clears waiting names and report (AC-5).
		require.NoError(t, r.Configure("", []NameServer{
			{Address: "198.51.100.53", SourceAddress: "auto"},
		}, DefaultRouterDNSSource()))
		_, ok = r.DNSNoServerDiagnostic()
		assert.False(t, ok)
		assert.Empty(t, dnsNoServerWarnings())
	})

	t.Run("case2_sourceless_configured_with_learned_stays_refused_until_source_set_ac25", func(t *testing.T) {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		var r Resolvers
		r.SetReportNoServer(true)
		sourceless := []NameServer{{Address: "198.51.100.53"}}
		require.NoError(t, r.Prepare(sourceless, DefaultRouterDNSSource()))

		refusal := r.RefuseNoServerLookup("radius.example.net")
		assert.Equal(t, "radius.example.net does not resolve: system name-server 198.51.100.53 states no source-address", refusal.Problem())
		assert.Equal(t, "set system name-server 198.51.100.53 source-address auto", refusal.Fix())

		// Learning a DHCP server under default first-usable MUST NOT clear
		// doctor-dns-no-server while the configured server states no source (AC-25).
		src := testDNSNoServerOrigin.Source("eth0", "0")
		require.NoError(t, r.SetLease(src, []string{"203.0.113.53"}, UntilWithdrawn))
		assert.Empty(t, r.Servers())

		state := r.DaemonDNSState(false)
		assert.True(t, state.UsesConfigured)
		assert.True(t, state.UsesReceived)
		assert.False(t, state.HasUsableConfigured)
		assert.Equal(t, "198.51.100.53", state.FirstSourcelessConfigured)
		assert.True(t, state.HasLearned)

		diag, ok := r.DNSNoServerDiagnostic()
		require.True(t, ok)
		assert.Contains(t, diag.Message, "system name-server 198.51.100.53 states no source-address")
		assert.Equal(t, "set system name-server 198.51.100.53 source-address auto", diag.Fix)
		assert.Len(t, dnsNoServerWarnings(), 1)

		// Switching dns-source to mode merge makes the learned server usable and clears.
		mergeList := routerList(t, dnssource.Written{
			Mode:    dnssource.ModeMerge,
			Sources: []dnssource.Class{dnssource.ClassConfigured, dnssource.ClassReceived},
		})
		require.NoError(t, r.Configure("", sourceless, mergeList))
		assert.Equal(t, []string{"203.0.113.53"}, r.Servers())
		_, ok = r.DNSNoServerDiagnostic()
		assert.False(t, ok)
		assert.Empty(t, dnsNoServerWarnings())

		// Back to default first-usable + sourceless, re-refuse, then fix source-address.
		require.NoError(t, r.Configure("", sourceless, DefaultRouterDNSSource()))
		require.Error(t, r.RefuseNoServerLookup("tacacs.example.net"))
		require.Len(t, dnsNoServerWarnings(), 1)

		require.NoError(t, r.Configure("", []NameServer{
			{Address: "198.51.100.53", SourceAddress: "auto"},
		}, DefaultRouterDNSSource()))
		_, ok = r.DNSNoServerDiagnostic()
		assert.False(t, ok)
		assert.Empty(t, dnsNoServerWarnings())
	})

	t.Run("case3_learned_only_with_usable_configured_ac32", func(t *testing.T) {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		learnedOnly := routerList(t, dnssource.Written{
			Sources: []dnssource.Class{dnssource.ClassReceived},
		})

		var r Resolvers
		r.SetReportNoServer(true)
		usable := []NameServer{{Address: "198.51.100.53", SourceAddress: "auto"}}
		require.NoError(t, r.Prepare(usable, learnedOnly))

		refusal := r.RefuseNoServerLookup("radius.example.net")
		assert.Equal(t, "radius.example.net does not resolve: system dns-source uses learned servers only, and none is learned", refusal.Problem())
		assert.Equal(t, "delete system dns-source", refusal.Fix())

		diag, ok := r.DNSNoServerDiagnostic()
		require.True(t, ok)
		assert.Equal(t, "delete system dns-source", diag.Fix)

		// Deleting system dns-source (restoring default) exposes the configured server and clears.
		require.NoError(t, r.Configure("", usable, DefaultRouterDNSSource()))
		_, ok = r.DNSNoServerDiagnostic()
		assert.False(t, ok)
		assert.Empty(t, dnsNoServerWarnings())
	})

	t.Run("case4_learned_only_without_usable_configured_ac32", func(t *testing.T) {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		learnedOnly := routerList(t, dnssource.Written{
			Sources: []dnssource.Class{dnssource.ClassReceived},
		})

		var r Resolvers
		r.SetReportNoServer(true)
		require.NoError(t, r.Prepare([]NameServer{{Address: "198.51.100.53"}}, learnedOnly))

		refusal := r.RefuseNoServerLookup("radius.example.net")
		assert.Equal(t, "delete system dns-source\n     set system name-server 198.51.100.53 source-address auto", refusal.Fix())

		// Without any configured server at all, the second line uses example 192.0.2.53.
		require.NoError(t, r.Configure("", nil, learnedOnly))
		diag, ok := r.DNSNoServerDiagnostic()
		require.True(t, ok)
		assert.Equal(t, "delete system dns-source\n     set system name-server 192.0.2.53 source-address auto", diag.Fix)
		warnings := dnsNoServerWarnings()
		require.Len(t, warnings, 1)
		assert.Equal(t, diag.Fix, warnings[0].Fix)

		// Learning a server clears the report automatically.
		src := testDNSNoServerOrigin.Source("eth0", "0")
		require.NoError(t, r.SetLease(src, []string{"203.0.113.53"}, UntilWithdrawn))
		_, ok = r.DNSNoServerDiagnostic()
		assert.False(t, ok)
		assert.Empty(t, dnsNoServerWarnings())
	})

	t.Run("case5_configured_only_none_configured", func(t *testing.T) {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		configuredOnly := routerList(t, dnssource.Written{
			Sources: []dnssource.Class{dnssource.ClassConfigured},
		})

		var r Resolvers
		r.SetReportNoServer(true)
		require.NoError(t, r.Prepare(nil, configuredOnly))

		refusal := r.RefuseNoServerLookup("ntp.example.net")
		assert.Equal(t, "ntp.example.net does not resolve: system dns-source uses configured servers only, and none is configured", refusal.Problem())
		assert.Equal(t, "set system name-server 192.0.2.53 source-address auto", refusal.Fix())

		diag, ok := r.DNSNoServerDiagnostic()
		require.True(t, ok)
		assert.Contains(t, diag.Message, "system dns-source uses configured servers only, and none is configured")
		assert.Equal(t, "set system name-server 192.0.2.53 source-address auto", diag.Fix)
	})
}

// TestDNSNoServerFleetFrozenFix proves AC-31: on a fleet-frozen managed
// device, both the lookup refusal and doctor-dns-no-server emit the 5-line
// (or 6-line) fleet leave/commit/rejoin fix, and switch cleanly to the normal
// fix once the device leaves the fleet.
//
// VALIDATES: AC-31 -- fleet-frozen managed device prints Section 5 5-line fix.
// PREVENTS: printing bare `set system name-server` lines that the fleet freeze
// refuses on a managed device.
func TestDNSNoServerFleetFrozenFix(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	var frozen atomic.Bool
	frozen.Store(true)

	var r Resolvers
	r.SetReportNoServer(true)
	r.SetFleetFrozenCheck(frozen.Load)
	require.NoError(t, r.Prepare(nil, DefaultRouterDNSSource()))

	wantFrozenFix := strings.Join([]string{
		"request fleet disable",
		"configure",
		"set system name-server 192.0.2.53 source-address auto",
		"commit now",
		"run request fleet enable",
	}, "\n     ")

	refusal := r.RefuseNoServerLookup("hub.example.net")
	assert.Equal(t, "hub.example.net does not resolve: no DNS server is configured or learned", refusal.Problem())
	assert.Contains(t, refusal.Why(), "This device follows a hub, so it refuses a local change until it leaves the fleet")
	assert.Equal(t, wantFrozenFix, refusal.Fix())

	diag, ok := r.DNSNoServerDiagnostic()
	require.True(t, ok)
	assert.Equal(t, wantFrozenFix, diag.Fix)
	assert.Contains(t, diag.Message, "hub.example.net")

	warnings := dnsNoServerWarnings()
	require.Len(t, warnings, 1)
	assert.Equal(t, wantFrozenFix, warnings[0].Fix)
	assert.Equal(t, true, warnings[0].Detail["fleet-frozen"])

	// Once the operator leaves the fleet, the fix updates dynamically.
	frozen.Store(false)
	diag, ok = r.DNSNoServerDiagnostic()
	require.True(t, ok)
	assert.Equal(t, "set system name-server 192.0.2.53 source-address auto", diag.Fix)
}

// TestDNSNoServerWaitingNamesBoundary validates the spec Boundary Test for
// names listed in doctor-dns-no-server: 0 (no report), 16 (last valid, all
// listed), and 17+ (17th and later counted and not listed, deduplicated on
// repeat retries).
//
// VALIDATES: Boundary Test -- waiting names listed in doctor-dns-no-server is
// bounded to 0..16, with the 17th+ counted and not listed.
// PREVENTS: unbounded waiting-name lists exhausting memory or overflowing
// report.MessageMax, or omitting the overflow count.
func TestDNSNoServerWaitingNamesBoundary(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	var r Resolvers
	r.SetReportNoServer(true)
	require.NoError(t, r.Prepare(nil, DefaultRouterDNSSource()))

	// 0 waiting names.
	_, ok := r.DNSNoServerDiagnostic()
	assert.False(t, ok)
	assert.Empty(t, dnsNoServerWarnings())

	// 16 distinct waiting names (last valid without overflow).
	for i := 1; i <= maxWaitingDNSNames; i++ {
		name := fmt.Sprintf("host%02d.example.net", i)
		require.Error(t, r.RefuseNoServerLookup(name))
	}
	// Repeating an already-listed name adds nothing.
	require.Error(t, r.RefuseNoServerLookup("host01.example.net"))

	diag, ok := r.DNSNoServerDiagnostic()
	require.True(t, ok)
	for i := 1; i <= maxWaitingDNSNames; i++ {
		assert.Contains(t, diag.Message, fmt.Sprintf("host%02d.example.net", i))
	}
	assert.NotContains(t, diag.Message, "more)")

	warnings := dnsNoServerWarnings()
	require.Len(t, warnings, 1)
	assert.Equal(t, maxWaitingDNSNames, warnings[0].Detail["waiting-count"])
	assert.Equal(t, 0, warnings[0].Detail["waiting-extra"])

	// 17th distinct waiting name is counted, NOT listed.
	require.Error(t, r.RefuseNoServerLookup("host17.example.net"))
	// Repeating the 17th name does not inflate the count.
	require.Error(t, r.RefuseNoServerLookup("host17.example.net"))

	diag, ok = r.DNSNoServerDiagnostic()
	require.True(t, ok)
	assert.NotContains(t, diag.Message, "host17.example.net")
	assert.Contains(t, diag.Message, "(and 1 more)")

	warnings = dnsNoServerWarnings()
	require.Len(t, warnings, 1)
	assert.Equal(t, 17, warnings[0].Detail["waiting-count"])
	assert.Equal(t, 1, warnings[0].Detail["waiting-extra"])

	// 18th distinct waiting name increments the overflow count to 2.
	require.Error(t, r.RefuseNoServerLookup("host18.example.net"))
	diag, ok = r.DNSNoServerDiagnostic()
	require.True(t, ok)
	assert.NotContains(t, diag.Message, "host17.example.net")
	assert.NotContains(t, diag.Message, "host18.example.net")
	assert.Contains(t, diag.Message, "(and 2 more)")

	// Clear resets everything so a future failure starts clean from 1.
	r.ClearNoServerState()
	_, ok = r.DNSNoServerDiagnostic()
	assert.False(t, ok)
	assert.Empty(t, dnsNoServerWarnings())

	// Also verify DaemonDNSState uses network.ClassifyDaemonNoServer cleanly.
	spec := network.ClassifyDaemonNoServer(r.DaemonDNSState(false))
	assert.Equal(t, network.NoServerNoneConfiguredOrLearned, spec.Reason)
}

// VALIDATES: spec-names-never-through-resolv-conf AC-10 -- system.Resolvers
// preserves optional non-default ports supplied via --system-name-server /
// ze.system.name-server overrides in Snapshot().Router.ServerPorts, while
// leaving ServerPorts nil when only bare IPs are configured.
// PREVENTS: --system-name-server "127.0.0.1:5353 source-address auto" being
// dropped by Resolvers.Configure or silently losing port 5353.
func TestResolversPreservesConfiguredNameServerPorts(t *testing.T) {
	var r Resolvers
	require.NoError(t, r.Configure("", []NameServer{
		{Address: "127.0.0.1:5353", SourceAddress: "auto"},
		{Address: "[::1]:5354", SourceAddress: "auto"},
	}, DefaultRouterDNSSource()))

	snap := r.Snapshot()
	assert.Equal(t, []netip.Addr{
		netip.MustParseAddr("127.0.0.1"),
		netip.MustParseAddr("::1"),
	}, snap.Router.Servers)
	assert.Equal(t, []uint16{5353, 5354}, snap.Router.ServerPorts)
	assert.Equal(t, []string{"auto", "auto"}, snap.Router.ServerSources)

	// Bare IPs keep ServerPorts nil.
	require.NoError(t, r.Configure("", []NameServer{
		{Address: "192.0.2.53", SourceAddress: "auto"},
	}, DefaultRouterDNSSource()))
	snap = r.Snapshot()
	assert.Equal(t, []netip.Addr{netip.MustParseAddr("192.0.2.53")}, snap.Router.Servers)
	assert.Nil(t, snap.Router.ServerPorts)
}
