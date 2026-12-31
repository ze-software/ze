// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- runtime doctor tests for orphaned Ze NAT44 mappings

//go:build linux

package firewallvpp

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/nat_types"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestDoctorFirewallVPPOrphanNAT verifies AC-11: surviving Ze-tagged NAT44
// static mappings after a failed orphan delete trigger doctor-firewall-vpp-orphan-nat
// while untagged foreign mappings are ignored and disconnected VPP stays silent.
func TestDoctorFirewallVPPOrphanNAT(t *testing.T) {
	meta := diagnostic.Lookup(codeDoctorFirewallVPPOrphanNAT)
	require.NotNil(t, meta, "code %s must be registered", codeDoctorFirewallVPPOrphanNAT)

	registered := false
	for _, chk := range diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhaseRuntime) {
		if chk.Name == firewallVPPOrphanNATCheckName {
			registered = true
			assert.Contains(t, chk.Codes, codeDoctorFirewallVPPOrphanNAT)
		}
	}
	require.True(t, registered, "doctor check %s must be registered", firewallVPPOrphanNATCheckName)

	b := newOpsBackend()
	connected := true
	b.connectedFn = func() bool { return connected }
	prev := activeFirewallVPP.Swap(b)
	t.Cleanup(func() { activeFirewallVPP.CompareAndSwap(b, prev) })

	// Only an untagged foreign NAT44 mapping: must remain completely silent.
	v := newNATVPP()
	v.cfg.enabled = true
	v.addInterface(5, "eth0", vppcomp.InterfaceTag("wan0"), "203.0.113.10")
	v.mappings = append(v.mappings, natStaticMapping{
		ExternalAddr: ip_types.IP4Address{203, 0, 113, 10},
		LocalAddr:    ip_types.IP4Address{10, 99, 0, 2},
		ExternalPort: 8443,
		LocalPort:    8443,
		Protocol:     6,
		Flags:        nat_types.NAT_IS_ADDR_ONLY,
		Tag:          "foreign-operator-dnat",
	})
	require.NoError(t, applyWithOpsLocked(b, v, nil))
	assert.Empty(t, checkFirewallVPPOrphanNAT(diagnostic.DoctorCheckContext{}))

	// Apply a Ze DNAT mapping, add a foreign untagged mapping, then drop DNAT
	// while failing step 7.1 static-mapping delete so Ze's DNAT stays orphaned.
	require.NoError(t, applyWithOpsLocked(b, v, testMasqTable(testWebDNATTerm("10.0.0.2", 8080))))
	v.mappings = append(v.mappings, natStaticMapping{
		ExternalAddr: ip_types.IP4Address{203, 0, 113, 10},
		LocalAddr:    ip_types.IP4Address{10, 99, 0, 3},
		ExternalPort: 9443,
		LocalPort:    9443,
		Protocol:     6,
		Flags:        nat_types.NAT_IS_ADDR_ONLY,
		Tag:          "operator-untagged-dnat",
	})
	v.resetWriteLog()
	v.failWriteAt = 1
	err := applyWithOpsLocked(b, v, testMasqTable())
	require.Error(t, err, "departed Ze DNAT removal failure must fail apply")

	diags := checkFirewallVPPOrphanNAT(diagnostic.DoctorCheckContext{})
	require.Len(t, diags, 1)
	assert.Equal(t, codeDoctorFirewallVPPOrphanNAT, diags[0].Code)
	assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
	assert.NotEmpty(t, diags[0].Fix)
	assert.Contains(t, diags[0].Message, "1 Ze NAT44")
	assert.Contains(t, diags[0].Message, natTagPrefix)
	assert.NotContains(t, diags[0].Message, "operator-untagged-dnat")
	assert.NotContains(t, diags[0].Message, "foreign-operator-dnat")

	// Disconnected VPP stays silent so doctor-vpp-unreachable owns it.
	connected = false
	assert.Empty(t, checkFirewallVPPOrphanNAT(diagnostic.DoctorCheckContext{}))
	connected = true

	// Clean reconcile clears surviving orphans and the foreign mapping remains untouched.
	v.failWriteAt = 0
	require.NoError(t, applyWithOpsLocked(b, v, nil))
	assert.Empty(t, checkFirewallVPPOrphanNAT(diagnostic.DoctorCheckContext{}))
	assert.True(t, slices.ContainsFunc(v.mappings, func(m natStaticMapping) bool {
		return m.Tag == "operator-untagged-dnat"
	}))
}
