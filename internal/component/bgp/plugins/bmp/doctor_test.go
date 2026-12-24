// Design: docs/features/ai-first.md -- the readiness check this plugin owns
// Detail: doctor.go -- checkBMPCollectors and its registration

package bmp

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// withCollectorProbe stands in the TCP probe for one test and records every
// address and source address it was asked about.
func withCollectorProbe(t *testing.T, reachable bool) *[]string {
	t.Helper()
	previous := bmpTCPReachable
	var asked []string
	bmpTCPReachable = func(addr, _ string, _ time.Duration) bool {
		asked = append(asked, addr)
		return reachable
	}
	t.Cleanup(func() { bmpTCPReachable = previous })
	return &asked
}

// collectorTree builds a config with one BMP sender collector at the given
// address, with a port leaf when port is not empty and source-address auto.
func collectorTree(addr, port string) *config.Tree {
	tree := config.NewTree()
	sender := tree.GetOrCreateContainer("bgp").GetOrCreateContainer("bmp").GetOrCreateContainer("sender")
	collector := config.NewTree()
	collector.Set("address", addr)
	collector.Set("source-address", "auto")
	if port != "" {
		collector.Set("port", port)
	}
	sender.AddListEntry("collector", "c1", collector)
	return tree
}

// TestCheckBMPCollectorsReportsUnreachableCollectors drives the check over a
// collector that refuses the connection.
//
// VALIDATES: AC-10 external service reachability (BMP). The diagnostic is a
// warning under doctor-bmp-unreachable, and the probe was given the address
// and the port the config names.
// PREVENTS: a sender that never delivers a message with nothing in the report
// to say why.
func TestCheckBMPCollectorsReportsUnreachableCollectors(t *testing.T) {
	asked := withCollectorProbe(t, false)

	diags := checkBMPCollectors(diagnostic.DoctorCheckContext{Tree: collectorTree("192.0.2.10", "11019")})

	require.Len(t, diags, 1)
	assert.Equal(t, codeBMPUnreachable, diags[0].Code)
	assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
	assert.Equal(t, []string{"192.0.2.10:11019"}, *asked)
}

// TestCheckBMPCollectorsProbesTheSchemaDefaultPort drives a collector entry
// that names no port.
//
// VALIDATES: the probe goes to the port ze-bmp-conf.yang defaults the leaf to.
// PREVENTS: the check probing a port the sender never connects to, so its
// verdict says nothing about the session the daemon will open.
func TestCheckBMPCollectorsProbesTheSchemaDefaultPort(t *testing.T) {
	asked := withCollectorProbe(t, true)

	assert.Empty(t, checkBMPCollectors(diagnostic.DoctorCheckContext{Tree: collectorTree("192.0.2.10", "")}))
	assert.Equal(t, []string{"192.0.2.10:" + collectorDefaultPort}, *asked)
}

// TestCheckBMPCollectorsIsSilentWithoutCollectors is the negative half.
//
// VALIDATES: no diagnostic for a config without a sender block, without a bgp
// block, without a tree, for a collector that names no address, and for one
// that answers.
// PREVENTS: a warning on every box that runs no BMP sender.
func TestCheckBMPCollectorsIsSilentWithoutCollectors(t *testing.T) {
	asked := withCollectorProbe(t, false)

	assert.Empty(t, checkBMPCollectors(diagnostic.DoctorCheckContext{}))
	assert.Empty(t, checkBMPCollectors(diagnostic.DoctorCheckContext{Tree: config.NewTree()}))
	noSender := config.NewTree()
	noSender.GetOrCreateContainer("bgp").GetOrCreateContainer("bmp")
	assert.Empty(t, checkBMPCollectors(diagnostic.DoctorCheckContext{Tree: noSender}))
	assert.Empty(t, checkBMPCollectors(diagnostic.DoctorCheckContext{Tree: collectorTree("", "11019")}))
	assert.Empty(t, *asked, "a config that names no collector address probes nothing")

	bmpTCPReachable = func(string, string, time.Duration) bool { return true }
	assert.Empty(t, checkBMPCollectors(diagnostic.DoctorCheckContext{Tree: collectorTree("192.0.2.10", "11019")}))
}

// TestDoctorProbeSource verifies checkBMPCollectors forwards the collector's
// configured source-address to the probe, and reports a missing, unspecified,
// or wrong-family source without sending any probe.
//
// VALIDATES: AC-33 -- BMP doctor probe uses source-address and skips unusable entries.
// PREVENTS: probing from the OS default address or reporting missing source as unreachable.
func TestDoctorProbeSource(t *testing.T) {
	previous := bmpTCPReachable
	t.Cleanup(func() { bmpTCPReachable = previous })

	var gotAddr, gotSrc string
	bmpTCPReachable = func(addr, src string, _ time.Duration) bool {
		gotAddr, gotSrc = addr, src
		return true
	}

	tree := config.NewTree()
	sender := tree.GetOrCreateContainer("bgp").GetOrCreateContainer("bmp").GetOrCreateContainer("sender")
	c := config.NewTree()
	c.Set("address", "127.0.0.1")
	c.Set("port", "11019")
	c.Set("source-address", "127.0.0.1")
	sender.AddListEntry("collector", "c1", c)
	assert.Empty(t, checkBMPCollectors(diagnostic.DoctorCheckContext{Tree: tree}))
	assert.Equal(t, "127.0.0.1:11019", gotAddr)
	assert.Equal(t, "127.0.0.1", gotSrc)

	for _, tc := range []struct {
		name string
		src  string
	}{
		{name: "missing", src: ""},
		{name: "unspecified", src: "0.0.0.0"},
		{name: "family_mismatch", src: "2001:db8::1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			bmpTCPReachable = func(string, string, time.Duration) bool {
				called = true
				return true
			}
			bad := config.NewTree()
			s := bad.GetOrCreateContainer("bgp").GetOrCreateContainer("bmp").GetOrCreateContainer("sender")
			entry := config.NewTree()
			entry.Set("address", "192.0.2.10")
			if tc.src != "" {
				entry.Set("source-address", tc.src)
			}
			s.AddListEntry("collector", "c1", entry)

			diags := checkBMPCollectors(diagnostic.DoctorCheckContext{Tree: bad})
			assert.False(t, called, "probe must not run when source-address is unusable")
			require.Len(t, diags, 1)
			assert.Equal(t, codeDoctorServiceNotStarted, diags[0].Code)
			assert.Equal(t, "set bgp bmp sender collector c1 source-address auto", diags[0].Fix)
		})
	}
}

// TestBMPDoctorCheckRegistered asks the registry the doctor runner reads
// whether it holds this plugin's check, at the phase and order declared, and
// whether the code it emits resolves for `ze show diagnostic`.
//
// VALIDATES: the init() in register.go installed the check and the registry
// accepted it.
// PREVENTS: a check that `ze doctor` stopped running while its unit tests
// stayed green.
func TestBMPDoctorCheckRegistered(t *testing.T) {
	var found *diagnostic.DoctorCheck
	checks := diagnostic.DoctorChecksForPhase(bmpDoctorCheck.Phase)
	for i := range checks {
		if checks[i].Name == bmpDoctorCheck.Name {
			found = &checks[i]
			break
		}
	}
	require.NotNilf(t, found, "doctor check %q is not registered for phase %q", bmpDoctorCheck.Name, bmpDoctorCheck.Phase)
	assert.Equal(t, bmpDoctorCheck.Order, found.Order)
	assert.Equal(t, bmpDoctorCheck.Component, found.Component)

	diagnostic.RegisterBuiltinCodes()
	assert.NotNil(t, diagnostic.Lookup(codeBMPUnreachable), "diagnostic code is not registered")

	var foundLocRIB *registry.PluginDoctorCheck
	pluginChecks := registry.PluginDoctorChecks()
	for i := range pluginChecks {
		if pluginChecks[i].Phase != bmpLocRIBIdentityDoctorCheck.Phase {
			continue
		}
		if pluginChecks[i].Name == bmpLocRIBIdentityDoctorCheck.Name {
			foundLocRIB = &pluginChecks[i]
			break
		}
	}
	require.NotNilf(t, foundLocRIB, "doctor check %q is not registered for phase %q",
		bmpLocRIBIdentityDoctorCheck.Name, bmpLocRIBIdentityDoctorCheck.Phase)
	assert.Equal(t, bmpLocRIBIdentityDoctorCheck.Order, foundLocRIB.Order)
	assert.Equal(t, bmpPluginName, foundLocRIB.PluginName)
	assert.NotNil(t, diagnostic.Lookup(codeDoctorBMPLocRIBNoIdentity), "Loc-RIB no-identity diagnostic code is not registered")
}

// locRIBIdentityTree builds a config tree with bgp/bmp/sender/loc-rib and
// optional bgp/router-id and bgp/session/asn/local leaves.
func locRIBIdentityTree(locRIB, routerID, localASN string) *config.Tree {
	tree := config.NewTree()
	bgp := tree.GetOrCreateContainer("bgp")
	if routerID != "" {
		bgp.Set("router-id", routerID)
	}
	if localASN != "" {
		bgp.GetOrCreateContainer("session").GetOrCreateContainer("asn").Set("local", localASN)
	}
	sender := bgp.GetOrCreateContainer("bmp").GetOrCreateContainer("sender")
	if locRIB != "" {
		sender.Set("loc-rib", locRIB)
	}
	return tree
}

// TestCheckBMPLocRIBIdentity verifies AC-31: loc-rib true warns when
// bgp/router-id or bgp/session/asn/local is missing, names the missing leaf in
// Fix, and stays clean when identity is configured or loc-rib is off.
//
// VALIDATES: AC-31 (doctor-bmp-loc-rib-no-identity).
// PREVENTS: Loc-RIB monitoring silently suppressing every Peer Up, Route
// Monitoring, and Peer Down without a doctor warning.
func TestCheckBMPLocRIBIdentity(t *testing.T) {
	t.Run("missing_both", func(t *testing.T) {
		diags := checkBMPLocRIBIdentity(registry.DoctorCheckContext{
			Tree: locRIBIdentityTree("true", "", ""),
		})
		require.Len(t, diags, 2)
		assert.Equal(t, codeDoctorBMPLocRIBNoIdentity, diags[0].Code)
		assert.Equal(t, string(diagnostic.SeverityWarning), diags[0].Severity)
		assert.Contains(t, diags[0].Message, "router-id")
		assert.Contains(t, diags[0].Message, "Peer Up")
		assert.Equal(t, fixSetBGPRouterID, diags[0].Fix)

		assert.Equal(t, codeDoctorBMPLocRIBNoIdentity, diags[1].Code)
		assert.Equal(t, string(diagnostic.SeverityWarning), diags[1].Severity)
		assert.Contains(t, diags[1].Message, "session asn local")
		assert.Equal(t, fixSetBGPLocalASN, diags[1].Fix)
	})

	t.Run("missing_router_id_only", func(t *testing.T) {
		diags := checkBMPLocRIBIdentity(registry.DoctorCheckContext{
			Tree: locRIBIdentityTree("true", "", "65000"),
		})
		require.Len(t, diags, 1)
		assert.Equal(t, codeDoctorBMPLocRIBNoIdentity, diags[0].Code)
		assert.Equal(t, string(diagnostic.SeverityWarning), diags[0].Severity)
		assert.Equal(t, fixSetBGPRouterID, diags[0].Fix)
	})

	t.Run("missing_local_asn_only", func(t *testing.T) {
		diags := checkBMPLocRIBIdentity(registry.DoctorCheckContext{
			Tree: locRIBIdentityTree("true", "192.0.2.1", ""),
		})
		require.Len(t, diags, 1)
		assert.Equal(t, codeDoctorBMPLocRIBNoIdentity, diags[0].Code)
		assert.Equal(t, string(diagnostic.SeverityWarning), diags[0].Severity)
		assert.Equal(t, fixSetBGPLocalASN, diags[0].Fix)
	})

	t.Run("zero_identity_values", func(t *testing.T) {
		diags := checkBMPLocRIBIdentity(registry.DoctorCheckContext{
			Tree: locRIBIdentityTree("true", "0.0.0.0", "0"),
		})
		require.Len(t, diags, 2)
	})

	t.Run("healthy_and_disabled", func(t *testing.T) {
		assert.Empty(t, checkBMPLocRIBIdentity(registry.DoctorCheckContext{}))
		assert.Empty(t, checkBMPLocRIBIdentity(registry.DoctorCheckContext{Tree: config.NewTree()}))
		assert.Empty(t, checkBMPLocRIBIdentity(registry.DoctorCheckContext{
			Tree: locRIBIdentityTree("false", "", ""),
		}))
		assert.Empty(t, checkBMPLocRIBIdentity(registry.DoctorCheckContext{
			Tree: locRIBIdentityTree("", "", ""),
		}))
		assert.Empty(t, checkBMPLocRIBIdentity(registry.DoctorCheckContext{
			Tree: locRIBIdentityTree("true", "192.0.2.1", "65000"),
		}))
	})
}
