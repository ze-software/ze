// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface

package firewall

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// The input hook sees the device of an instance and never its member, so a rule
// that names a member would match nothing. The commit refuses such a rule, a
// flowtable on a member, and a tproxy listener on an address only a member holds.
func init() {
	for _, use := range []ni.InterfaceUse{{
		Feature: "a firewall rule",
		SchemaPaths: []string{
			"firewall/table/chain/term/when/input-interface",
			"firewall/table/chain/term/when/output-interface",
		},
		Kind:   ni.InterfaceUsePattern,
		Values: termInterfaces,
	}, {
		Feature:     "a firewall flowtable",
		SchemaPaths: []string{"firewall/table/flowtable/device"},
		Kind:        ni.InterfaceUseName,
		Values:      flowtableDevices,
	}, {
		Feature:     "a tproxy listener",
		SchemaPaths: []string{"firewall/table/chain/term/then/tproxy/to-address"},
		Kind:        ni.InterfaceUseLocalAddress,
		Values:      tproxyAddresses,
	}} {
		if err := ni.RegisterInterfaceUse(use); err != nil {
			panic("BUG: firewall: interface use: " + err.Error())
		}
	}
}

// configuredTerm is one term of the config, with the path an operator types.
type configuredTerm struct {
	path   string
	fields map[string]any
}

// configuredTerms answers every term of every chain, in a fixed order. No leaf
// disables a term, so each one counts.
func configuredTerms(root map[string]any) []configuredTerm {
	section, _ := root[ConfigRoot].(map[string]any) // no firewall block has no term
	var configured []configuredTerm
	for _, table := range configvalue.ListEntries(section["table"]) {
		tablePath := ConfigRoot + " table " + configtext.QuoteCommandWord(table.Key)
		for _, chain := range configvalue.ListEntries(table.Fields["chain"]) {
			chainPath := tablePath + " chain " + configtext.QuoteCommandWord(chain.Key)
			terms, err := configorder.Entries(chain.Fields, "term", "name")
			if err != nil { // parseChainWithDatasets reads the same list and refuses the config with this error
				continue
			}
			for _, term := range terms {
				configured = append(configured, configuredTerm{
					path:   chainPath + " term " + configtext.QuoteCommandWord(term.Key),
					fields: term.Map,
				})
			}
		}
	}
	return configured
}

// termInterfaces answers the interface names, patterns and groups the terms
// match. A group stays as written, because the check expands it.
func termInterfaces(root map[string]any) []ni.InterfaceUseValue {
	var values []ni.InterfaceUseValue
	for _, term := range configuredTerms(root) {
		when, _ := term.fields["when"].(map[string]any) // a term with no when block names no interface
		for _, leaf := range []string{"input-interface", "output-interface"} {
			name, _ := when[leaf].(string) // nor does a when block without the leaf
			if name == "" {
				continue
			}
			values = append(values, ni.InterfaceUseValue{Value: name, Path: term.path + " when " + leaf})
		}
	}
	return values
}

// flowtableDevices answers the devices of every flowtable.
func flowtableDevices(root map[string]any) []ni.InterfaceUseValue {
	section, _ := root[ConfigRoot].(map[string]any) // no firewall block has no flowtable
	var values []ni.InterfaceUseValue
	for _, table := range configvalue.ListEntries(section["table"]) {
		tablePath := ConfigRoot + " table " + configtext.QuoteCommandWord(table.Key)
		for _, flowtable := range configvalue.ListEntries(table.Fields["flowtable"]) {
			path := tablePath + " flowtable " + configtext.QuoteCommandWord(flowtable.Key) + " device"
			for _, device := range configvalue.LeafList(flowtable.Fields["device"]) {
				if device == "" {
					continue
				}
				values = append(values, ni.InterfaceUseValue{Value: device, Path: path})
			}
		}
	}
	return values
}

// tproxyAddresses answers the listener address of every tproxy action that has
// one.
func tproxyAddresses(root map[string]any) []ni.InterfaceUseValue {
	var values []ni.InterfaceUseValue
	for _, term := range configuredTerms(root) {
		then, _ := term.fields["then"].(map[string]any)     // a term with no then block has no action
		tproxy, _ := then["tproxy"].(map[string]any)        // nor has a then block with no tproxy block
		address, _ := tproxy["to-address"].(string)         // without the leaf the kernel chooses the address
		if _, err := netip.ParseAddr(address); err != nil { // no address: parseTProxyAction refuses any text here
			continue
		}
		values = append(values, ni.InterfaceUseValue{Value: address, Path: term.path + " then tproxy to-address"})
	}
	return values
}
