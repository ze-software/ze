// Design: docs/research/vpp-deployment-reference.md -- shared ze:<name> interface tag helper

package vpp

import "testing"

// VALIDATES: InterfaceTag and InterfaceTagName round-trip configured interface
// names, trim embedded NUL C-string padding, and reject foreign or empty tags.
// PREVENTS: divergence between iface/vpp tag writing and firewall/vpp tag reading.
func TestInterfaceTagRoundTrip(t *testing.T) {
	if got := InterfaceTag("wan0"); got != "ze:wan0" {
		t.Fatalf("InterfaceTag(wan0) = %q, want %q", got, "ze:wan0")
	}
	for _, tc := range []struct {
		tag    string
		want   string
		wantOK bool
	}{
		{"ze:wan0", "wan0", true},
		{"ze:wan0\x00\x00\x00", "wan0", true},
		{"ze:eth0.100\x00trailing", "eth0.100", true},
		{"ze:", "", false},
		{"ze:\x00ignored", "", false},
		{"other:wan0", "", false},
		{"wan0", "", false},
		{"", "", false},
	} {
		got, ok := InterfaceTagName(tc.tag)
		if ok != tc.wantOK || got != tc.want {
			t.Errorf("InterfaceTagName(%q) = (%q, %v), want (%q, %v)", tc.tag, got, ok, tc.want, tc.wantOK)
		}
	}
}
