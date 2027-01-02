// Design: docs/architecture/firewall/README.md -- Applied firewall state snapshot
// Related: backend.go -- Backend interface and registry (what runs Apply)

package firewall

import (
	"maps"
	"slices"
	"sync/atomic"
)

// lastApplied holds the desired-state snapshot from the most recent
// successful backend.Apply. Readers (CLI show handlers, operational
// RPCs) consume it without going back to the kernel. ApplyAll
// (registry.go) writes it under reconcileMu, and CloseBackend clears
// it.
//
// We use atomic.Pointer[[]Table] so reads never block and are safe
// across goroutines. The pointed-to slice is immutable once stored --
// callers who mutate what they receive violate the contract.
var lastApplied atomic.Pointer[[]Table]

// StoreLastApplied records the tables just sent to backend.Apply.
// ApplyAll (registry.go) is the only caller that records a set, and it
// calls this after Apply returns nil, so readers never see a
// partially-applied snapshot. Every owner's tables are in that set:
// the config-derived ones and the plugin-owned ones alike. CloseBackend
// passes nil to clear the snapshot when the backend goes away.
//
// Does a deep copy of the table tree (chains, terms, matches, actions,
// sets, elements, flowtables) so a later mutation by the caller cannot
// corrupt the snapshot observed by readers. Today the engine does not
// mutate the parsed config after Apply, but the invariant "readers see
// an immutable snapshot" is enforced here rather than relying on
// caller discipline.
func StoreLastApplied(tables []Table) {
	if tables == nil {
		lastApplied.Store(nil)
		return
	}
	cp := deepCopyTables(tables)
	lastApplied.Store(&cp)
}

// CloneTables returns an independent deep copy of src. Nil stays nil, and
// slices and Log pointer fields are cloned so callers cannot alias src.
func CloneTables(src []Table) []Table {
	if src == nil {
		return nil
	}
	return deepCopyTables(src)
}

// deepCopyTables returns an independent copy of the table tree. Each
// Match and Action is copied by value; slices and Log pointers are duplicated
// via cloneMatch and cloneAction so callers cannot alias the source arrays.
// Leaf value types (netip.Prefix, strings, ints) are immutable and safe to share.
func deepCopyTables(src []Table) []Table {
	dst := make([]Table, len(src))
	for i := range src {
		dst[i] = Table{
			Name:            src[i].Name,
			Family:          src[i].Family,
			ConfiguredNames: src[i].ConfiguredNames,
			Binding:         maps.Clone(src[i].Binding),
		}
		if len(src[i].Chains) > 0 {
			dst[i].Chains = make([]Chain, len(src[i].Chains))
			for j := range src[i].Chains {
				c := src[i].Chains[j]
				dst[i].Chains[j] = Chain{
					Name:     c.Name,
					IsBase:   c.IsBase,
					Type:     c.Type,
					Hook:     c.Hook,
					Priority: c.Priority,
					Policy:   c.Policy,
				}
				if len(c.Terms) > 0 {
					dst[i].Chains[j].Terms = make([]Term, len(c.Terms))
					for k := range c.Terms {
						t := c.Terms[k]
						nt := Term{
							Name:            t.Name,
							SuppressCounter: t.SuppressCounter,
							NFProto:         t.NFProto,
						}
						if len(t.Matches) > 0 {
							nt.Matches = make([]Match, len(t.Matches))
							for mi, m := range t.Matches {
								nt.Matches[mi] = cloneMatch(m)
							}
						}
						if len(t.Actions) > 0 {
							nt.Actions = make([]Action, len(t.Actions))
							for ai, a := range t.Actions {
								nt.Actions[ai] = cloneAction(a)
							}
						}
						dst[i].Chains[j].Terms[k] = nt
					}
				}
			}
		}
		if len(src[i].Sets) > 0 {
			dst[i].Sets = make([]Set, len(src[i].Sets))
			for j := range src[i].Sets {
				s := src[i].Sets[j]
				ns := Set{
					Name:         s.Name,
					Type:         s.Type,
					Flags:        s.Flags,
					Size:         s.Size,
					Timeout:      s.Timeout,
					RawIntervals: s.RawIntervals,
					GroupName:    s.GroupName,
				}
				if len(s.Elements) > 0 {
					ns.Elements = make([]SetElement, len(s.Elements))
					copy(ns.Elements, s.Elements)
				}
				dst[i].Sets[j] = ns
			}
		}
		if len(src[i].Flowtables) > 0 {
			dst[i].Flowtables = make([]Flowtable, len(src[i].Flowtables))
			for j := range src[i].Flowtables {
				f := src[i].Flowtables[j]
				nf := Flowtable{Name: f.Name, Hook: f.Hook, Priority: f.Priority}
				if len(f.Devices) > 0 {
					nf.Devices = make([]string, len(f.Devices))
					copy(nf.Devices, f.Devices)
				}
				dst[i].Flowtables[j] = nf
			}
		}
		if len(src[i].CtHelpers) > 0 {
			dst[i].CtHelpers = make([]CtHelper, len(src[i].CtHelpers))
			copy(dst[i].CtHelpers, src[i].CtHelpers)
		}
		if src[i].Topology != nil {
			dst[i].Topology = cloneNetworkTopology(src[i].Topology)
		}
	}
	return dst
}

func cloneNetworkTopology(src *NetworkTopology) *NetworkTopology {
	if src == nil {
		return nil
	}
	dst := &NetworkTopology{
		DefaultInterfaces: slices.Clone(src.DefaultInterfaces),
	}
	if len(src.Instances) > 0 {
		dst.Instances = make([]NetworkInstanceTopology, len(src.Instances))
		for i := range src.Instances {
			dst.Instances[i] = NetworkInstanceTopology{
				Name:    src.Instances[i].Name,
				TableID: src.Instances[i].TableID,
				Members: slices.Clone(src.Instances[i].Members),
			}
		}
	}
	return dst
}

// cloneMatch returns a deep copy of a Match value. Matches that carry a
// slice field (MatchSourcePort, MatchDestinationPort) get a fresh backing
// array so the snapshot stored in lastApplied cannot be mutated through a
// reader's alias. Matches composed of value-type fields only (addresses,
// strings, scalar enums) pass through unchanged.
func cloneMatch(m Match) Match {
	switch v := m.(type) {
	case MatchSourceAddress:
		return MatchSourceAddress{Prefixes: slices.Clone(v.Prefixes)}
	case MatchDestinationAddress:
		return MatchDestinationAddress{Prefixes: slices.Clone(v.Prefixes)}
	case MatchSourcePort:
		return MatchSourcePort{Ranges: cloneRanges(v.Ranges)}
	case MatchDestinationPort:
		return MatchDestinationPort{Ranges: cloneRanges(v.Ranges)}
	}
	return m
}

func cloneAction(a Action) Action {
	v, ok := a.(Log)
	if !ok {
		return a
	}
	return Log{
		Prefix:  v.Prefix,
		Level:   clonePtr(v.Level),
		Group:   clonePtr(v.Group),
		Snaplen: clonePtr(v.Snaplen),
	}
}

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneRanges(src []PortRange) []PortRange {
	if len(src) == 0 {
		return nil
	}
	dst := make([]PortRange, len(src))
	copy(dst, src)
	return dst
}

// LastApplied returns the most recently applied table set, or nil if
// no Apply has succeeded yet. The returned slice is immutable; do
// not mutate.
func LastApplied() []Table {
	p := lastApplied.Load()
	if p == nil {
		return nil
	}
	return *p
}

// activeBackendName tracks the name used in the most recent LoadBackend
// call. CLI handlers use it to tell "no backend configured" apart from
// "backend X does not support this read". Cleared when CloseBackend runs.
var activeBackendName atomic.Value // string

// setActiveBackendName is called from LoadBackend after the factory
// succeeds.
func setActiveBackendName(name string) {
	activeBackendName.Store(name)
}

// ActiveBackendName returns the name of the currently loaded backend,
// or "" when no backend is loaded.
func ActiveBackendName() string {
	v, _ := activeBackendName.Load().(string)
	return v
}

// StripZeTablePrefix removes the "ze_" ownership prefix from a kernel
// table name so CLI output matches the bare name the operator typed
// in config. Mirrors internal/component/firewall/cmd.StripPrefix but
// is exported from the firewall package for cross-component callers.
//
// The guard requires MORE than "ze_" -- a table name that is exactly
// "ze_" (prefix-only) is returned unchanged so it never collapses to
// the empty string in the CLI output. Such a name would fail
// ValidateName at verify, but defensive handling keeps the CLI
// self-consistent even against a corrupted snapshot.
func StripZeTablePrefix(name string) string {
	const p = "ze_"
	if len(name) > len(p) && name[:len(p)] == p {
		return name[len(p):]
	}
	return name
}
