// Design: docs/architecture/config/yang-config-design.md -- a use of a grouping can refine its nodes
// RFC: standards/rfc/short/rfc7950.md -- Section 7.13.2, the refine statement
// Related: loader.go -- process applies refines between augments and deviations
// Related: refine_property.go -- what one refine statement changes on its target
// Related: emit_node.go -- reads the refined entries and the properties they declare

package compiler

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	gyang "github.com/openconfig/goyang/pkg/yang"

	"github.com/ze-software/ze/internal/component/config/yang/internal/identifier"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// refiner applies the refine statements goyang parses and drops. goyang gives
// every use of a grouping its own copy of the grouping's entries, so a refine
// written to the copy under one holder reaches no other use and leaves the
// grouping alone. NOT safe for concurrent use.
type refiner struct {
	set *sourcedModules
	// prototype is true while the walk reads a grouping's own entries, which
	// goyang leaves without the case nodes of shorthand choice members.
	prototype bool
	// refined holds each refined target of the mounted trees once, in the order
	// first refined.
	refined []refinedEntry
	// extensionSources is the lexical scope of every extension statement. It is
	// built by the first refine that carries an extension.
	extensionSources map[*gyang.Statement]*gyang.Module
	errs             []error
}

// refinedEntry is one target and the statements checkRefined reports a fault
// against. Several refines, of one uses or of nested ones, can name one target.
type refinedEntry struct {
	entry *gyang.Entry
	// statement is the last refine of entry, whatever it changed.
	statement *gyang.Refine
	// config is the last refine that set entry's config, nil when none did.
	config *gyang.Refine
}

// applyRefines applies every refine statement of the set to the nodes its uses
// copied, and answers each one it refuses, sorted and without repeats. It MUST
// run once, after goyang resolved the uses and the module-level augments and
// before any deviation: a deviation then reads the refined property.
//
// RFC 7950 Section 7.13: "The effect of a "uses" reference to a grouping is
// that the nodes defined by the grouping are copied into the current schema
// tree and are then updated according to the "refine" and "augment"
// statements."
func (m *sourcedModules) applyRefines() []error {
	r := &refiner{set: m}
	modules := m.heldModulesSorted()
	for _, module := range modules {
		if module.BelongsTo == nil {
			r.holder(gyang.ToEntry(module))
		}
	}
	// The mounted trees hold copies. A grouping's own entries are read by the
	// emitter as its prototype, and a grouping nothing uses can still carry a
	// refine whose target does not exist.
	r.prototype = true
	for _, module := range modules {
		for _, grouping := range moduleGroupingNodes(module) {
			r.holder(gyang.ToEntry(grouping))
		}
	}
	r.checkRefined()
	slices.SortFunc(r.errs, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
	return slices.CompactFunc(r.errs, func(a, b error) bool { return a.Error() == b.Error() })
}

// holder refines the subtree under entry and then the nodes entry's own uses
// copied into it. A uses below entry belongs to the grouping an outer uses
// copied, so the inner refine lands first and the outer one wins. The recursion
// is over the schema tree goyang built, which is finite.
func (r *refiner) holder(entry *gyang.Entry) {
	for _, child := range entry.Dir {
		r.holder(child)
	}
	if entry.RPC != nil {
		for _, section := range [...]*gyang.Entry{entry.RPC.Input, entry.RPC.Output} {
			if section != nil {
				r.holder(section)
			}
		}
	}
	r.uses(entry.Node, entry, map[*gyang.Module]bool{})
	for _, augment := range entry.Augmented {
		r.uses(augment.Node, entry, map[*gyang.Module]bool{})
	}
}

// uses applies the refines of each uses statement scope declares directly,
// whose nodes goyang copied into holder. The uses a grouping holds at its own
// top level copy into the same holder, so they are applied before the refines
// of the uses that names the grouping. checkPreProcess refused every grouping
// cycle, which bounds the recursion; included bounds it over submodules.
func (r *refiner) uses(scope gyang.Node, holder *gyang.Entry, included map[*gyang.Module]bool) {
	if module, ok := scope.(*gyang.Module); ok {
		for _, include := range module.Include {
			if include.Module == nil {
				continue // goyang refused the module set already.
			}
			if included[include.Module] {
				continue
			}
			included[include.Module] = true
			r.uses(include.Module, holder, included)
		}
	}
	for _, uses := range usesOf(scope) {
		grouping := gyang.FindGrouping(uses, uses.Name, map[string]bool{})
		if grouping == nil {
			continue // goyang refused the module set already.
		}
		r.uses(grouping, holder, included)
		for _, refine := range uses.Refine {
			if err := r.refine(refine, grouping, holder); err != nil {
				r.errs = append(r.errs, err)
			}
		}
	}
}

// usesOf answers the uses statements written directly under node.
func usesOf(node gyang.Node) []*gyang.Uses {
	switch holder := node.(type) {
	case *gyang.Module:
		return holder.Uses
	case *gyang.Container:
		return holder.Uses
	case *gyang.List:
		return holder.Uses
	case *gyang.Case:
		return holder.Uses
	case *gyang.Grouping:
		return holder.Uses
	case *gyang.Augment:
		return holder.Uses
	case *gyang.Input:
		return holder.Uses
	case *gyang.Output:
		return holder.Uses
	case *gyang.Notification:
		return holder.Uses
	}
	return nil
}

// refine applies one statement to the copy of its target under holder.
//
// RFC 7950 Section 7.13.2: "The argument is a string that identifies a node in
// the grouping."
//
// The target is looked up in the grouping first: holder can hold a node of the
// same name that an augment or a sibling statement put there.
func (r *refiner) refine(refine *gyang.Refine, grouping *gyang.Grouping, holder *gyang.Entry) error {
	path, err := refinePath(refine)
	if err != nil {
		return err
	}
	if _, found := refineTarget(gyang.ToEntry(grouping), path); !found {
		return fmt.Errorf("%s: refine %q names no node of grouping %q; name a node that grouping defines (RFC 7950 Section 7.13.2)",
			gyang.Source(refine), refine.Name, grouping.Name)
	}
	target, found := refineTarget(holder, path)
	switch {
	case !found:
		return fmt.Errorf("%s: refine %q found no copy of its target under %s", gyang.Source(refine), refine.Name, holder.Path())
	case target == nil && r.prototype:
		// The mounted copies hold this case node, and the refine reached them.
		return nil
	case target == nil:
		return fmt.Errorf("%s: refine %q names the implicit case of a choice member inside an operation, which Ze's schema does not hold; declare the case in grouping %q",
			gyang.Source(refine), refine.Name, grouping.Name)
	}
	if err := r.applyProperties(refine, target); err != nil {
		return err
	}
	if !r.prototype {
		r.remember(refine, target)
	}
	if r.set.refined == nil {
		r.set.refined = make(map[*gyang.Entry]model.PropertySet)
	}
	r.set.refined[target] |= emitDeclaredProperties(refine.Statement())
	return nil
}

// remember holds target for checkRefined. A grouping's own entries are never
// held: an outer refine can still repair what an inner one left in them.
//
// RFC 7950 Section 7.12: "The "grouping" statement is not a data definition
// statement and, as such, does not define any nodes in the schema tree."
func (r *refiner) remember(refine *gyang.Refine, target *gyang.Entry) {
	index := slices.IndexFunc(r.refined, func(held refinedEntry) bool { return held.entry == target })
	if index < 0 {
		index = len(r.refined)
		r.refined = append(r.refined, refinedEntry{entry: target})
	}
	r.refined[index].statement = refine
	if refine.Config != nil {
		r.refined[index].config = refine
	}
}

// refinePath answers the local names of the steps of a refine argument.
//
// RFC 7950 Section 7.13.2: "The argument string is a descendant schema node
// identifier (see Section 6.5)."
//
// The nodes of a grouping take the namespace of the module that uses it, so a
// prefix that resolves to any other module names no node of the grouping.
func refinePath(refine *gyang.Refine) ([]string, error) {
	module := gyang.RootNode(refine)
	var path []string
	for step := range strings.SplitSeq(refine.Name, "/") {
		if step == "" {
			return nil, fmt.Errorf("%s: refine %q has an empty step; write the node names from the grouping's top level, separated by one /, with no leading or trailing / (RFC 7950 Section 6.5)",
				gyang.Source(refine), refine.Name)
		}
		if identifier.ReferenceLength(step) != len(step) {
			return nil, fmt.Errorf("%s: refine %q is not a descendant schema node identifier; write the node names from the grouping's top level, separated by /, with no leading / (RFC 7950 Section 6.5)",
				gyang.Source(refine), refine.Name)
		}
		if prefix := nodePrefix(step); prefix != "" {
			owner := gyang.FindModuleByPrefix(refine, prefix)
			if owner == nil {
				return nil, fmt.Errorf("%s: refine %q: prefix %q names no module; remove it", gyang.Source(refine), refine.Name, prefix)
			}
			if belongingModule(owner) != belongingModule(module) {
				return nil, fmt.Errorf("%s: refine %q: prefix %q names module %s, and the nodes a uses copies belong to module %s; remove the prefix",
					gyang.Source(refine), refine.Name, prefix, owner.Name, belongingModule(module))
			}
		}
		path = append(path, localName(step))
	}
	return path, nil
}

// refineTarget follows path below start through choices, cases and operation
// sections. It answers found true with no target for the case node a choice
// implies around a shorthand member, in a tree where goyang did not add it.
//
// RFC 7950 Section 7.9.2: "Schema node identifiers (Section 6.5) MUST always
// explicitly include case node identifiers."
func refineTarget(start *gyang.Entry, path []string) (target *gyang.Entry, found bool) {
	target = start
	var shorthand *gyang.Entry
	for _, step := range path {
		if shorthand != nil {
			if step != shorthand.Name {
				return nil, false
			}
			target, shorthand = shorthand, nil
			continue
		}
		child := schemaChild(target, step)
		if child == nil {
			return nil, false
		}
		if target.IsChoice() && !child.IsCase() {
			shorthand = child
			continue
		}
		target = child
	}
	if shorthand != nil {
		return nil, true
	}
	return target, true
}

// schemaChild answers the direct schema child called name, nil when there is
// none. goyang keeps an operation's sections outside Entry.Dir.
func schemaChild(entry *gyang.Entry, name string) *gyang.Entry {
	if entry.RPC != nil {
		switch name {
		case "input":
			return entry.RPC.Input
		case "output":
			return entry.RPC.Output
		}
	}
	return entry.Dir[name]
}

// detachDeviations takes the deviation statements off every module, so that
// goyang's Process stops after the augments, and answers them for
// attachDeviations to put back. goyang offers no step between the two.
func (m *sourcedModules) detachDeviations() map[*gyang.Module][]*gyang.Deviation {
	detached := make(map[*gyang.Module][]*gyang.Deviation)
	for module := range m.held() {
		if len(module.Deviation) == 0 {
			continue
		}
		detached[module] = module.Deviation
		module.Deviation = nil
	}
	return detached
}

// attachDeviations puts back what detachDeviations took.
func attachDeviations(detached map[*gyang.Module][]*gyang.Deviation) {
	for module, deviations := range detached {
		module.Deviation = deviations
	}
}

// applyDeviations runs goyang's own deviation step over the refined entries, as
// Modules.Process does at its end: each module once under its bare name, then
// each submodule. It MUST be called after attachDeviations.
func (m *sourcedModules) applyDeviations() []error {
	var errs []error
	for _, group := range [...]map[string]*gyang.Module{m.Modules.Modules, m.SubModules} {
		for _, name := range slices.Sorted(maps.Keys(group)) {
			if strings.Contains(name, "@") {
				continue
			}
			module := group[name]
			if len(module.Deviation) == 0 {
				continue
			}
			entry := gyang.ToEntry(module)
			for _, deviation := range module.Deviation {
				deviated := gyang.ToEntry(deviation)
				errs = append(errs, deviated.GetErrors()...)
				entry.Deviations = append(entry.Deviations, &gyang.DeviatedEntry{
					Entry: deviated, DeviatedPath: deviation.Statement().Argument,
				})
			}
			errs = append(errs, entry.ApplyDeviate(m.ParseOptions.DeviateOptions)...)
		}
	}
	return errs
}
