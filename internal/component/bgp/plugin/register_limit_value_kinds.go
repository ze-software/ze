// Design: docs/architecture/api/commands.md — per-command declarations: the BGP value kinds of `| limit` keys
// Related: register.go — the BGP subsystem registration this package also carries

package plugin

import (
	"errors"
	"net"
	"strconv"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The names of the BGP value kinds this file registers, the ones a BGP
// command's owner writes in command.PipeFilter.KeyKinds (or an external BGP
// plugin in key-values). This package registers them because it is present in
// every build that holds a BGP command and gone with ze_bgp, so
// internal/component/command holds no BGP word, and because the keys that name
// them belong to several BGP plugins, none of which may own a kind another
// names. The kinds BGP keys share with show rib (address-family,
// route-protocol, and the RIB kinds register_rib_value_kinds.go names) are
// registered by the system RIB (internal/component/sysrib), which is in every
// build, and BGP registers none of them.
const (
	// ValueKindIPPrefix is an IP prefix net.ParseCIDR accepts, answered as the
	// network it names.
	ValueKindIPPrefix = "ip-prefix"
	// ValueKindASNumber is an AS number in plain decimal or asdot, answered
	// in decimal.
	ValueKindASNumber = "as-number"
	// ValueKindNonzeroASNumber is ValueKindASNumber without AS 0.
	ValueKindNonzeroASNumber = "nonzero-as-number"
	// ValueKindPeerSelector is a selector naming one peer: an address or a
	// peer name.
	ValueKindPeerSelector = "peer-selector"
	// ValueKindPeerSelection is any peer selector selector.Parse accepts.
	ValueKindPeerSelection = "peer-selection"
	// ValueKindPeerName selects configured names, including names like as65001.
	ValueKindPeerName = "peer-name"
	// ValueKindPeerIP selects remote addresses, address lists and IPv4 patterns.
	ValueKindPeerIP = "peer-ip"
)

// examplePeerAddress is the Example the kinds naming a peer by its address
// share: one documentation address (RFC 5737 TEST-NET-1), so their help names
// the same peer.
const examplePeerAddress = "192.0.2.1"

func init() {
	command.RegisterValueKind(command.ValueKind{
		Name: ValueKindIPPrefix, Check: checkIPPrefix,
		Noun: "IP prefix", Plural: "IP prefixes", Example: "192.0.2.0/24",
		Form: "A prefix is an IPv4 or IPv6 address and a length, such as 192.0.2.0/24 or 2001:db8::/32",
	})
	command.RegisterValueKind(command.ValueKind{
		Name: ValueKindASNumber, Check: checkASNumber,
		Noun: "AS number", Plural: "AS numbers", Example: "64500",
		Form: "An AS number is a decimal number from 0 to 4294967295, or the asdot form X.Y",
	})
	command.RegisterValueKind(command.ValueKind{
		Name: ValueKindNonzeroASNumber, Check: checkNonzeroASNumber,
		Noun: "AS number", Plural: "AS numbers", Example: "64500",
		Form: "An AS number is a decimal number from 1 to 4294967295, or the asdot form X.Y; " +
			"AS 0 is reserved (RFC 7607)",
	})
	// textbuf.Buffer.String empties the buffer, so the sentence is read once
	// and the string shared by both forms.
	var peerNameBound textbuf.Buffer
	peerNameForm := peerNameBound.Str("a peer name is at most ").Int(selector.PeerNameLenMax).
		Str(" bytes").String()
	command.RegisterValueKind(command.ValueKind{
		Name: ValueKindPeerSelector, Check: checkPeerSelector,
		Noun: bgpKeyPeer, Plural: "peers", Example: examplePeerAddress,
		Form: "A peer is one peer's IP address, such as 192.0.2.1, or its configured name; " +
			"*, a list, an exclusion, as<N> and a glob select more than one peer; " +
			peerNameForm,
	})
	command.RegisterValueKind(command.ValueKind{
		Name: ValueKindPeerName, Check: checkPeerName, Belongs: addressTypedAsName,
		Noun: "peer name", Plural: "peer names", Example: "edge1",
		Form: "Use a configured name such as edge1 or !edge1 to exclude it. " +
			"Use | limit asn 65001 for the remote AS. A name must fit the configured limit of " +
			strconv.Itoa(selector.PeerNameLenMax) + " bytes",
	})
	command.RegisterValueKind(command.ValueKind{
		Name: ValueKindPeerIP, Check: checkPeerIP,
		Noun: "IP address", Plural: "IP addresses", Example: examplePeerAddress,
		Form: "Use a remote IP address, a comma-separated list of addresses, an IPv4 pattern " +
			"such as 192.0.2.*, or * for every peer. Use ! to exclude an address or pattern",
	})
	command.RegisterValueKind(command.ValueKind{
		Name: ValueKindPeerSelection, Check: checkPeerSelection,
		Noun: "peer selector", Plural: "peer selectors", Example: examplePeerAddress,
		Form: "A peer selector is *, an IP address, a comma-separated list of addresses, as<N>, " +
			"a glob such as 192.0.2.*, a peer name, or one of those after ! to exclude it; " +
			peerNameForm,
	})
}

// checkIPPrefix accepts what net.ParseCIDR accepts, the parse the RPKI handler
// made, and answers the network it names (`192.0.2.1/24` as `192.0.2.0/24`).
func checkIPPrefix(value string) (string, command.ValueVerdict, string) {
	_, network, err := net.ParseCIDR(value)
	if err != nil {
		return "", command.ValueMalformed, ""
	}
	return network.String(), command.ValueAccepted, ""
}

// reasonASNumberTooLarge is the reason an AS number kind gives a decimal number
// past 32 bits, which its form sentence would only restate as a range.
const reasonASNumberTooLarge = "The number is larger than 4294967295, the largest AS number"

// checkASNumber accepts what asn.Parse accepts, plain decimal from 0 to
// 4294967295 or asdot `X.Y`, and answers the decimal number. asn.Parse's error
// echoes the value, so the refusal gives its own reason (asNumberRefusal).
func checkASNumber(value string) (string, command.ValueVerdict, string) {
	number, err := asn.Parse(value)
	if err != nil {
		return "", command.ValueMalformed, asNumberRefusal(err)
	}
	var tb textbuf.Buffer
	return tb.Uint32(number).String(), command.ValueAccepted, ""
}

// asNumberRefusal reports decimal overflow from asn.Parse. The kind's form
// sentence covers other faults without echoing the operator's input.
func asNumberRefusal(err error) string {
	if errors.Is(err, strconv.ErrRange) {
		return reasonASNumberTooLarge
	}
	return ""
}

// checkNonzeroASNumber accepts what checkASNumber accepts except AS 0, which
// RFC 7607 reserves and the IRR handler refused. Its form sentence names that
// reservation, so AS 0 is refused with no reason of its own.
func checkNonzeroASNumber(value string) (string, command.ValueVerdict, string) {
	number, err := asn.Parse(value)
	if err != nil {
		return "", command.ValueMalformed, asNumberRefusal(err)
	}
	if number == 0 {
		return "", command.ValueMalformed, ""
	}
	var tb textbuf.Buffer
	return tb.Uint32(number).String(), command.ValueAccepted, ""
}

// checkPeerSelector accepts a selector naming one peer, an address or a peer
// name, the only forms the IRR handler's peer match (matchesIRRPeer) compares,
// and answers the address as netip.Addr prints it or the name as typed. `*`,
// an exclusion, a list, `as<N>` and a glob select more than one peer, so each
// is malformed here, as is a value selector.Parse refuses and a name longer
// than any configured peer's (peerNameTooLong).
func checkPeerSelector(value string) (string, command.ValueVerdict, string) {
	parsed, err := selector.Parse(value)
	if err != nil {
		return "", command.ValueMalformed, ""
	}
	if parsed.IsExclude() {
		return "", command.ValueMalformed, ""
	}
	switch parsed.SelectorKind() {
	case selector.KindAddr:
		return parsed.IP().String(), command.ValueAccepted, ""
	case selector.KindName:
		if peerNameTooLong(parsed) {
			return "", command.ValueMalformed, ""
		}
		return parsed.NameValue(), command.ValueAccepted, ""
	case selector.KindAll, selector.KindAddrs, selector.KindASN, selector.KindGlob:
		return "", command.ValueMalformed, ""
	}
	// The selector kinds are open to a later addition; one this check does not
	// name selects no single peer it can vouch for.
	return "", command.ValueMalformed, ""
}

// checkPeerSelection accepts every selector selector.Parse accepts, except a
// peer name longer than any configured peer's, and answers it as typed: the
// handler that reads it parses it again into the peers it selects.
func checkPeerSelection(value string) (string, command.ValueVerdict, string) {
	parsed, err := selector.Parse(value)
	if err != nil {
		return "", command.ValueMalformed, ""
	}
	if peerNameTooLong(parsed) {
		return "", command.ValueMalformed, ""
	}
	return value, command.ValueAccepted, ""
}

func checkPeerName(value string) (string, command.ValueVerdict, string) {
	sel, err := selector.ParsePeerName(value)
	if err != nil {
		return "", command.ValueMalformed, ""
	}
	return sel.String(), command.ValueAccepted, ""
}

func addressTypedAsName(value string) (key, why string) {
	if _, err := selector.ParsePeerIP(value); err != nil {
		return "", ""
	}
	return "ip", "The name key selects a configured peer name. Use the ip key for remote addresses"
}

func checkPeerIP(value string) (string, command.ValueVerdict, string) {
	sel, err := selector.ParsePeerIP(value)
	if err != nil {
		return "", command.ValueMalformed, ""
	}
	return sel.String(), command.ValueAccepted, ""
}

// peerNameTooLong reports whether parsed names a peer, excluded or not, by a
// name longer than selector.PeerNameLenMax. Config refuses such a name for
// every peer, so the selector could select none: refused at the key, it is
// never answered as a stream or a table with no peer in it. Only a name is
// bounded here; an address, a list of addresses, as<N>, a glob and * are
// bounded by their own form.
func peerNameTooLong(parsed *selector.Selector) bool {
	if parsed.SelectorKind() != selector.KindName {
		return false
	}
	return len(parsed.NameValue()) > selector.PeerNameLenMax
}
