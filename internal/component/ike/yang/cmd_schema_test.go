package yang

import (
	"strings"
	"testing"
)

// TestIPsecCmdSchemaOwnsShowVPNIPsec is the owner half of the self-containment
// invariant: the central show schema must NOT declare `show vpn ipsec ...`, and
// this package MUST. See ai/rules/plugins.md.
func TestIPsecCmdSchemaOwnsShowVPNIPsec(t *testing.T) {
	src := ZeIPsecCmd.SourceText()
	for _, want := range []string{
		`ze:command "ze-ike:show-vpn-ipsec"`,
		`ze:command "ze-ike:show-vpn-ipsec-dataplane-sa"`,
		`ze:command "ze-ike:show-vpn-ipsec-dataplane-policy"`,
		`ze:command "ze-ike:show-vpn-ipsec-dataplane-drift"`,
		`ze:command "ze-ike:monitor-vpn-ipsec"`,
		`ze:command "ze-ike:clear-vpn-ipsec-sa"`,
		`ze:command "ze-ike:clear-vpn-ipsec-sa-peer"`,
		"container vpn",
		"container ipsec",
		"container dataplane",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("ze-ipsec-cmd.yang must declare %q so removing the ike component removes the vpn ipsec surface", want)
		}
	}
	for _, retired := range []string{
		`ze:command "ze-ike:show-vpn-ipsec-sa"`,
		`ze:command "ze-ike:show-vpn-ipsec-status"`,
		`ze:command "ze-ike:show-vpn-ipsec-peer"`,
		"leaf spi",
	} {
		if strings.Contains(src, retired) {
			t.Errorf("ze-ipsec-cmd.yang must not declare retired %q", retired)
		}
	}
}
