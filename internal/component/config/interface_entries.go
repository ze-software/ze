// Design: docs/architecture/iface/logical-name-resolution.md -- the interface names an entry declares
// Related: graph.go -- addAddressNodes, which walks the units of every interface

package config

import "github.com/ze-software/ze/internal/core/iface/ifacekind"

// InterfaceEntry is one interface of a config that can hold units.
type InterfaceEntry struct {
	// Name is the interface, as every other setting names it.
	Name string
	// Value holds its units.
	Value *Tree
	// Entry is the list entry that declares the interface. It is Value, but for
	// a port, whose Entry is the pair with the settings of both ports.
	Entry *Tree
}

// InterfaceEntries answers the interfaces that the `interface` block declares in
// the list kind. An inactive entry is among them: the caller decides about it.
func InterfaceEntries(block *Tree, kind string) []InterfaceEntry {
	if block == nil {
		return nil
	}
	ports := ifacekind.Of(kind).PortList
	var entries []InterfaceEntry
	for _, entry := range block.GetListOrdered(kind) {
		if ports == "" {
			entries = append(entries, InterfaceEntry{Name: entry.Key, Value: entry.Value, Entry: entry.Value})
			continue
		}
		if entry.Value == nil {
			continue
		}
		for _, port := range entry.Value.GetListOrdered(ports) {
			entries = append(entries, InterfaceEntry{Name: port.Key, Value: port.Value, Entry: entry.Value})
		}
	}
	return entries
}

// AllInterfaceEntries answers the interfaces of every list of the `interface`
// block. The loopback is a container and is not among them.
func AllInterfaceEntries(block *Tree) []InterfaceEntry {
	if block == nil {
		return nil
	}
	var entries []InterfaceEntry
	for _, kind := range block.ListNames() {
		entries = append(entries, InterfaceEntries(block, kind)...)
	}
	return entries
}
