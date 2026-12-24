// Design: ai/rules/repo-maintenance.md -- TACACS+ server reachability readiness check tests
// Detail: doctor.go -- checkTACACSServers and its registration

package tacacs

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/network"
)

type probedTarget struct {
	addr string
	src  network.SourceAddress
}

// withServerProbe stands in the TCP probe for one test and records every
// address and source it was asked about.
func withServerProbe(t *testing.T, reachable bool) *[]probedTarget {
	t.Helper()
	previous := tacacsTCPReachable
	var asked []probedTarget
	tacacsTCPReachable = func(addr string, src network.SourceAddress, _ time.Duration) bool {
		asked = append(asked, probedTarget{addr: addr, src: src})
		return reachable
	}
	t.Cleanup(func() { tacacsTCPReachable = previous })
	return &asked
}

// tacacsServerTree builds a config with one TACACS+ server at the given
// address, with a port leaf when port is not empty and source-address auto.
func tacacsServerTree(addr, port string) *config.Tree {
	return tacacsServerTreeWithSource(addr, port, "auto")
}

func tacacsServerTreeWithSource(addr, port, source string) *config.Tree {
	tree := config.NewTree()
	tacacs := tree.GetOrCreateContainer("system").GetOrCreateContainer("authentication").GetOrCreateContainer("tacacs")
	server := config.NewTree()
	server.Set("address", addr)
	server.Set("key", "doctor-probe-shared-secret-32-characters")
	if port != "" {
		server.Set("port", port)
	}
	if source != "" {
		server.Set("source-address", source)
	}
	tacacs.AddListEntry("server", addr, server)
	return tree
}

// TestCheckTACACSServersReportsUnreachableServers drives the check over a
// server that refuses the connection.
//
// VALIDATES: AC-6 unreachable TACACS+ servers return doctor-tacacs-unreachable
// as a warning, and the probe was given the address and the port the config
// names.
// PREVENTS: AAA outages being discovered only after login attempts fail.
func TestCheckTACACSServersReportsUnreachableServers(t *testing.T) {
	asked := withServerProbe(t, false)

	diags := checkTACACSServers(diagnostic.DoctorCheckContext{Tree: tacacsServerTree("192.0.2.1", "4949")})

	require.Len(t, diags, 1)
	assert.Equal(t, codeTACACSUnreachable, diags[0].Code)
	assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
	require.Len(t, *asked, 1)
	assert.Equal(t, "192.0.2.1:4949", (*asked)[0].addr)
	assert.True(t, (*asked)[0].src.IsAuto())
}

// TestCheckTACACSServersProbesTheDefaultPort drives a server entry that names
// no port.
//
// VALIDATES: the probe goes to port 49, the port the backend itself connects
// to for such an entry (config.go, ExtractConfig).
// PREVENTS: the check probing a port the backend never uses, so its verdict
// says nothing about the session the daemon will open.
func TestCheckTACACSServersProbesTheDefaultPort(t *testing.T) {
	asked := withServerProbe(t, true)

	assert.Empty(t, checkTACACSServers(diagnostic.DoctorCheckContext{Tree: tacacsServerTree("192.0.2.1", "")}))
	require.Len(t, *asked, 1)
	assert.Equal(t, "192.0.2.1:49", (*asked)[0].addr)
}

// TestDoctorProbeSource verifies TACACS+ doctor probes use each server's
// configured source-address and send nothing when a server lacks a usable one.
//
// VALIDATES: AC-33 -- doctor probe binds source-address and reports missing source.
// PREVENTS: doctor probing from the kernel's choice or reporting unreachable
// for a server that was never probed.
func TestDoctorProbeSource(t *testing.T) {
	t.Run("explicit source passed to probe", func(t *testing.T) {
		asked := withServerProbe(t, true)
		diags := checkTACACSServers(diagnostic.DoctorCheckContext{Tree: tacacsServerTreeWithSource("192.0.2.1", "49", "192.0.2.99")})
		assert.Empty(t, diags)
		require.Len(t, *asked, 1)
		assert.Equal(t, "192.0.2.1:49", (*asked)[0].addr)
		assert.True(t, (*asked)[0].src.IsAddr())
		assert.Equal(t, "192.0.2.99", (*asked)[0].src.Addr().String())
	})

	for _, source := range []string{"", "0.0.0.0", "2001:db8::1"} {
		t.Run("unusable source sends nothing "+source, func(t *testing.T) {
			asked := withServerProbe(t, false)
			diags := checkTACACSServers(diagnostic.DoctorCheckContext{Tree: tacacsServerTreeWithSource("192.0.2.1", "49", source)})
			assert.Empty(t, *asked, "no probe may be sent for an unusable source")
			require.Len(t, diags, 1)
			assert.Equal(t, codeDoctorServiceNotStarted, diags[0].Code)
			assert.Contains(t, diags[0].Message, "set system authentication tacacs server 192.0.2.1 source-address auto")
		})
	}
}

// TestCheckTACACSServersIsSilentWithoutServers is the negative half.
//
// VALIDATES: no diagnostic for a config without a tacacs block and for a nil
// tree, and nothing is probed.
// PREVENTS: a warning on every box that authenticates locally.
func TestCheckTACACSServersIsSilentWithoutServers(t *testing.T) {
	asked := withServerProbe(t, false)

	assert.Empty(t, checkTACACSServers(diagnostic.DoctorCheckContext{Tree: config.NewTree()}), "no block")
	assert.Empty(t, checkTACACSServers(diagnostic.DoctorCheckContext{}), "nil tree")
	assert.Empty(t, *asked, "nothing to probe")
}

// TestTACACSDoctorCheckRegistered asks the registry the doctor runner reads
// whether it holds this backend's check, at the phase and order the
// declaration states, and whether the code it emits resolves for `ze show diagnostic`.
//
// VALIDATES: the init() in register.go installed the check and the registry
// accepted it.
// PREVENTS: a check that `ze doctor` stopped running while its unit tests
// stayed green.
func TestTACACSDoctorCheckRegistered(t *testing.T) {
	want := tacacsDoctorCheck
	var found *diagnostic.DoctorCheck
	checks := diagnostic.DoctorChecksForPhase(want.Phase)
	for i := range checks {
		if checks[i].Name == want.Name {
			found = &checks[i]
			break
		}
	}
	require.NotNil(t, found, "doctor check %q is not registered for phase %q", want.Name, want.Phase)
	assert.Equal(t, want.Order, found.Order)
	assert.Equal(t, want.Component, found.Component)

	diagnostic.RegisterBuiltinCodes()
	assert.NotNil(t, diagnostic.Lookup(codeTACACSUnreachable), "diagnostic code %q is not registered", codeTACACSUnreachable)
}

// Doctor reports weak secrets even when the server is reachable, but never
// renders their values. A 16-character key clears the recommendation warning.
func TestTACACSDoctorWarnsAboutWeakSecretWithoutDisclosure(t *testing.T) {
	withServerProbe(t, true)
	for _, key := range []string{"short-secret", strings.Repeat("x", 16)} {
		tree := tacacsServerTree("192.0.2.1", "")
		server := tree.GetContainer("system").GetContainer("authentication").GetContainer("tacacs").GetList("server")["192.0.2.1"]
		server.Set("key", key)
		diagnostics := checkTACACSServers(diagnostic.DoctorCheckContext{Tree: tree})
		if len(key) == 16 {
			if len(diagnostics) != 0 {
				t.Fatalf("recommended-length key reported weak: %+v", diagnostics)
			}
			continue
		}
		if len(diagnostics) != 1 || diagnostics[0].Code != codeTACACSWeakSecret {
			t.Fatalf("short key not diagnosed: %+v", diagnostics)
		}
		if strings.Contains(diagnostics[0].Message, key) {
			t.Fatal("doctor exposed the shared secret")
		}
	}
	diagnostic.RegisterBuiltinCodes()
	if diagnostic.Lookup(codeTACACSWeakSecret) == nil {
		t.Fatal("weak-secret diagnostic has no operator explanation")
	}
}
