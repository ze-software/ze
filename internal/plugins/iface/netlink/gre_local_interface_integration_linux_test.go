// Design: docs/features/interfaces.md -- Tunnel configuration
// Related: gre_key_integration_linux_test.go -- greSpec and requireGRESent
// Related: tunnel_linux.go -- buildTunnelLink, which resolves the local endpoint

//go:build linux

package ifacenetlink

import (
	"bytes"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/test/userns"
)

// TestGREWithALocalInterface sends a packet through a gre and a gretap tunnel
// whose local endpoint is an interface and not an address.
//
// VALIDATES: the kernel gets the IPv4 kind the config names, and the outer
// source is the address of the interface.
// PREVENTS: a gre tunnel the netlink library asks for as ip6gre, because it
// names the kind after the family of a local address that is not there. The
// kernel then refuses the IPv4 remote.
func TestGREWithALocalInterface(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	for _, kind := range []iface.TunnelKind{iface.TunnelKindGRE, iface.TunnelKindGRETap} {
		t.Run(kind.String(), func(t *testing.T) {
			withTunnelNetNS(t, func(b iface.Backend) {
				lab := newTunnelLab(t, b, labUnderlayMTU)
				spec := greSpec(kind, greKey{})
				spec.LocalAddress, spec.LocalInterface = "", lab.under.name
				outer := requireGRESent(t, lab, spec)
				if want := labRouter4.AsSlice(); !bytes.Equal(outer[12:16], want) {
					t.Errorf("outer source = %v, want %v", outer[12:16], want)
				}
			})
		})
	}
}
