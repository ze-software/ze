// Design: docs/architecture/testing/interop.md -- Container Addresses
// Related: prepare.go -- needsIPv6, zeRunsOSPFv3, zeRunsISISIPv6, frrNeedsIPv6
package bgp

import (
	"path/filepath"
	"testing"
)

// VALIDATES: a Ze config that runs OSPFv3 selects an IPv6 lab network in
// every spelling the parser accepts: `address-family ipv6 { ... }` and the
// nested `address-family { ipv6 { ... } }`, and every family the
// `address-family` container holds, because each one is an OSPFv3 instance
// (RFC 5838 carries IPv4 over OSPFv3 too), whose packets need an IPv6
// link-local on eth0.
// Method: needsIPv6 over fixtures in each spelling, over configs that run no
// OSPFv3, and over the repository scenarios written in the nested form.
// PREVENTS: an OSPFv3 scenario starting on an IPv4-only Docker network, where
// Docker disables IPv6 on eth0 and Ze logs "no usable link-local source"
// (nightly 41298258262: ospfv3-gr-frr, ospfv3-gr-fib-retention).
func TestOSPFv3ConfigSelectsIPv6Network(t *testing.T) {
	for _, scenario := range []struct {
		name     string
		zeConfig string
		want     bool
	}{
		{"flat-ipv6", "ospf {\n\taddress-family ipv6 {\n\t\tareas { }\n\t}\n}\n", true},
		{"nested-ipv6", "ospf {\n\taddress-family {\n\t\tipv6 {\n\t\t\tareas { }\n\t\t}\n\t}\n}\n", true},
		{"nested-ipv4-unicast", "ospf {\n\taddress-family {\n\t\tipv4-unicast {\n\t\t\tinstance-id 64\n\t\t}\n\t}\n}\n", true},
		{"nested-second-family", "ospf {\n\taddress-family {\n\t\tipv4-unicast { instance-id 64 }\n\t\tipv6-unicast { instance-id 0 }\n\t}\n}\n", true},
		{"ospfv2-only", "ospf {\n\trouter-id 172.30.0.2\n\tareas { area 0.0.0.0 { area-type normal } }\n}\n", false},
		{"bgp-address-family", "bgp {\n\tpeer p {\n\t\taddress-family { ipv4 { } }\n\t}\n}\n", false},
		{"comment-only", "# ospf address-family ipv6 is not configured here.\nbgp {\n}\n", false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			source := t.TempDir()
			writeFixture(t, filepath.Join(source, zeConfigFile), scenario.zeConfig)
			got, err := needsIPv6(source)
			if err != nil {
				t.Fatal(err)
			}
			if got != scenario.want {
				t.Fatalf("needsIPv6 = %v, want %v for:\n%s", got, scenario.want, scenario.zeConfig)
			}
		})
	}
	for _, name := range []string{"ospfv3-gr-frr", "ospfv3-gr-fib-retention", "ospf-multiaf-frr", "ospf-multiaf-v4-frr"} {
		t.Run(name, func(t *testing.T) {
			source := filepath.Join("..", "..", "..", "..", "test", "interop", "scenarios", name)
			got, err := needsIPv6(source)
			if err != nil {
				t.Fatal(err)
			}
			if !got {
				t.Fatalf("scenario %s runs OSPFv3 and does not select an IPv6 lab network", name)
			}
		})
	}
}

// VALIDATES: an IPv4-addressed scenario whose FRR config opens an IPv6 BGP
// address family, or runs IS-IS for IPv6 (`ipv6 router isis`), or whose Ze
// config runs IS-IS with an `ipv6-unicast` address family, selects a
// dual-stack lab network, while an FRR or Ze config with no IPv6 protocol
// stays IPv4-only.
// Method: needsIPv6 over FRR and Ze fixtures in each form, over configs that
// only name IPv6 in a comment or run IPv4 alone, and over the repository
// scenarios that carry no IPv6 address of their own.
// PREVENTS: FRR 10.7.1 bgp_zebra_nexthop_set ending an IPv4 session on eth0
// with FSM Error once an IPv6 address family is configured and eth0 has no
// IPv6 link-local (evidence-nightly on 11a7e14: bgp-ipv6-ebgp-frr,
// bgp-srv6-frr), and IS-IS IPv6 routes never installing (isis-dualstack-frr).
func TestIPv6ProtocolConfigSelectsIPv6Network(t *testing.T) {
	for _, scenario := range []struct {
		name string
		file string
		text string
		want bool
	}{
		{"frr-bgp-ipv6-unicast", frrConfigFile, "router bgp 65002\n neighbor 172.30.0.2 remote-as 65001\n address-family ipv6 unicast\n  neighbor 172.30.0.2 activate\n exit-address-family\n", true},
		{"frr-bgp-ipv6-vpn", frrConfigFile, "router bgp 65002\n address-family ipv6 vpn\n exit-address-family\n", true},
		{"frr-sink-bgp-ipv6", frrSinkConfigFile, "router bgp 65003\n address-family ipv6 unicast\n exit-address-family\n", true},
		{"frr-isis-ipv6", frrConfigFile, "interface eth0\n ip router isis ZE\n ipv6 router isis ZE\nexit\n", true},
		{"frr-bgp-ipv4-only", frrConfigFile, "router bgp 65002\n address-family ipv4 unicast\n  neighbor 172.30.0.2 activate\n exit-address-family\n", false},
		{"frr-isis-ipv4-only", frrConfigFile, "interface eth0\n ip router isis ZE\nexit\n", false},
		{"frr-comment-only", frrConfigFile, "! address-family ipv6 unicast and ipv6 router isis are not configured here.\nrouter bgp 65002\n", false},
		{"ze-isis-ipv6-flat", zeConfigFile, "isis {\n\tinterfaces {\n\t\tinterface eth0 {\n\t\t\taddress-family ipv6-unicast {\n\t\t\t}\n\t\t}\n\t}\n}\n", true},
		{"ze-isis-ipv6-nested", zeConfigFile, "isis {\n\tinterfaces {\n\t\tinterface eth0 {\n\t\t\taddress-family {\n\t\t\t\tipv6-unicast { }\n\t\t\t}\n\t\t}\n\t}\n}\n", true},
		{"ze-isis-ipv4-only", zeConfigFile, "isis {\n\tinterfaces {\n\t\tinterface eth0 {\n\t\t\taddress-family ipv4-unicast {\n\t\t\t}\n\t\t}\n\t}\n}\n", false},
		{"ze-isis-comment-only", zeConfigFile, "# isis address-family ipv6-unicast is not configured here.\nisis {\n}\n", false},
		{"ze-bgp-ipv6-unicast", zeConfigFile, "bgp {\n\tpeer p {\n\t\tfamily { ipv6-unicast { } }\n\t}\n}\n", false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			source := t.TempDir()
			writeFixture(t, filepath.Join(source, scenario.file), scenario.text)
			got, err := needsIPv6(source)
			if err != nil {
				t.Fatal(err)
			}
			if got != scenario.want {
				t.Fatalf("needsIPv6 = %v, want %v for %s:\n%s", got, scenario.want, scenario.file, scenario.text)
			}
		})
	}
	for _, name := range []string{"bgp-ipv6-ebgp-frr", "bgp-srv6-frr", "isis-dualstack-frr"} {
		t.Run(name, func(t *testing.T) {
			source := filepath.Join("..", "..", "..", "..", "test", "interop", "scenarios", name)
			got, err := needsIPv6(source)
			if err != nil {
				t.Fatal(err)
			}
			if !got {
				t.Fatalf("scenario %s runs an IPv6 protocol and does not select an IPv6 lab network", name)
			}
		})
	}
}
