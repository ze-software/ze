package iface

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
)

// tunnelPMTUConfig builds an interface config with one tunnel t0 that carries
// no-pmtu-discovery. An empty ttl leaves the leaf out, so the schema default
// applies.
func tunnelPMTUConfig(backend, kind, ttl string) string {
	leaf := ""
	if ttl != "" {
		leaf = `,"ttl":"` + ttl + `"`
	}
	return `{"interface":{"backend":"` + backend + `","tunnel":{"t0":{"name":"t0","encapsulation":{"` +
		kind + `":{"local":{"ip":"192.0.2.1"},"remote":{"ip":"198.51.100.1"},"no-pmtu-discovery":""` + leaf + `}}}}}}`
}

// TestTunnelVerifyRefusesNoPMTUDiscoveryWithAFixedTTL drives config verify with
// the pairs Linux cannot apply.
//
// VALIDATES: ipip is refused with every TTL above 0, the schema default
// included, and sit with every TTL but 0 and 64. Each refusal is an operator
// error whose fix is the exact command.
// PREVENTS: a config that commits while its no-pmtu-discovery has no effect.
func TestTunnelVerifyRefusesNoPMTUDiscoveryWithAFixedTTL(t *testing.T) {
	const (
		ipipFix = "set interface tunnel t0 encapsulation ipip ttl 0"
		sitFix  = "delete interface tunnel t0 encapsulation sit ttl"
	)
	for _, tc := range []struct {
		name, kind, ttl, effective, fix string
	}{
		{"ipip_default", "ipip", "", "64", ipipFix},
		{"ipip_1", "ipip", "1", "1", ipipFix},
		{"ipip_64", "ipip", "64", "64", ipipFix},
		{"ipip_255", "ipip", "255", "255", ipipFix},
		{"sit_63", "sit", "63", "63", sitFix},
		{"sit_65", "sit", "65", "65", sitFix},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := verifyIfaceConfig(gateSection(tunnelPMTUConfig("kernel", tc.kind, tc.ttl)))
			require.Error(t, err)
			var oe *opererr.Error
			require.True(t, errors.As(err, &oe), "refusal is not an operator error: %v", err)
			assert.Equal(t, "interface tunnel t0 encapsulation "+tc.kind+
				" has no-pmtu-discovery and an outer TTL of "+tc.effective+", and Linux cannot apply both", oe.Problem())
			assert.Contains(t, oe.Why(), "no-pmtu-discovery would have no effect")
			assert.Equal(t, tc.fix, oe.Fix())
		})
	}
}

// TestTunnelVerifyAcceptsNoPMTUDiscovery is the accepted counterpart: the pairs
// Linux applies, and the vpp backend, which the kernel's rule does not bind.
//
// VALIDATES: the refusal reaches only the pairs the kernel cannot apply.
// PREVENTS: a verifier that refuses the leaf everywhere, and a vpp refusal
// whose fix (a ttl leaf) that backend refuses in turn.
func TestTunnelVerifyAcceptsNoPMTUDiscovery(t *testing.T) {
	for _, tc := range []struct {
		name, backend, kind, ttl string
	}{
		{"gre_default", "kernel", "gre", ""},
		{"gre_33", "kernel", "gre", "33"},
		{"gretap_default", "kernel", "gretap", ""},
		{"gretap_33", "kernel", "gretap", "33"},
		{"ipip_0", "kernel", "ipip", "0"},
		{"sit_default", "kernel", "sit", ""},
		{"sit_64", "kernel", "sit", "64"},
		{"sit_0", "kernel", "sit", "0"},
		{"ipip_default_vpp", "vpp", "ipip", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, verifyIfaceConfig(gateSection(tunnelPMTUConfig(tc.backend, tc.kind, tc.ttl))))
		})
	}
}
