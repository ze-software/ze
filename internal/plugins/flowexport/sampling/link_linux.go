// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- the interface a sample came from
// Related: sample.go -- Link
// Related: tc_linux.go -- SetupSampling, which samples the interface

//go:build linux

package sampling

import (
	"fmt"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/component/iface"
)

// ResolveLink answers the Linux kernel interface that has a logical name, or an
// error when the active backend is not "kernel" or Ze cannot export samples
// from its type.
func ResolveLink(ifaceName string) (Link, error) {
	binding, err := iface.ResolveForBackend("kernel", ifaceName)
	if err != nil {
		return Link{}, fmt.Errorf("sampling: interface %q not found: %w", ifaceName, err)
	}
	idx, err := binding.KernelIndex()
	if err != nil {
		return Link{}, fmt.Errorf("sampling: interface %q not found: %w", ifaceName, err)
	}
	found, err := netlink.LinkByIndex(idx)
	if err != nil {
		return Link{}, fmt.Errorf("sampling: read the type of interface %q: %w", ifaceName, err)
	}
	link, err := linkOf(ifaceName, found.Attrs())
	if err != nil {
		return Link{}, fmt.Errorf("%w; remove it from \"flow-export sampling\"", err)
	}
	return link, nil
}

// ListLinks answers every interface of this host. It is for a sample from an
// interface Ze did not set up.
func ListLinks() ([]HostLink, error) {
	links, err := netlink.LinkList()
	if err != nil {
		return nil, fmt.Errorf("sampling: list the interfaces: %w", err)
	}
	all := make([]HostLink, len(links))
	for i, link := range links {
		attrs := link.Attrs()
		all[i].Link, all[i].Refusal = linkOf(attrs.Name, attrs)
	}
	return all, nil
}

// linkOf classifies an interface by what its samples start with. The link has its
// index and name also when the type is refused. act_sample
// copies from the MAC header, and pushes it back first except on the header-less
// types that tcf_sample_dev_ok_push names (net/sched/act_sample.c). On a PPP
// interface the MAC header is empty (drivers/net/ppp/ppp_generic.c,
// ppp_receive_nonmp_frame), so its samples start at the IP header too. The
// strings are the ones the netlink library gives the ARPHRD_* numbers; it has
// none for ARPHRD_IP6GRE (823).
func linkOf(name string, attrs *netlink.LinkAttrs) (Link, error) {
	link := Link{Index: uint32(attrs.Index), Name: name} //nolint:gosec // ifindex is a positive kernel value
	switch attrs.EncapType {
	case "ether", "loopback":
		link.Ethernet = true
		return link, nil
	case "none", "ppp", "ipip", "tunnel6", "sit", "gre", "unknown823":
		return link, nil
	}
	return link, fmt.Errorf("sampling: interface %q has link type %q, and Ze exports samples only from Ethernet interfaces and from IP tunnels", name, attrs.EncapType)
}
