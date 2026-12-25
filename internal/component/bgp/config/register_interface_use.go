// Design: docs/architecture/cli/command-namespacing.md -- features of the default instance that name an interface of another one
// Related: resolve.go -- ResolveBGPTree, which gives a peer the settings of its group
// Related: local_address_removed.go -- verifyLocalAddressKept, which reads localAddressUses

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
	levels := []string{"bgp/peer/", "bgp/group/", "bgp/group/peer/"}
	names := make([]string, 0, 2*len(levels))
	addresses := make([]string, 0, 2*len(levels)+1)
	for _, level := range levels {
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
	path string
	// name is the key of the peer or the group.
	name string
	// group says that the level is a group and not a peer.
	group  bool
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
		levels = append(levels, peerLevel{path: path, name: group.Key, group: true, fields: group.Fields})
		levels = append(levels, peerListLevels(group.Fields[configListPeer], path+" peer ")...)
	}
	return levels
}

func peerListLevels(list any, prefix string) []peerLevel {
	peers := configvalue.ListEntries(list)
	levels := make([]peerLevel, 0, len(peers))
	for _, peer := range peers {
		levels = append(levels, peerLevel{path: prefix + configtext.QuoteCommandWord(peer.Key), name: peer.Key, fields: peer.Fields})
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

// localAddressKind says what BGP does with a local address. Zero is invalid.
type localAddressKind uint8

const (
	localAddressUnspecified localAddressKind = iota
	// localAddressPeer is the source and the listen address of one session.
	localAddressPeer
	// localAddressGroup is that of each session of a group that names no other.
	localAddressGroup
	// localAddressLinkLocal is the link-local next hop of announced routes.
	localAddressLinkLocal
	// localAddressAggregate is the next hop of an aggregate.
	localAddressAggregate
)

// localAddressUse is one value of the config that names an address BGP expects
// this router to hold.
type localAddressUse struct {
	kind    localAddressKind
	address netip.Addr
	// text is the address as configured.
	text string
	// path is the config path of the value, and owner that of the peer, the group
	// or the aggregate it belongs to, as an operator types them.
	path  string
	owner string
	// name is the key of the owner.
	name string
}

// localAddressUses answers the addresses BGP expects this router to hold. The
// value `auto` names none.
func localAddressUses(root map[string]any) []localAddressUse {
	var uses []localAddressUse
	add := func(block map[string]any, leaf string, use localAddressUse) {
		address, isAddress := addressLeaf(block, leaf)
		if !isAddress {
			return
		}
		use.address = address
		use.text, _ = block[leaf].(string) // addressLeaf found an address in it, so it is a string
		uses = append(uses, use)
	}
	for _, level := range peerLevels(root) {
		kind := localAddressPeer
		if level.group {
			kind = localAddressGroup
		}
		add(configvalue.Section(blockConnectionLocal, level.fields), "ip", localAddressUse{
			kind: kind, path: level.path + " connection local ip", owner: level.path, name: level.name,
		})
		add(configvalue.Section(configBlockSession, level.fields), "link-local", localAddressUse{
			kind: localAddressLinkLocal, path: level.path + " session link-local", owner: level.path, name: level.name,
		})
	}
	for _, aggregate := range configvalue.ListEntries(configvalue.Section(configRootBGP, root)["aggregate"]) {
		owner := "bgp aggregate " + configtext.QuoteCommandWord(aggregate.Key)
		add(aggregate.Fields, "next-hop", localAddressUse{
			kind: localAddressAggregate, path: owner + " next-hop", owner: owner, name: aggregate.Key,
		})
	}
	return uses
}

// localAddressValues answers localAddressUses in the form of an InterfaceUse.
func localAddressValues(root map[string]any) []ni.InterfaceUseValue {
	uses := localAddressUses(root)
	values := make([]ni.InterfaceUseValue, 0, len(uses))
	for _, use := range uses {
		values = append(values, ni.InterfaceUseValue{Value: use.text, Path: use.path})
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
