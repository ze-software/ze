// Design: docs/guide/bgp-policy.md -- the policy root and named filter instances
// Related: fields.go -- the route field vocabulary a chain is checked against
// Related: register.go -- the policy plugin registration and the vocabulary

// Package policy is Ze's protocol-neutral route policy library. It owns the
// top-level policy root, discovers filter types from the ze:filter YANG
// marker, holds the namespace of named filter instances, and checks a chain
// against the route fields its attachment point carries.
package policy

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
)

// RootName is the top-level config root the policy component owns. Filter
// types and policy routing both augment it.
const RootName = "policy"

// Instance is one named filter instance: an entry of a ze:filter list.
type Instance struct {
	Name string // the list key, unique across every filter type
	Type string // the filter type: the name of the ze:filter list
	// Config is the instance's own config subtree, read by a filter type that
	// declares its route fields per instance (MustRegisterInstanceFields). Nil
	// when the instance was given without its config (NewRegistry).
	Config map[string]any
}

// Registry is the namespace of named filter instances under the policy root.
// It is built once per config load and read-only afterwards, so it is safe
// for concurrent reads.
type Registry struct {
	instances map[string]Instance
	types     map[string]bool                      // ze:filter list names present in the schema
	others    map[string]string                    // entry name -> the unmarked list holding it
	otherHelp map[string]string                    // unmarked list name -> its ze:help summary
	data      map[string]map[string]map[string]any // non-filter list type -> entry name -> plugin map
}

// BuildRegistry collects every filter instance under the policy root.
//
// A filter type is a list under the root whose schema node carries the
// ze:filter marker (config.ListNode.Filter); any other list (pure-data match
// lists such as prefix-list, as-path-list, community-match, or policy routing's
// route list) holds entries that are not chain filters, recorded in data for
// reference resolution and in others so a chain naming one is refused for what
// it is. One instance name under two filter types is refused, because a chain
// names an instance without its type.
//
// policyTree is the parsed policy root and may be nil when the config has
// none. policySchema is the policy root's schema node.
func BuildRegistry(policyTree *config.Tree, policySchema *config.ContainerNode) (*Registry, error) {
	reg := &Registry{
		instances: make(map[string]Instance),
		types:     make(map[string]bool),
		others:    make(map[string]string),
		otherHelp: make(map[string]string),
		data:      make(map[string]map[string]map[string]any),
	}
	if policySchema == nil {
		return nil, fmt.Errorf("policy registry: no schema for the %s root", RootName)
	}

	for _, listName := range policySchema.Children() {
		list, ok := policySchema.Get(listName).(*config.ListNode)
		if !ok {
			continue
		}
		if list.Filter {
			reg.types[listName] = true
		} else {
			reg.otherHelp[listName] = list.ShortHelp
		}
		if policyTree == nil {
			continue
		}
		if err := reg.collect(listName, list.Filter, policyTree); err != nil {
			return nil, err
		}
	}
	return reg, nil
}

// NewRegistry builds a namespace holding exactly the given instances, for a
// caller that knows them without a parsed policy root: a test of chain
// canonicalisation, or a tool replaying a recorded namespace. It refuses one
// name given twice, as BuildRegistry does.
func NewRegistry(instances ...Instance) (*Registry, error) {
	reg := &Registry{
		instances: make(map[string]Instance, len(instances)),
		types:     make(map[string]bool),
		others:    make(map[string]string),
		otherHelp: make(map[string]string),
		data:      make(map[string]map[string]map[string]any),
	}
	for _, inst := range instances {
		if existing, dup := reg.instances[inst.Name]; dup {
			return nil, fmt.Errorf("duplicate filter name %q: given as both %s and %s", inst.Name, existing.Type, inst.Type)
		}
		reg.instances[inst.Name] = inst
		reg.types[inst.Type] = true
	}
	return reg, nil
}

// collect records the entries of one list under the policy root. An
// instance's config is lowered by Tree.ToPluginMap, the lowering that carries
// list entry order, because a compiler reads it as a plugin reads its payload:
// a first-match-wins list (a prefix-list's entries) is read through
// configorder.Entries, which refuses two entries delivered with no order.
func (r *Registry) collect(listName string, filter bool, policyTree *config.Tree) error {
	for name, entry := range policyTree.GetList(listName) {
		if !filter {
			r.others[name] = listName
			if r.data[listName] == nil {
				r.data[listName] = make(map[string]map[string]any)
			}
			r.data[listName][name] = entry.ToPluginMap()
			continue
		}
		if existing, dup := r.instances[name]; dup {
			return fmt.Errorf(
				"duplicate filter name %q: defined in both policy %s and policy %s; "+
					"rename one, because a filter chain names an instance without its type",
				name, existing.Type, listName,
			)
		}
		r.instances[name] = Instance{Name: name, Type: listName, Config: entry.ToPluginMap()}
	}
	return nil
}

// AddData records one non-filter policy list entry (such as a pure-data
// prefix-list, as-path-list, or community-match) in the registry for callers
// constructing a registry outside BuildRegistry.
func (r *Registry) AddData(listType, name string, cfg map[string]any) {
	if r.data == nil {
		r.data = make(map[string]map[string]map[string]any)
	}
	if r.data[listType] == nil {
		r.data[listType] = make(map[string]map[string]any)
	}
	r.data[listType][name] = cfg
}

// Lookup returns the filter instance with the given name.
func (r *Registry) Lookup(name string) (Instance, bool) {
	inst, ok := r.instances[name]
	return inst, ok
}

// LookupData returns the config subtree of a non-filter policy list entry
// (such as a pure-data prefix-list, as-path-list, or community-match).
func (r *Registry) LookupData(listType, name string) (map[string]any, bool) {
	entries := r.data[listType]
	if entries == nil {
		return nil, false
	}
	cfg, ok := entries[name]
	return cfg, ok
}

// NamesOf returns, sorted, every name the registry holds under the list
// listType: its pure-data entries (an as-path-list, a community-match) and
// its filter instances of that type, the two places LookupData and Lookup
// answer a reference from. A refusal of a name the registry does not hold
// lists them, so a mistyped name is never answered as an empty match.
func (r *Registry) NamesOf(listType string) []string {
	entries := r.data[listType]
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	for name, inst := range r.instances {
		if inst.Type == listType {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// IsFilterType reports whether a list under the policy root is a filter type.
func (r *Registry) IsFilterType(listName string) bool {
	return r.types[listName]
}

// Names returns every filter instance name in sorted order.
func (r *Registry) Names() []string {
	names := make([]string, 0, len(r.instances))
	for n := range r.instances {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// Len returns the number of filter instances.
func (r *Registry) Len() int {
	return len(r.instances)
}

// IsNonFilterEntry answers whether name is an entry under the policy root
// that is not a filter instance (a policy routing rule), the case
// ValidateName refuses by naming what the entry is rather than as unknown.
func (r *Registry) IsNonFilterEntry(name string) bool {
	_, ok := r.others[name]
	return ok
}

// ValidateName refuses a chain reference that names no filter instance.
// context prefixes the error with where the chain is attached. A name holding
// ":" is an external plugin filter (plugin:filter or type:name): the
// attaching subsystem judges it against what the plugin declared at Stage 1,
// which may come after config parsing.
func (r *Registry) ValidateName(name, context string) error {
	if prefix, entryName, qualified := strings.Cut(name, ":"); qualified {
		if help, nonFilterList := r.otherHelp[prefix]; nonFilterList {
			return fmt.Errorf("%s: %q names a policy %s entry (%s), not a filter; "+
				"reference %q inside a policy statement rule's when block instead",
				context, name, prefix, help, entryName)
		}
		return nil
	}
	if _, ok := r.instances[name]; ok {
		return nil
	}
	if listName, ok := r.others[name]; ok {
		return fmt.Errorf("%s: %q is a policy %s entry (%s), not a filter; "+
			"a chain names only filter types such as policy statement (reference pure-data lists inside a statement's when block)",
			context, name, listName, r.otherHelp[listName])
	}
	return fmt.Errorf("%s: unknown filter %q; define it under policy { <filter-type> %s { ... } }",
		context, name, name)
}
