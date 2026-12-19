// Design: docs/architecture/api/commands.md -- per-command declarations: value kinds of `| limit` keys
// Related: show_route.go -- `show route | limit prefix`, typed route-prefix
// Related: show_neighbor.go -- `show neighbor | limit family`, typed neighbor-family
// Related: show_interface.go -- `show interface | limit type`, typed interface-type
//
// The value kinds the interface component owns. route-prefix and
// neighbor-family accept exactly the values their `| limit` key's handler
// accepted before the dispatcher judged them (AC-13 of
// spec-cli-command-rationalization-families). interface-type accepts every type
// word Ze knows and every link type the host has now.

package cmd

import (
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/iface"
)

const (
	// valueKindRoutePrefix is an IP prefix or the word default, the values
	// `show route | limit prefix` narrows the kernel table by.
	valueKindRoutePrefix = "route-prefix"
	// valueKindNeighborFamily is one of the words iface.ParseNeighborFamily
	// accepts, the values `show neighbor | limit family` takes.
	valueKindNeighborFamily = "neighbor-family"
	// valueKindInterfaceType is a type Ze knows, or the link type of an
	// interface present now: the values `show interface | limit type`
	// filters by.
	valueKindInterfaceType = "interface-type"

	// routePrefixDefault is the word `show route | limit prefix` takes for
	// the default route of either family; the backends compare it as typed.
	routePrefixDefault = "default"
)

func init() {
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindRoutePrefix, Check: checkRoutePrefix,
		Noun: "route prefix", Plural: "route prefixes", Example: "10.0.0.0/8",
		Form: "A route prefix is an IP prefix such as 10.0.0.0/8 or 2001:db8::/32, or the word default",
	})
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindNeighborFamily, Check: checkNeighborFamily,
		Noun: "neighbor family", Plural: "neighbor families", Example: "ipv4",
		Enumerate: iface.NeighborFamilyTokens,
	})
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindInterfaceType, Check: checkInterfaceType,
		Noun: "interface type", Plural: "interface types", Example: "device",
		Enumerate: interfaceTypes,
	})
}

// checkRoutePrefix accepts the word default, exactly as typed, and what
// netip.ParsePrefix accepts, answered as it prints. The prefix is not masked:
// the backends compare the filter with each route's destination as text, and
// the handler passed the parsed prefix through unmasked.
func checkRoutePrefix(value string) (string, command.ValueVerdict, string) {
	if value == routePrefixDefault {
		return value, command.ValueAccepted, ""
	}
	prefix, err := netip.ParsePrefix(value)
	if err != nil {
		return "", command.ValueMalformed, ""
	}
	return prefix.String(), command.ValueAccepted, ""
}

// checkNeighborFamily accepts a word iface.ParseNeighborFamily accepts, the
// one reader of those words, so the kind and the handler cannot disagree.
func checkNeighborFamily(value string) (string, command.ValueVerdict, string) {
	if _, known := iface.ParseNeighborFamily(value); !known {
		return "", command.ValueUnknown, ""
	}
	return value, command.ValueAccepted, ""
}

// checkInterfaceType accepts, without regard to case and answered lowercased, a
// type Ze knows (iface.KnownInterfaceTypes) and the link type of an interface
// the backend lists now. The first needs no interface of that type: `ethernet`
// on a host with no Ethernet port is a question with an empty answer, not an
// unknown word. The second is live state, so the check reads it where it runs.
//
// When the list cannot be read (no backend in this process, as in a CLI client
// that judges the line before sending it, or a backend fault), the check
// cannot answer and the value goes on as typed. The query reads the list after
// its route loaded a backend (iface.ShowInterfaceQuery). It asks this kind
// again when no listed interface has the type and Ze does not know it, and
// reports a backend fault by name, so an unreadable list is never answered as
// an unknown type.
func checkInterfaceType(value string) (string, command.ValueVerdict, string) {
	if value == "" {
		return "", command.ValueMalformed, ""
	}
	if word := strings.ToLower(value); slices.Contains(iface.KnownInterfaceTypes(), word) {
		return word, command.ValueAccepted, ""
	}
	ifaces, err := iface.ListInterfaces()
	if err != nil {
		return value, command.ValueAccepted, ""
	}
	for i := range ifaces {
		if ifaces[i].Type == "" {
			continue
		}
		if strings.EqualFold(ifaces[i].Type, value) {
			return strings.ToLower(ifaces[i].Type), command.ValueAccepted, ""
		}
	}
	return "", command.ValueUnknown, ""
}

// interfaceTypes answers the types checkInterfaceType accepts, lowercased, once
// each, sorted: the ones Ze knows, and the link type of every interface the
// backend lists now. While the list cannot be read it answers the known ones
// alone, for completion to offer: no refusal quotes that shorter list, because
// checkInterfaceType refuses nothing then.
func interfaceTypes() []string {
	types := iface.KnownInterfaceTypes()
	ifaces, err := iface.ListInterfaces()
	if err != nil {
		return types
	}
	for i := range ifaces {
		if ifaces[i].Type == "" {
			continue
		}
		linkType := strings.ToLower(ifaces[i].Type)
		if !slices.Contains(types, linkType) {
			types = append(types, linkType)
		}
	}
	slices.Sort(types)
	return types
}
