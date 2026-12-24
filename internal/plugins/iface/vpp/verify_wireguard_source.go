// Design: docs/architecture/iface/README.md -- the source address a WireGuard interface needs on VPP
// Related: register_wireguard_validator.go -- registers verifyWireguardSourceTree as an original-tree validator
// Related: verify_wireguard.go -- activeWireguardInterfaces, resolveInterfaceBackend
// Related: wireguard.go -- ensureWireguardInterface gives VPP the address

package ifacevpp

import (
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// wireguardSourceValidatorName is the original-tree validator name of
	// verifyWireguardSourceTree.
	wireguardSourceValidatorName = "iface-vpp-wireguard-source"

	wireguardSourceLeaf = "source-address"
	// wireguardSourceWhy is measured on VPP v26.06: an interface made with no
	// source sends its handshakes from 0.0.0.0, and none completes.
	wireguardSourceWhy = "VPP sends the encapsulated packets from the address it is given and chooses none itself"
)

// verifyWireguardSourceTree refuses a WireGuard interface under interface
// backend vpp that VPP could not send from: one with no source-address, one
// whose source-address is not an address of a router, and one with a peer whose
// endpoint is of the other family. It judges the whole tree at commit, reload,
// boot and `ze config validate`.
//
// Safe for concurrent use. It does not modify tree.
func verifyWireguardSourceTree(tree *config.Tree) error {
	// refuse-by-default: guards config.ValidateCustomSections -- a nil tree carries no configuration to check
	if tree == nil {
		return nil
	}
	ifaceTree := tree.GetContainer("interface")
	// refuse-by-default: guards config.ValidateCustomSections -- no interface container means no WireGuard interface
	if ifaceTree == nil {
		return nil
	}
	// refuse-by-default: guards config.ValidateCustomSections -- an inactive interface container configures no WireGuard interface
	if ifaceTree.IsInactive() {
		return nil
	}
	names := activeWireguardInterfaces(ifaceTree)
	if len(names) == 0 {
		return nil
	}
	backend, err := resolveInterfaceBackend(ifaceTree)
	if err != nil {
		return err
	}
	if backend != backendVPP {
		return nil
	}
	entries := ifaceTree.GetList(wireguardNodeName)
	for _, name := range names {
		if err := verifyWireguardSource(name, entries[name]); err != nil {
			return err
		}
	}
	return nil
}

// verifyWireguardSource judges the entry of one WireGuard interface.
func verifyWireguardSource(name string, entry *config.Tree) error {
	text := activeLeaf(entry, wireguardSourceLeaf)
	if text == "" {
		return wireguardSourceRefusal(name, " has no source-address under interface backend vpp", wireguardSourceWhy)
	}
	source, err := netip.ParseAddr(text)
	if err != nil {
		return wireguardSourceRefusal(name, " has a source-address that is not an IP address", err.Error())
	}
	if source.IsUnspecified() {
		return wireguardSourceRefusal(name, " has the unspecified address as its source-address", wireguardSourceWhy)
	}
	if source.IsMulticast() {
		return wireguardSourceRefusal(name, " has a multicast address as its source-address", "a router cannot send from a multicast address")
	}
	if source.Is4In6() {
		return wireguardSourceRefusal(name, " has an IPv4 address in IPv6 form as its source-address", "VPP takes an IPv4 address in dotted form only")
	}
	return verifyWireguardEndpoints(name, source, entry.GetList("peer"))
}

// verifyWireguardEndpoints refuses an enabled peer whose endpoint is of another
// family than source.
func verifyWireguardEndpoints(name string, source netip.Addr, peers map[string]*config.Tree) error {
	peerNames := make([]string, 0, len(peers))
	for peerName := range peers {
		peerNames = append(peerNames, peerName)
	}
	slices.Sort(peerNames)
	for _, peerName := range peerNames {
		endpoint, configured := wireguardEndpoint(peers[peerName])
		if !configured {
			continue
		}
		if endpoint.Unmap().Is4() == source.Is4() {
			continue
		}
		var tb textbuf.Buffer
		problem := tb.Str("interface wireguard ").Str(name).Str(" peer ").Str(peerName).
			Str(" has endpoint ").Str(endpoint.String()).
			Str(", which cannot be reached from source-address ").Str(source.String()).String()
		return opererr.New(problem,
			"VPP keeps one source address for the interface, so the endpoint of each peer must be of the same family. Put the peers of the other family on a second WireGuard interface",
			"delete interface wireguard "+name+" peer "+peerName)
	}
	return nil
}

// wireguardEndpoint answers the endpoint address of a peer. The second value is
// false for a peer that is not sent to: one that is inactive or disabled, or
// that names no endpoint. An address that does not parse is refused by the
// interface component, which parses it for every backend.
func wireguardEndpoint(peer *config.Tree) (netip.Addr, bool) {
	if peer == nil {
		return netip.Addr{}, false
	}
	if peer.IsInactive() {
		return netip.Addr{}, false
	}
	if _, disabled := peer.Get("disable"); disabled && !peer.IsLeafInactive("disable") {
		return netip.Addr{}, false
	}
	endpoint := peer.GetContainer("endpoint")
	if endpoint == nil {
		return netip.Addr{}, false
	}
	if endpoint.IsInactive() {
		return netip.Addr{}, false
	}
	address, err := netip.ParseAddr(activeLeaf(endpoint, "ip"))
	return address, err == nil
}

// activeLeaf answers the value of a leaf, and "" when it is absent or inactive.
func activeLeaf(tree *config.Tree, leaf string) string {
	if tree == nil {
		return ""
	}
	if tree.IsLeafInactive(leaf) {
		return ""
	}
	value, _ := tree.Get(leaf)
	return value
}

// wireguardSourceRefusal names the interface, and the command that gives it an
// address of this router.
func wireguardSourceRefusal(name, problem, why string) error {
	return opererr.New("interface wireguard "+name+problem, why,
		"set interface wireguard "+name+" source-address <address of this router>")
}
