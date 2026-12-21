// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- the interface a sample came from

//go:build linux

package sampling

import (
	"strings"
	"testing"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"
)

// VALIDATES: each link type Linux gives is sampled from the header its packets
// start with, and a type with another header is refused by name. The types are the
// kernel's ARPHRD_* numbers, through the library that names them.
// PREVENTS: a WireGuard, tun, PPP or tunnel interface taken for Ethernet, and an
// InfiniBand one exported under a header it does not have.
func TestLinkOfLinkType(t *testing.T) {
	for _, tt := range []struct {
		name     string
		arphrd   uint16
		ethernet bool
		refused  bool
	}{
		{name: "Ethernet", arphrd: unix.ARPHRD_ETHER, ethernet: true},
		{name: "loopback", arphrd: unix.ARPHRD_LOOPBACK, ethernet: true},
		{name: "WireGuard and tun", arphrd: unix.ARPHRD_NONE},
		{name: "PPP", arphrd: unix.ARPHRD_PPP},
		{name: "IPIP", arphrd: unix.ARPHRD_TUNNEL},
		{name: "IP over IPv6", arphrd: unix.ARPHRD_TUNNEL6},
		{name: "SIT", arphrd: unix.ARPHRD_SIT},
		{name: "GRE", arphrd: unix.ARPHRD_IPGRE},
		{name: "GRE over IPv6", arphrd: unix.ARPHRD_IP6GRE},
		{name: "InfiniBand", arphrd: unix.ARPHRD_INFINIBAND, refused: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			info := &nl.IfInfomsg{IfInfomsg: unix.IfInfomsg{Type: tt.arphrd}}
			link, err := linkOf("port0", &netlink.LinkAttrs{Index: 70000, EncapType: info.EncapType()})
			if tt.refused {
				if err == nil {
					t.Fatalf("link type %s is accepted, want a refusal", info.EncapType())
				}
				if !strings.Contains(err.Error(), "port0") {
					t.Errorf("the refusal does not name the interface: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if want := (Link{Index: 70000, Name: "port0", Ethernet: tt.ethernet}); link != want {
				t.Errorf("link = %+v, want %+v", link, want)
			}
		})
	}
}
