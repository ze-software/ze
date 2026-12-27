// Design: docs/architecture/ospf/bfd-client.md -- OSPF interface BFD profile config
// Related: config_bfd_test.go -- OSPFv2/OSPFv3 BFD config parsing tests

package ospf

import (
	"fmt"
	"testing"
)

// VALIDATES: spec-yang-feature-opt-in-missing-build-refusal AC-14 -- presence
// of the OSPF interface `bfd` container enables BFD (`enabled` defaults to
// true), `enabled false` suspends it, `profile` names a top-level BFD profile
// (empty selects BFD defaults), flag form works, and malformed values fail.
// PREVENTS: `bfd {}` staying disabled, `enabled false` being ignored, or
// invalid field types silently falling back to defaults.
func TestParseInterfaceBFDProfile(t *testing.T) {
	tmpl := `{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth0":{"area":"0","bfd":%s}}}}}`
	cases := []struct {
		name        string
		bfdJSON     string
		wantEnabled bool
		wantProfile string
		wantErr     bool
	}{
		{"empty presence container enables with defaults", `{}`, true, "", false},
		{"profile alone enables with named profile", `{"profile":"fast"}`, true, "fast", false},
		{"explicit enabled true and profile", `{"enabled":"true","profile":"wan"}`, true, "wan", false},
		{"explicit enabled false suspends", `{"enabled":"false"}`, false, "", false},
		{"explicit enabled false with profile keeps profile but suspends", `{"enabled":"false","profile":"fast"}`, false, "fast", false},
		{"flag form true enables", `"true"`, true, "", false},
		{"flag form false disables", `"false"`, false, "", false},
		{"non-boolean enabled rejected", `{"enabled":"maybe"}`, false, "", true},
		{"non-string profile rejected", `{"profile":123}`, false, "", true},
		{"non-object non-bool bfd rejected", `123`, false, "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := parseOSPFConfig(ospfSec(fmt.Sprintf(tmpl, tc.bfdJSON)), nil)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("bfd=%s: expected rejection, got none", tc.bfdJSON)
				}
				return
			}
			if err != nil {
				t.Fatalf("bfd=%s: unexpected error: %v", tc.bfdJSON, err)
			}
			ic := bfdIface(t, cfg, "eth0")
			if ic.BFD.Enabled != tc.wantEnabled || ic.BFD.Profile != tc.wantProfile {
				t.Fatalf("bfd=%s: got %+v, want Enabled=%v Profile=%q", tc.bfdJSON, ic.BFD, tc.wantEnabled, tc.wantProfile)
			}
		})
	}

	t.Run("ospfv3 interface profile", func(t *testing.T) {
		cfg, err := parseOSPFConfig(ospfSec(`{"ospf":{"router-id":"10.0.0.1","address-family":{"ipv6":{"areas":{"area":{"0":{"area-id":"0"}}},"interfaces":{"interface":{"eth0":{"area":"0","bfd":{"profile":"fast"}},"eth1":{"area":"0","bfd":{}},"eth2":{"area":"0","bfd":{"enabled":"false"}}}}}}}}`), nil)
		if err != nil {
			t.Fatalf("parseOSPFConfig: %v", err)
		}
		if cfg.V6 == nil {
			t.Fatal("address-family ipv6 not parsed")
		}
		if got := bfdIface(t, *cfg.V6, "eth0").BFD; !got.Enabled || got.Profile != "fast" {
			t.Errorf("v6 eth0 BFD = %+v, want Enabled=true Profile=fast", got)
		}
		if got := bfdIface(t, *cfg.V6, "eth1").BFD; !got.Enabled || got.Profile != "" {
			t.Errorf("v6 eth1 BFD = %+v, want Enabled=true Profile=''", got)
		}
		if got := bfdIface(t, *cfg.V6, "eth2").BFD; got.Enabled {
			t.Errorf("v6 eth2 BFD = %+v, want Enabled=false", got)
		}
	})
}
