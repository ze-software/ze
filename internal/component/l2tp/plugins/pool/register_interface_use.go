// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: dns_source.go -- parsePoolSources, the parser of the same blocks

package l2tppool

import (
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/dnssource"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// Ze gives the DNS servers it learns on an interface of a named instance to no
// service of the default one. So a pool cannot offer servers from such an
// interface, and the commit refuses it.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature: "the DNS server list of an L2TP pool",
		SchemaPaths: []string{
			"l2tp/pool/ipv4/dns-source/received-interface",
			"l2tp/pool/named-pool/dns-source/received-interface",
		},
		Kind:   ni.InterfaceUseName,
		Values: receivedInterfaceUses,
	}); err != nil {
		panic("BUG: l2tp-pool: interface use: " + err.Error())
	}
}

// receivedInterfaceUses answers the interfaces whose learned DNS servers the
// default pool and each named pool offer.
func receivedInterfaceUses(root map[string]any) []ni.InterfaceUseValue {
	pools := configvalue.Section(configRootL2TP+"/pool", root)
	values := poolReceivedUses(configvalue.Section("ipv4", pools), poolDNSSourcePath)
	for _, pool := range configvalue.ListEntries(pools["named-pool"]) {
		path := "l2tp pool named-pool " + configtext.QuoteCommandWord(pool.Key) + " dns-source"
		values = append(values, poolReceivedUses(pool.Fields, path)...)
	}
	return values
}

// poolReceivedUses reads the dns-source block of one pool. path is its config
// path, as an operator types it.
func poolReceivedUses(pool map[string]any, path string) []ni.InterfaceUseValue {
	source := configvalue.Section(dnssource.ContainerKey, pool)
	var values []ni.InterfaceUseValue
	for _, name := range configvalue.LeafList(source["received-interface"]) {
		if name == "" {
			continue
		}
		values = append(values, ni.InterfaceUseValue{Value: name, Path: path + " received-interface"})
	}
	return values
}
