// VALIDATES: spec-yang-feature-opt-in-missing-build-refusal AC-14, AC-17 -- the
// per-interface `bfd` presence container parses on BOTH the IPv4 interface list
// and the address-family ipv6 interface list (one parseInterface path); empty
// `bfd {}` or `bfd { enabled true }` enables BFD with BFD defaults; absent block
// leaves BFD disabled; `profile` names a top-level BFD profile.
// PREVENTS: a BFD block silently ignored on one family, `bfd {}` staying disabled,
// or profile names dropped during parsing.
package ospf

import "testing"

func bfdIface(t *testing.T, cfg ospfConfig, name string) interfaceConfig {
	t.Helper()
	for i := range cfg.Interfaces {
		if cfg.Interfaces[i].Name == name {
			return cfg.Interfaces[i]
		}
	}
	t.Fatalf("interface %q not parsed", name)
	return interfaceConfig{}
}

func TestParseInterfaceBFD(t *testing.T) {
	cfg, err := parseOSPFConfig(ospfSec(`{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth0":{"area":"0","bfd":{"enabled":"true","profile":"fast"}}}}}}`), nil)
	if err != nil {
		t.Fatalf("parseOSPFConfig: %v", err)
	}
	ic := bfdIface(t, cfg, "eth0")
	if !ic.BFD.Enabled {
		t.Fatal("BFD.Enabled = false, want true")
	}
	if ic.BFD.Profile != "fast" {
		t.Fatalf("BFD.Profile = %q, want %q", ic.BFD.Profile, "fast")
	}
}

func TestParseInterfaceBFDDefaultsAndAbsent(t *testing.T) {
	// A bare `bfd {}` or `bfd { enabled true }` enables BFD with empty profile (BFD defaults); no block -> disabled.
	cfg, err := parseOSPFConfig(ospfSec(`{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth0":{"area":"0","bfd":{}},"eth1":{"area":"0","bfd":{"enabled":"true"}},"eth2":{"area":"0"}}}}}`), nil)
	if err != nil {
		t.Fatalf("parseOSPFConfig: %v", err)
	}
	for _, name := range []string{"eth0", "eth1"} {
		on := bfdIface(t, cfg, name)
		if !on.BFD.Enabled || on.BFD.Profile != "" {
			t.Fatalf("%s defaults = %+v, want enabled with empty profile", name, on.BFD)
		}
	}
	if off := bfdIface(t, cfg, "eth2"); off.BFD.Enabled || off.BFD.Profile != "" {
		t.Fatalf("eth2 BFD = %+v with no bfd block, want disabled with empty profile", off.BFD)
	}
}

func TestParseInterfaceBFDv6(t *testing.T) {
	cfg, err := parseOSPFConfig(ospfSec(`{"ospf":{"router-id":"10.0.0.1","address-family":{"ipv6":{"areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth0":{"area":"0","bfd":{"enabled":"true","profile":"fast"}}}}}}}}`), nil)
	if err != nil {
		t.Fatalf("parseOSPFConfig: %v", err)
	}
	if cfg.V6 == nil {
		t.Fatal("address-family ipv6 not parsed")
	}
	ic := bfdIface(t, *cfg.V6, "eth0")
	if !ic.BFD.Enabled || ic.BFD.Profile != "fast" {
		t.Fatalf("v6 BFD = %+v, want enabled with profile fast", ic.BFD)
	}
}
