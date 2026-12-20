//go:build linux && ze_container && ze_vrrp && ze_copp && ze_l2tp

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier

package all_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/cmd/ze/hub"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

// VALIDATES: features that create links or install rules without explicit
// interface or firewall declarations participate in the real startup gate.
// PREVENTS: checking only an explicit firewall block, or relying on all
// registered features being in use whenever the daemon starts.
func TestImplicitNetworkRequirements(t *testing.T) {
	caps := map[string]kernelcap.Capability{}
	capabilities := kernelcap.Capabilities()
	for i := range capabilities {
		caps[capabilities[i].Subsystem] = capabilities[i]
	}
	for _, tc := range []struct {
		name, input      string
		required, unused []string
	}{
		{"helper", "system { conntrack { module [ ftp ]; } }", []string{"conntrack-helper-ct", "conntrack-helper-tables", "conntrack-helper-tracking", "conntrack-helper-inet"}, []string{"firewall-ct", "conntrack-helper-ip", "conntrack-nat-ftp"}},
		{"translated helpers", "system { conntrack { module [ ftp snmp ]; } } container { network lan { prefix [ 192.0.2.0/24 ]; } }", []string{"conntrack-nat-ftp", "conntrack-nat-snmp"}, []string{"conntrack-nat-sip"}},
		{"ipv4 helper", "system { conntrack { module [ irc ]; } }", []string{"conntrack-helper-ip"}, []string{"conntrack-helper-inet"}},
		{"vrrp", "interface { ethernet e { unit 0 { ipv4 { vrrp { group g { } } } } } }", []string{"vrrp-macvlan"}, []string{"iface-vlan"}},
		{"no vrrp", "interface { ethernet e { unit 0 { } } }", nil, []string{"vrrp-macvlan", "pppoe-client"}},
		{"client", "interface { pppoe-client ppp0 { } }", []string{"pppoe-client"}, []string{"pppoe"}},
		{"protection", "control-plane-protection { bgp { } }", []string{"copp-tables", "copp-ct", "copp-tracking", "copp-inet"}, []string{"copp-limit"}},
		{"protection rate", "control-plane-protection { bgp { rate 100/second; } }", []string{"copp-limit"}, nil},
		{"bridge only", "container { network lan { masquerade false; } }", []string{"container-bridge"}, []string{"container-masquerade", "container-veth", "container-nat"}},
		{"default masquerade", "container { network lan { prefix [ 192.0.2.0/24 ]; } }", []string{"container-nat", "container-chain-nat", "container-masquerade", "container-tables", "container-table-ip"}, []string{"container-dnat", "container-table-ip6"}},
		{"specific address", "container { network lan { prefix [ 192.0.2.0/24 2001:db8::/64 ]; masquerade false; } instance svc { network lan { } port http { public-address [ 2001:db8::2 ]; } } }", []string{"container-table-ip6"}, []string{"container-table-ip"}},
		{"first attachment", "container { network lan { prefix [ 192.0.2.0/24 ]; masquerade false; } network other { prefix [ 2001:db8::/64 ]; masquerade false; } instance svc { network lan { } network other { } port http { } } }", []string{"container-table-ip"}, []string{"container-table-ip6"}},
		{"disabled", "container { instance svc { enabled false; network lan { } port http { } } }", nil, []string{"container-veth", "container-dnat", "container-nat"}},
		{"published", "container { instance svc { network lan { } port http { } } }", []string{"container-veth", "container-dnat", "container-nat"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree, err := config.ParseTreeForValidation(tc.input)
			require.NoError(t, err)
			for _, name := range tc.required {
				require.Contains(t, caps, name)
				require.True(t, caps[name].InUse(tree), name)
				checkMissingNetworkFeature(t, tree, caps, name)
			}
			for _, name := range tc.unused {
				require.Contains(t, caps, name)
				require.False(t, caps[name].InUse(tree), name)
			}
		})
	}
}

// Exercise the startup gate and doctor's read-only verdict independently.
// Force every other probe present so the host cannot decide this test.
func checkMissingNetworkFeature(t *testing.T, tree *config.Tree, caps map[string]kernelcap.Capability, missing string) {
	t.Helper()
	answers := []string{missing + "=absent"}
	for name := range caps {
		if name != missing {
			answers = append(answers, name+"=present")
		}
	}
	defer kernelcap.ForceAnswersForTest(strings.Join(answers, ","))()
	c := caps[missing]
	require.ErrorContains(t, kernelcap.RefuseForStart(tree, nil), c.Kernel)
	diagnostics := kernelcap.Evaluate(tree)
	for i := range diagnostics {
		if diagnostics[i].Code == c.CodeAbsent {
			require.Contains(t, diagnostics[i].Message, c.ConfigLeaf)
			return
		}
	}
	t.Fatalf("doctor did not report %s after startup refusal", missing)
}
