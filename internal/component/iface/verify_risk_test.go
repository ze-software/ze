package iface

import (
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestHubSessionRouteBestEffort validates ResolveSessionRoute helper behavior.
//
// VALIDATES: AC-1, A-3 -- extracts egress interface, VRF, route prefix,
// normalized route protocol, and next-hop, and returns empty/partial fields
// when the route table cannot be read.
// PREVENTS: non-Linux or unreadable route lookups blocking commits or mislabeling
// ze-static routes.
func TestHubSessionRouteBestEffort(t *testing.T) {
	t.Run("invalid remote returns empty route", func(t *testing.T) {
		got := resolveSessionRouteWith(netip.Addr{}, nil, nil)
		if got != (rpc.SessionRoute{}) {
			t.Fatalf("expected empty SessionRoute, got %#v", got)
		}
	})

	t.Run("populates fields and normalizes ze-static", func(t *testing.T) {
		prior := networkinstance.GetRegistry()
		reg, err := networkinstance.NewRegistry([]networkinstance.Instance{
			{Name: "mgmt", TableID: 1001, Interfaces: []string{"eth0"}},
		})
		if err != nil {
			t.Fatalf("NewRegistry: %v", err)
		}
		networkinstance.SetRegistry(reg)
		defer networkinstance.SetRegistry(prior)

		got := resolveSessionRouteWith(
			netip.MustParseAddr("198.51.100.10"),
			func(netip.Addr) (map[string]any, error) {
				return map[string]any{
					"interface": "eth0",
					"prefix":    "198.51.100.0/24",
					"next-hop":  "192.0.2.1",
					"protocol":  "ze-static",
					"table":     1001,
				}, nil
			},
			nil,
		)
		if got.EgressInterface != "eth0" || got.VRF != "mgmt" || got.RoutePrefix != "198.51.100.0/24" || got.RouteProtocol != "static" || got.NextHop != "192.0.2.1" {
			t.Fatalf("unexpected SessionRoute: %#v", got)
		}
	})

	t.Run("lookup error degrades cleanly with link-local zone", func(t *testing.T) {
		got := resolveSessionRouteWith(
			netip.MustParseAddr("fe80::1%eth2"),
			func(netip.Addr) (map[string]any, error) {
				return nil, errors.New("unsupported")
			},
			nil,
		)
		if got.EgressInterface != "eth2" || got.RoutePrefix != "" || got.RouteProtocol != "" {
			t.Fatalf("unexpected SessionRoute: %#v", got)
		}
	})
}

// TestPluginRiskWarnings validates interface risk warnings for remote commits
// touching the committing session's egress interface.
//
// VALIDATES: AC-7 -- removing, disabling, or changing address/prefix/VRF/VLAN/MTU
// on SessionRoute.EgressInterface emits "risk" warnings with zero secrets;
// unrelated edits and local commits emit zero warnings.
// PREVENTS: silent loss of remote management connectivity and false positives
// on unrelated interface edits.
func TestPluginRiskWarnings(t *testing.T) {
	mgmtReg, err := networkinstance.NewRegistry([]networkinstance.Instance{
		{Name: "mgmt", TableID: 1001, Interfaces: []string{"eth0"}},
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	baseConfig := func() *ifaceConfig {
		return &ifaceConfig{
			Backend: kernelBackendName,
			Ethernet: []ifaceEntry{
				{
					Name: "eth0",
					MTU:  1500,
					Units: []unitEntry{
						{Label: "0", Addresses: []string{"192.0.2.1/24"}},
						{Label: "100", VLANID: 100, Addresses: []string{"198.51.100.1/24"}},
					},
				},
				{
					Name: "eth1",
					MTU:  1500,
					Units: []unitEntry{
						{Label: "0", Addresses: []string{"203.0.113.1/24"}},
					},
				},
			},
			PPPoEClient: []pppoeClientEntry{
				{Name: "pppoe0", AuthSecret: "super-secret-password"},
			},
		}
	}

	remoteOrigin := func(egress string) *rpc.VerifyOrigin {
		return &rpc.VerifyOrigin{
			Surface:       "ssh",
			RemoteAddr:    "198.51.100.99",
			LocalVerified: false,
			SessionRoute:  &rpc.SessionRoute{EgressInterface: egress},
		}
	}

	t.Run("unrelated interface edit emits zero warnings", func(t *testing.T) {
		cand := baseConfig()
		cand.Ethernet[1].MTU = 9000
		cand.Ethernet[1].Disable = true
		if got := checkIfaceRiskWarnings(baseConfig(), cand, remoteOrigin("eth0")); len(got) != 0 {
			t.Fatalf("expected 0 warnings, got %#v", got)
		}
	})

	t.Run("local verified commit emits zero warnings", func(t *testing.T) {
		cand := baseConfig()
		cand.Ethernet[0].Disable = true
		origin := remoteOrigin("eth0")
		origin.LocalVerified = true
		if got := checkIfaceRiskWarnings(baseConfig(), cand, origin); len(got) != 0 {
			t.Fatalf("expected 0 warnings for local commit, got %#v", got)
		}
	})

	cases := []struct {
		name     string
		egress   string
		mutate   func(*ifaceConfig)
		wantCode string
	}{
		{
			name:   "remove egress interface",
			egress: "eth0",
			mutate: func(c *ifaceConfig) {
				c.Ethernet = c.Ethernet[1:]
			},
			wantCode: riskCodeIfaceRemoved,
		},
		{
			name:   "disable egress interface",
			egress: "eth0",
			mutate: func(c *ifaceConfig) {
				c.Ethernet[0].Disable = true
			},
			wantCode: riskCodeIfaceDown,
		},
		{
			name:   "change MTU on egress interface",
			egress: "eth0",
			mutate: func(c *ifaceConfig) {
				c.Ethernet[0].MTU = 9000
			},
			wantCode: riskCodeIfaceChanged,
		},
		{
			name:   "change address on egress interface",
			egress: "eth0",
			mutate: func(c *ifaceConfig) {
				c.Ethernet[0].Units[0].Addresses = []string{"192.0.2.2/24"}
			},
			wantCode: riskCodeIfaceChanged,
		},
		{
			name:   "change VRF membership on egress interface",
			egress: "eth0",
			mutate: func(c *ifaceConfig) {
				c.Instances = mgmtReg
			},
			wantCode: riskCodeIfaceChanged,
		},
		{
			name:   "change VLAN ID on egress unit",
			egress: "eth0.100",
			mutate: func(c *ifaceConfig) {
				c.Ethernet[0].Units[1].VLANID = 200
			},
			wantCode: riskCodeIfaceRemoved,
		},
		{
			name:   "disable parent of VLAN egress unit",
			egress: "eth0.100",
			mutate: func(c *ifaceConfig) {
				c.Ethernet[0].Disable = true
			},
			wantCode: riskCodeIfaceDown,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cand := baseConfig()
			tc.mutate(cand)
			warnings := checkIfaceRiskWarnings(baseConfig(), cand, remoteOrigin(tc.egress))
			if len(warnings) == 0 {
				t.Fatalf("expected risk warning %q, got none", tc.wantCode)
			}
			found := false
			for _, w := range warnings {
				if w.Severity != rpc.VerifyWarningSeverityRisk {
					t.Fatalf("expected risk severity, got %#v", w)
				}
				if w.Code == tc.wantCode {
					found = true
				}
				combined := w.Subject + " " + w.Message + " " + w.Fix
				if strings.Contains(combined, "super-secret-password") {
					t.Fatalf("warning leaked secret: %#v", w)
				}
			}
			if !found {
				t.Fatalf("expected warning code %q, got %#v", tc.wantCode, warnings)
			}
		})
	}
}
