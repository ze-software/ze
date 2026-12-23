// Design: docs/architecture/cli/command-namespacing.md -- features of the default instance that name an interface of another one
// Related: resolve.go -- ResolveBGPTree, which gives a peer the settings of its group

package bgpconfig

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// The blocks of a peer that hold an interface or an address.
const (
	blockConnectionLocal  = "connection/local"
	blockConnectionRemote = "connection/remote"
	blockConnectionBFD    = "connection/bfd"
)

// init declares the interfaces and the local addresses BGP names. It runs in
// the default network instance only, so a config that names an interface of
// another one, or an address only such interfaces hold, is refused.
func init() {
	var names, addresses []string
	for _, level := range []string{"bgp/peer/", "bgp/group/", "bgp/group/peer/"} {
		names = append(names, level+blockConnectionRemote+"/ip", level+blockConnectionBFD+"/interface")
		addresses = append(addresses, level+blockConnectionLocal+"/ip", level+configBlockSession+"/link-local")
	}
	addresses = append(addresses, "bgp/aggregate/next-hop")
	for _, use := range []ni.InterfaceUse{
		{Feature: "BGP", SchemaPaths: names, Kind: ni.InterfaceUseName, Values: peerInterfaceValues},
		{Feature: "BGP", SchemaPaths: addresses, Kind: ni.InterfaceUseLocalAddress, Values: localAddressValues},
	} {
		if err := ni.RegisterInterfaceUse(use); err != nil {
			panic("BUG: bgp: interface use: " + err.Error())
		}
	}
}

// peerLevel is one place of the config that holds the settings of a peer: a
// peer, a group, or a peer of a group.
type peerLevel struct {
	path   string
	fields map[string]any
}

// peerLevels answers each peerLevel as it is written. A setting a peer takes
// from its group is found at the group alone, and one that no peer takes counts
// too: it would be refused on the day a peer takes it.
func peerLevels(root map[string]any) []peerLevel {
	section := configvalue.Section(configRootBGP, root)
	levels := peerListLevels(section[configListPeer], "bgp peer ")
	for _, group := range configvalue.ListEntries(section[configListGroup]) {
		path := "bgp group " + configtext.QuoteCommandWord(group.Key)
		levels = append(levels, peerLevel{path: path, fields: group.Fields})
		levels = append(levels, peerListLevels(group.Fields[configListPeer], path+" peer ")...)
	}
	return levels
}

func peerListLevels(list any, prefix string) []peerLevel {
	var levels []peerLevel
	for _, peer := range configvalue.ListEntries(list) {
		levels = append(levels, peerLevel{path: prefix + configtext.QuoteCommandWord(peer.Key), fields: peer.Fields})
	}
	return levels
}

// peerInterfaceValues answers the zone of each peer address, such as eth0 in
// fe80::1%eth0, and the interface of each BFD session. A suspended session, or
// one in a mode that does not read the interface, counts too.
func peerInterfaceValues(root map[string]any) []ni.InterfaceUseValue {
	var values []ni.InterfaceUseValue
	for _, level := range peerLevels(root) {
		remote, isAddress := addressLeaf(configvalue.Section(blockConnectionRemote, level.fields), "ip")
		if isAddress && remote.Zone() != "" {
			values = append(values, ni.InterfaceUseValue{Value: remote.Zone(), Path: level.path + " connection remote ip"})
		}
		name, _ := configvalue.Section(blockConnectionBFD, level.fields)["interface"].(string) // an unset leaf names no interface
		if name != "" {
			values = append(values, ni.InterfaceUseValue{Value: name, Path: level.path + " connection bfd interface"})
		}
	}
	return values
}

// localAddressValues answers the addresses BGP expects this router to hold. The
// value `auto` names none.
func localAddressValues(root map[string]any) []ni.InterfaceUseValue {
	var values []ni.InterfaceUseValue
	add := func(block map[string]any, leaf, path string) {
		if _, isAddress := addressLeaf(block, leaf); isAddress {
			text, _ := block[leaf].(string) // addressLeaf found an address in it, so it is a string
			values = append(values, ni.InterfaceUseValue{Value: text, Path: path})
		}
	}
	for _, level := range peerLevels(root) {
		add(configvalue.Section(blockConnectionLocal, level.fields), "ip", level.path+" connection local ip")
		add(configvalue.Section(configBlockSession, level.fields), "link-local", level.path+" session link-local")
	}
	for _, aggregate := range configvalue.ListEntries(configvalue.Section(configRootBGP, root)["aggregate"]) {
		add(aggregate.Fields, "next-hop", "bgp aggregate "+configtext.QuoteCommandWord(aggregate.Key)+" next-hop")
	}
	return values
}

// addressLeaf answers the address leaf holds in block. It is false for an unset
// leaf and for a value that is no address, such as `auto` and `dynamic`.
func addressLeaf(block map[string]any, leaf string) (netip.Addr, bool) {
	text, _ := block[leaf].(string) // an unset leaf is no address
	address, err := netip.ParseAddr(text)
	return address, err == nil
}
