//go:build ze_bgp

// Design: docs/architecture/config/syntax.md -- NLRI grammar.
package cli

import (
	"bytes"
	"strings"
	"testing"
)

// VALIDATES: The virtual router's single announcement folds to a readable
// command with the same meaning as a row written with named YANG fields.
// PREVENTS: The screen quoting the operation and prefix as one value.
func TestConfigShowNLRI(t *testing.T) {
	const want = "nlri ipv4/unicast add 192.0.2.0/24"
	for _, row := range []string{
		want,
		"nlri { ipv4/unicast add 192.0.2.0/24; }",
		"nlri ipv4/unicast { operation add; ipv4-prefix [ 192.0.2.0/24 ]; }",
	} {
		path := writeTestConfig(t, "bgp { peer r2 { update { "+row+" } } }")
		var out bytes.Buffer
		if status := showConfig(&out, []string{path, "bgp", "peer", "r2"}); status != exitOK {
			t.Fatalf("show %s returned %d: %s", row, status, out.String())
		}
		if !strings.Contains(out.String(), want) {
			t.Errorf("show %s: want %q in %q", row, want, out.String())
		}
	}
}

// VALIDATES: The YANG mandatory walk and the route loader agree about
// markers and updates even when the operator supplies named fields.
// PREVENTS: Invalid named-field NLRI rows failing silently or for the wrong reason.
func TestConfigValidateNLRIPayload(t *testing.T) {
	for _, tc := range []struct {
		row      string
		valid    bool
		wantDiag string
	}{
		{"l2vpn/evpn eor", true, ""},
		{"ipv4/unicast { operation eor; }", true, ""},
		{"ipv4/unicast { operation add; }", false, "ipv4-prefix"},
		{"ipv4/unicast { operation del; }", false, "ipv4-prefix"},
		{"ipv4/unicast { operation eor; ipv4-prefix [ 192.0.2.0/24 ]; }", false, "eor takes no payload"},
	} {
		body := strings.Replace(validConfig, "peer peer1 {", "peer peer1 { update { nlri "+tc.row+" }", 1)
		result := runValidation(body, "nlri.conf")
		if result.Valid != tc.valid {
			t.Errorf("%s: valid = %t, diagnostics = %v", tc.row, result.Valid, result.Diagnostics)
			continue
		}
		if tc.wantDiag != "" {
			matched := false
			for _, d := range result.Diagnostics {
				if strings.Contains(d.Message, tc.wantDiag) {
					matched = true
					break
				}
			}
			if !matched {
				t.Errorf("%s: diagnostics = %v, want message containing %q", tc.row, result.Diagnostics, tc.wantDiag)
			}
		}
	}
}
