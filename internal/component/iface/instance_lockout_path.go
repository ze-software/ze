// Design: docs/architecture/config/yang-config-design.md -- Management commit lockout guard
// Related: instance_lockout.go -- refuseSessionInterfaceMove, which compares the path with the moved interfaces
// Related: tunnel.go -- TunnelInfo, the outer addresses of a kernel tunnel
// Related: wireguard.go -- WireguardSpec, the peers and their endpoints

package iface

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
)

// outerAddresses are the two ends of the packets a tunnel sends. local is invalid when the
// tunnel does not fix it.
type outerAddresses struct {
	local  netip.Addr
	remote netip.Addr
}

// sessionPath answers the devices that the answers to remote need, nearest first: the
// device they leave by and, when that is a tunnel, the devices of its outer packets, down
// to one that is no tunnel. With an error it answers the devices found so far.
//
// The parent of a VLAN is not on the path, because the VLAN keeps its instance when its
// parent moves. The walk goes through it only to find a tunnel below.
func sessionPath(remote netip.Addr, infos []InterfaceInfo) ([]string, error) {
	device, err := sessionDevice(remote, infos)
	if err != nil {
		return nil, err
	}
	path := []string{device}
	target := remote
	// Each step goes to another device, so more steps than devices is a circle.
	for range len(infos) + 1 {
		at := slices.IndexFunc(infos, func(info InterfaceInfo) bool { return info.Name == device })
		if at < 0 {
			return path, nil
		}
		link := &infos[at]
		below := slices.IndexFunc(infos, func(info InterfaceInfo) bool {
			return link.ParentIndex != 0 && info.Index == link.ParentIndex
		})
		if link.Type == linkTypeVLAN {
			// A parent that is not listed is in another namespace, so no commit moves it.
			if below < 0 {
				return path, nil
			}
			device = infos[below].Name
			continue
		}
		if !isTunnelLink(link.Type) {
			return path, nil
		}
		outer, err := tunnelOuter(link, target)
		if err != nil {
			return path, err
		}
		for i := range infos {
			if deviceHoldsAddress(&infos[i], outer.local) {
				path = append(path, infos[i].Name)
			}
		}
		target = outer.remote
		if below >= 0 {
			device = infos[below].Name
		} else if device, err = sessionDevice(target, infos); err != nil {
			return path, fmt.Errorf("outer packets of tunnel %s: %w", link.Name, err)
		}
		path = append(path, device)
	}
	return path, errors.New("the tunnels that carry this session go round in a circle")
}

// isTunnelLink reports whether the kernel sends the packets of a device of this type
// inside others.
func isTunnelLink(linkType string) bool {
	if linkType == zeTypeWireguard {
		return true
	}
	if linkType == zeTypeXFRM {
		return true
	}
	return kernelTunnelKinds[linkType]
}

// tunnelOuter answers the outer addresses of the packets that tunnel link sends to target.
func tunnelOuter(link *InterfaceInfo, target netip.Addr) (outerAddresses, error) {
	if link.Type == zeTypeXFRM {
		// The addresses are in the IPsec policies, which the interface backend does not read.
		return outerAddresses{}, fmt.Errorf("the far end of IPsec interface %s is not known", link.Name)
	}
	backend, err := backendOrErr()
	if err != nil {
		return outerAddresses{}, err
	}
	if link.Type == zeTypeWireguard {
		device, err := backend.GetWireguardDevice(link.Name)
		if err != nil {
			return outerAddresses{}, fmt.Errorf("read the peers of WireGuard interface %s: %w", link.Name, err)
		}
		remote, err := wireguardEndpoint(device.Peers, target)
		if err != nil {
			return outerAddresses{}, fmt.Errorf("WireGuard interface %s: %w", link.Name, err)
		}
		return outerAddresses{remote: remote}, nil
	}
	tunnel, err := backend.GetTunnelInfo(link.Name)
	if err != nil {
		return outerAddresses{}, fmt.Errorf("read the far end of tunnel %s: %w", link.Name, err)
	}
	if tunnel.Remote.IsValid() && !tunnel.Remote.IsUnspecified() {
		return outerAddresses{local: tunnel.Local, remote: tunnel.Remote}, nil
	}
	return outerAddresses{}, fmt.Errorf("tunnel %s has no fixed far end", link.Name)
}

// wireguardEndpoint answers the endpoint of the peer that WireGuard sends target to: the
// one with the longest allowed prefix that holds it.
func wireguardEndpoint(peers []WireguardPeerSpec, target netip.Addr) (netip.Addr, error) {
	target = target.WithZone("")
	longest, endpoint := -1, ""
	for i := range peers {
		for _, allowed := range peers[i].AllowedIPs {
			prefix, err := netip.ParsePrefix(allowed)
			if err != nil {
				return netip.Addr{}, fmt.Errorf("allowed address %q: %w", allowed, err)
			}
			if prefix.Contains(target) && prefix.Bits() > longest {
				longest, endpoint = prefix.Bits(), peers[i].EndpointIP
			}
		}
	}
	if longest < 0 {
		return netip.Addr{}, fmt.Errorf("no peer is allowed address %s", target)
	}
	if endpoint == "" {
		return netip.Addr{}, fmt.Errorf("the peer of address %s has no endpoint", target)
	}
	return netip.ParseAddr(endpoint)
}

// deviceHoldsAddress reports whether addr is an address of the device of info. A link-local
// address is on every link, so its zone says which device holds it.
func deviceHoldsAddress(info *InterfaceInfo, addr netip.Addr) bool {
	if zone := addr.Zone(); zone != "" {
		return zone == info.Name
	}
	if !addr.IsValid() {
		return false
	}
	return slices.ContainsFunc(info.Addresses, func(held AddrInfo) bool {
		own, err := netip.ParseAddr(held.Address)
		return err == nil && own.Unmap() == addr.Unmap()
	})
}
