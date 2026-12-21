package iface

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
)

var forbiddenBondGoFieldNames = []string{
	"VLANID",
	"MACAddress",
	"MatchMAC",
	"OSName",
	"DHCPv6",
	"Addresses",
	"Unnumbered",
	"HashPolicy",
	"MinLinks",
	"PrimaryReselect",
	"FailOverMac",
	"UpDelay",
	"DownDelay",
	"LACPRate",
	"LACPMode",
	"LACPSystemPriority",
	"LACPSelect",
}

func assertBondOperErr(t *testing.T, err error, wantSubstrings ...string) {
	t.Helper()
	require.Error(t, err)
	oe, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "expected *opererr.Error, got %T: %v", err, err)
	assert.NotEmpty(t, oe.Problem())
	assert.NotEmpty(t, oe.Why())
	assert.NotEmpty(t, oe.Fix())
	full := err.Error()
	for _, want := range wantSubstrings {
		assert.Contains(t, full, want)
	}
	for _, goName := range forbiddenBondGoFieldNames {
		assert.False(t, strings.Contains(full, goName), "error must use CLI spelling, not Go field name %q: %s", goName, full)
	}
}

// TestBondMemberOptionsRefused checks AC-4 and AC-10 through verifyIfaceConfig:
// member-local options are refused in CLI spelling, hardware selectors are
// allowed on members, non-ethernet members are refused by kind, and duplicate
// members across bonds or across bond and bridge name both aggregators.
//
// VALIDATES: AC-4 and AC-10 bond member verification and operator error text.
// PREVENTS: silent conflicts between bond and member settings, Go field names
// leaking to operators, and a port listed in two aggregators.
func TestBondMemberOptionsRefused(t *testing.T) {
	optionCases := []struct {
		name     string
		ethJSON  string
		wantText []string
	}{
		{
			name:     "mtu",
			ethJSON:  `"eth1":{"mtu":"9000"}`,
			wantText: []string{"interface ethernet eth1 mtu", "bond bond0", "delete interface ethernet eth1 mtu"},
		},
		{
			name:     "mac address",
			ethJSON:  `"eth1":{"mac":{"address":"02:00:00:00:00:01"}}`,
			wantText: []string{"interface ethernet eth1 mac address", "bond bond0", "delete interface ethernet eth1 mac address"},
		},
		{
			name:     "unit vlan-id",
			ethJSON:  `"eth1":{"unit":{"10":{"vlan-id":"10"}}}`,
			wantText: []string{"interface ethernet eth1 unit 10 vlan-id", "bond bond0", "delete interface ethernet eth1 unit 10 vlan-id"},
		},
		{
			name:     "unit ipv4 address",
			ethJSON:  `"eth1":{"unit":{"0":{"ipv4":{"address":["192.0.2.1/24"]}}}}`,
			wantText: []string{"interface ethernet eth1 unit 0 ipv4 address", "bond bond0", "delete interface ethernet eth1 unit 0 ipv4 address"},
		},
		{
			name:     "unit ipv6 address",
			ethJSON:  `"eth1":{"unit":{"0":{"ipv6":{"address":["2001:db8::1/64"]}}}}`,
			wantText: []string{"interface ethernet eth1 unit 0 ipv6 address", "bond bond0", "delete interface ethernet eth1 unit 0 ipv6 address"},
		},
		{
			name:     "unit ipv4 dhcp",
			ethJSON:  `"eth1":{"unit":{"0":{"ipv4":{"dhcp":{"enabled":"true"}}}}}`,
			wantText: []string{"interface ethernet eth1 unit 0 ipv4 dhcp", "bond bond0", "delete interface ethernet eth1 unit 0 ipv4 dhcp"},
		},
		{
			name:     "unit ipv6 dhcpv6",
			ethJSON:  `"eth1":{"unit":{"0":{"ipv6":{"dhcpv6":{"enabled":"true"}}}}}`,
			wantText: []string{"interface ethernet eth1 unit 0 ipv6 dhcpv6", "bond bond0", "delete interface ethernet eth1 unit 0 ipv6 dhcpv6"},
		},
		{
			name:     "unit ipv4 unnumbered",
			ethJSON:  `"eth1":{"unit":{"0":{"ipv4":{"unnumbered":"lo0"}}}}`,
			wantText: []string{"interface ethernet eth1 unit 0 ipv4 unnumbered", "bond bond0", "delete interface ethernet eth1 unit 0 ipv4 unnumbered"},
		},
		{
			name:     "bare unit",
			ethJSON:  `"eth1":{"unit":{"0":{}}}`,
			wantText: []string{"interface ethernet eth1 unit 0", "bond bond0", "delete interface ethernet eth1 unit 0"},
		},
	}

	for _, tc := range optionCases {
		t.Run(tc.name, func(t *testing.T) {
			cfgJSON := `{"interface":{"backend":"kernel","ethernet":{` + tc.ethJSON + `,"eth2":{},"lo0":{"unit":{"0":{"ipv4":{"address":["198.51.100.1/32"]}}}}},"bond":{"bond0":{"member":["eth1","eth2"]}}}}`
			err := verifyIfaceConfig(gateSection(cfgJSON))
			assertBondOperErr(t, err, tc.wantText...)
		})
	}

	t.Run("hardware selectors allowed on members", func(t *testing.T) {
		cfgJSON := `{"interface":{"backend":"kernel","ethernet":{"eth1":{"os-name":"enp1s0"},"eth2":{"mac":{"match":"02:00:00:00:00:02"}}},"bond":{"bond0":{"member":["eth1","eth2"]}}}}`
		require.NoError(t, verifyIfaceConfig(gateSection(cfgJSON)))
	})

	nonEthernetCases := []struct {
		name     string
		cfgJSON  string
		wantText []string
	}{
		{
			name:     "dummy member",
			cfgJSON:  `{"interface":{"backend":"kernel","dummy":{"dum0":{}},"bond":{"bond0":{"member":["dum0"]}}}}`,
			wantText: []string{"interface bond bond0 member dum0", "dummy", "delete interface bond bond0 member dum0"},
		},
		{
			name:     "bridge member",
			cfgJSON:  `{"interface":{"backend":"kernel","bridge":{"br0":{}},"bond":{"bond0":{"member":["br0"]}}}}`,
			wantText: []string{"interface bond bond0 member br0", "bridge", "delete interface bond bond0 member br0"},
		},
		{
			name:     "veth member",
			cfgJSON:  `{"interface":{"backend":"kernel","veth":{"veth0":{"peer":"veth1"}},"bond":{"bond0":{"member":["veth0"]}}}}`,
			wantText: []string{"interface bond bond0 member veth0", "veth", "delete interface bond bond0 member veth0"},
		},
		{
			name:     "veth peer member",
			cfgJSON:  `{"interface":{"backend":"kernel","veth":{"veth0":{"peer":"veth1"}},"bond":{"bond0":{"member":["veth1"]}}}}`,
			wantText: []string{"interface bond bond0 member veth1", "veth peer", "delete interface bond bond0 member veth1"},
		},
		{
			name:     "bond member",
			cfgJSON:  `{"interface":{"backend":"kernel","bond":{"bond0":{"member":["bond1"]},"bond1":{}}}}`,
			wantText: []string{"interface bond bond0 member bond1", "bond", "delete interface bond bond0 member bond1"},
		},
		{
			name:     "vlan unit member",
			cfgJSON:  `{"interface":{"backend":"kernel","ethernet":{"eth1":{"unit":{"10":{"vlan-id":"10"}}}},"bond":{"bond0":{"member":["eth1.10"]}}}}`,
			wantText: []string{"interface bond bond0 member eth1.10", "VLAN unit", "delete interface bond bond0 member eth1.10"},
		},
	}

	for _, tc := range nonEthernetCases {
		t.Run(tc.name, func(t *testing.T) {
			err := verifyIfaceConfig(gateSection(tc.cfgJSON))
			assertBondOperErr(t, err, tc.wantText...)
		})
	}

	t.Run("duplicate member across two bonds", func(t *testing.T) {
		cfgJSON := `{"interface":{"backend":"kernel","ethernet":{"eth1":{},"eth2":{},"eth3":{}},"bond":{"bond0":{"member":["eth1","eth2"]},"bond1":{"member":["eth2","eth3"]}}}}`
		err := verifyIfaceConfig(gateSection(cfgJSON))
		assertBondOperErr(t, err, "eth2", "bond bond0", "bond bond1", "delete interface bond bond1 member eth2")
	})

	t.Run("duplicate member across bond and bridge", func(t *testing.T) {
		cfgJSON := `{"interface":{"backend":"kernel","ethernet":{"eth1":{},"eth2":{}},"bridge":{"br0":{"member":["eth1"]}},"bond":{"bond0":{"member":["eth1","eth2"]}}}}`
		err := verifyIfaceConfig(gateSection(cfgJSON))
		assertBondOperErr(t, err, "eth1", "bridge br0", "bond bond0", "delete interface bond bond0 member eth1")
	})

	t.Run("bond itself allowed as bridge member", func(t *testing.T) {
		cfgJSON := `{"interface":{"backend":"kernel","ethernet":{"eth1":{},"eth2":{}},"bond":{"bond0":{"member":["eth1","eth2"]}},"bridge":{"br0":{"member":["bond0"]}}}}`
		require.NoError(t, verifyIfaceConfig(gateSection(cfgJSON)))
	})
}

// TestBondModeAndLeafValidation verifies mode-specific leaf rules, mac match
// refusal on bonds, primary membership, numeric boundaries, and VPP hash-policy
// exact-or-reject checks.
//
// VALIDATES: bond mode/leaf matrix, numeric boundary checks, and VPP hash policy.
// PREVENTS: silent acceptance of mode-incompatible options, unreachable
// min-links, non-multiple miimon delays, or unsupported VPP hash policies.
func TestBondModeAndLeafValidation(t *testing.T) {
	t.Run("mac match refused on bond", func(t *testing.T) {
		cfgJSON := `{"interface":{"backend":"kernel","ethernet":{"eth1":{}},"bond":{"bond0":{"mac":{"match":"02:00:00:00:00:10"},"member":["eth1"]}}}}`
		err := verifyIfaceConfig(gateSection(cfgJSON))
		assertBondOperErr(t, err, "interface bond bond0 mac match", "delete interface bond bond0 mac match")
	})

	t.Run("lacp refused outside 802.3ad", func(t *testing.T) {
		for _, mode := range []string{"active-backup", "balance-xor", "broadcast", "balance-rr"} {
			t.Run(mode, func(t *testing.T) {
				cfgJSON := `{"interface":{"backend":"kernel","ethernet":{"eth1":{}},"bond":{"bond0":{"mode":"` + mode + `","lacp":{"rate":"fast"},"member":["eth1"]}}}}`
				err := verifyIfaceConfig(gateSection(cfgJSON))
				assertBondOperErr(t, err, "interface bond bond0 lacp", "802.3ad", "delete interface bond bond0 lacp")
			})
		}
	})

	t.Run("lacp field set booleans refused outside 802.3ad", func(t *testing.T) {
		cases := []struct {
			name   string
			mutate func(*BondSpec)
		}{
			{"rate", func(s *BondSpec) { s.LACPRateSet = true }},
			{"mode", func(s *BondSpec) { s.LACPModeSet = true }},
			{"system-priority", func(s *BondSpec) { s.LACPSystemPrioritySet = true }},
			{"select", func(s *BondSpec) { s.LACPSelectSet = true }},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				spec := defaultBondSpec("bond0")
				spec.Mode = BondModeBalanceRR
				tc.mutate(&spec)
				entry := bondEntry{Name: "bond0", Spec: spec}
				cfg := &ifaceConfig{Backend: "kernel", Bond: []bondEntry{entry}}
				assertBondOperErr(t, verifyBonds(cfg), "interface bond bond0 lacp", "802.3ad")
			})
		}
	})

	t.Run("lacp accepted on 802.3ad", func(t *testing.T) {
		cfgJSON := `{"interface":{"backend":"kernel","ethernet":{"eth1":{},"eth2":{}},"bond":{"bond0":{"mode":"802.3ad","lacp":{"rate":"fast","mode":"active","system-priority":"100","select":"bandwidth"},"member":["eth1","eth2"]}}}}`
		require.NoError(t, verifyIfaceConfig(gateSection(cfgJSON)))
	})

	t.Run("primary and primary-reselect refused outside active-backup", func(t *testing.T) {
		for _, mode := range []string{"802.3ad", "balance-xor", "broadcast", "balance-rr"} {
			t.Run("primary/"+mode, func(t *testing.T) {
				cfgJSON := `{"interface":{"backend":"kernel","ethernet":{"eth1":{}},"bond":{"bond0":{"mode":"` + mode + `","primary":"eth1","member":["eth1"]}}}}`
				err := verifyIfaceConfig(gateSection(cfgJSON))
				assertBondOperErr(t, err, "interface bond bond0 primary", "active-backup", "delete interface bond bond0 primary")
			})
			t.Run("primary-reselect/"+mode, func(t *testing.T) {
				cfgJSON := `{"interface":{"backend":"kernel","ethernet":{"eth1":{}},"bond":{"bond0":{"mode":"` + mode + `","primary-reselect":"failure","member":["eth1"]}}}}`
				err := verifyIfaceConfig(gateSection(cfgJSON))
				assertBondOperErr(t, err, "interface bond bond0 primary-reselect", "active-backup", "delete interface bond bond0 primary-reselect")
			})
		}
	})

	t.Run("primary must appear in member list", func(t *testing.T) {
		cfgJSON := `{"interface":{"backend":"kernel","ethernet":{"eth1":{},"eth2":{}},"bond":{"bond0":{"mode":"active-backup","primary":"eth2","member":["eth1"]}}}}`
		err := verifyIfaceConfig(gateSection(cfgJSON))
		assertBondOperErr(t, err, "interface bond bond0 primary eth2", "set interface bond bond0 member eth2")

		okJSON := `{"interface":{"backend":"kernel","ethernet":{"eth1":{},"eth2":{}},"bond":{"bond0":{"mode":"active-backup","primary":"eth2","primary-reselect":"failure","member":["eth1","eth2"]}}}}`
		require.NoError(t, verifyIfaceConfig(gateSection(okJSON)))
	})

	t.Run("explicit hash-policy allowed only on 802.3ad and balance-xor", func(t *testing.T) {
		for _, mode := range []string{"active-backup", "broadcast", "balance-rr"} {
			t.Run("refused/"+mode, func(t *testing.T) {
				cfgJSON := `{"interface":{"backend":"kernel","ethernet":{"eth1":{}},"bond":{"bond0":{"mode":"` + mode + `","hash-policy":"layer2","member":["eth1"]}}}}`
				err := verifyIfaceConfig(gateSection(cfgJSON))
				assertBondOperErr(t, err, "interface bond bond0 hash-policy", "802.3ad", "balance-xor", "delete interface bond bond0 hash-policy")
			})
		}
		for _, mode := range []string{"802.3ad", "balance-xor"} {
			t.Run("accepted/"+mode, func(t *testing.T) {
				cfgJSON := `{"interface":{"backend":"kernel","ethernet":{"eth1":{}},"bond":{"bond0":{"mode":"` + mode + `","hash-policy":"layer2+3","member":["eth1"]}}}}`
				require.NoError(t, verifyIfaceConfig(gateSection(cfgJSON)))
			})
		}
	})

	t.Run("min-links boundary", func(t *testing.T) {
		okEqual := `{"interface":{"backend":"kernel","ethernet":{"eth1":{},"eth2":{}},"bond":{"bond0":{"min-links":"2","member":["eth1","eth2"]}}}}`
		require.NoError(t, verifyIfaceConfig(gateSection(okEqual)))

		okZero := `{"interface":{"backend":"kernel","ethernet":{"eth1":{},"eth2":{}},"bond":{"bond0":{"min-links":"0","member":["eth1","eth2"]}}}}`
		require.NoError(t, verifyIfaceConfig(gateSection(okZero)))

		okNoMembers := `{"interface":{"backend":"kernel","bond":{"bond0":{"min-links":"2"}}}}`
		require.NoError(t, verifyIfaceConfig(gateSection(okNoMembers)))

		tooHigh := `{"interface":{"backend":"kernel","ethernet":{"eth1":{},"eth2":{}},"bond":{"bond0":{"min-links":"3","member":["eth1","eth2"]}}}}`
		err := verifyIfaceConfig(gateSection(tooHigh))
		assertBondOperErr(t, err, "interface bond bond0 min-links 3", "2", "set interface bond bond0 min-links 2")
	})

	t.Run("lacp system-priority boundary", func(t *testing.T) {
		zeroJSON := `{"interface":{"backend":"kernel","ethernet":{"eth1":{}},"bond":{"bond0":{"lacp":{"system-priority":"0"},"member":["eth1"]}}}}`
		assertBondOperErr(t, verifyIfaceConfig(gateSection(zeroJSON)), "interface bond bond0 lacp system-priority 0", "1..65535", "set interface bond bond0 lacp system-priority 65535")

		spec := defaultBondSpec("bond0")
		spec.LACPSystemPriority = 0
		spec.LACPSystemPrioritySet = true
		entry := bondEntry{Name: "bond0", Spec: spec}
		cfg := &ifaceConfig{Backend: "kernel", Bond: []bondEntry{entry}}
		assertBondOperErr(t, verifyBonds(cfg), "interface bond bond0 lacp system-priority 0", "1..65535")

		for _, prio := range []string{"1", "65535"} {
			okJSON := `{"interface":{"backend":"kernel","ethernet":{"eth1":{}},"bond":{"bond0":{"lacp":{"system-priority":"` + prio + `"},"member":["eth1"]}}}}`
			require.NoError(t, verifyIfaceConfig(gateSection(okJSON)))
		}
	})

	t.Run("up-delay and down-delay multiples of miimon", func(t *testing.T) {
		for _, leaf := range []string{"up-delay", "down-delay"} {
			t.Run(leaf+"/valid", func(t *testing.T) {
				for _, delay := range []string{"0", "100", "200"} {
					cfgJSON := `{"interface":{"backend":"kernel","ethernet":{"eth1":{}},"bond":{"bond0":{"miimon":"100","` + leaf + `":"` + delay + `","member":["eth1"]}}}}`
					require.NoError(t, verifyIfaceConfig(gateSection(cfgJSON)))
				}
			})
			t.Run(leaf+"/non-multiple", func(t *testing.T) {
				cfgJSON := `{"interface":{"backend":"kernel","ethernet":{"eth1":{}},"bond":{"bond0":{"miimon":"100","` + leaf + `":"101","member":["eth1"]}}}}`
				err := verifyIfaceConfig(gateSection(cfgJSON))
				assertBondOperErr(t, err, "interface bond bond0 "+leaf+" 101", "miimon 100", "set interface bond bond0 "+leaf+" 100")
			})
			t.Run(leaf+"/miimon-zero", func(t *testing.T) {
				cfgJSON := `{"interface":{"backend":"kernel","ethernet":{"eth1":{}},"bond":{"bond0":{"miimon":"0","` + leaf + `":"101","member":["eth1"]}}}}`
				require.NoError(t, verifyIfaceConfig(gateSection(cfgJSON)))
			})
		}
	})

	t.Run("vpp hash-policy exact-or-reject", func(t *testing.T) {
		for _, policy := range []string{"encap2+3", "encap3+4", "vlan+srcmac"} {
			t.Run("refused/"+policy, func(t *testing.T) {
				cfgJSON := `{"interface":{"backend":"vpp","ethernet":{"eth1":{}},"bond":{"bond0":{"hash-policy":"` + policy + `","member":["eth1"]}}}}`
				err := verifyIfaceConfig(gateSection(cfgJSON))
				assertBondOperErr(t, err,
					"interface bond bond0 hash-policy "+policy,
					"layer2",
					"layer2+3",
					"layer3+4",
					"set interface bond bond0 hash-policy layer2+3",
				)
			})
		}
		for _, policy := range []string{"layer2", "layer2+3", "layer3+4"} {
			t.Run("accepted/"+policy, func(t *testing.T) {
				cfgJSON := `{"interface":{"backend":"vpp","ethernet":{"eth1":{}},"bond":{"bond0":{"hash-policy":"` + policy + `","member":["eth1"]}}}}`
				require.NoError(t, verifyIfaceConfig(gateSection(cfgJSON)))
			})
		}
	})
}
