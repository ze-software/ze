// Design: docs/architecture/config/yang-config-design.md -- modules compiled at build time.
// Related: definition_order.go -- resolved declaration and augment order.

package compiler

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	gyang "github.com/openconfig/goyang/pkg/yang"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// emitRaw converts a checked schema into declarations and their contributions to
// other schema nodes. A caller can link just the modules selected by its build.
func emitRaw(resolved *rawResolved) ([]*model.Module, error) {
	if !hasDeviations(resolved) {
		return emitSchemaDeclarations(resolved)
	}
	declarations, err := resolveBeforeDeviations(resolved)
	if err != nil {
		return nil, err
	}
	modules, err := emitSchemaDeclarations(declarations)
	if err != nil {
		return nil, err
	}
	if err := emitDeviations(resolved, modules); err != nil {
		return nil, err
	}
	return modules, nil
}

// emitSchemaDeclarations reads the entries before any deviations are applied.
// Full resolution checks and extraction of deviation operations belong to the
// caller, since they require the entries after those operations.
func emitSchemaDeclarations(resolved *rawResolved) ([]*model.Module, error) {
	names := resolved.moduleNames()
	set := resolved.set()
	emitter := schemaEmitter{
		modules:          make(map[string]*model.Module, len(names)),
		namespaces:       make(map[string]string, len(names)),
		extensionSources: indexExtensionSources(set),
		refined:          set.refined,
	}
	modules := make([]*model.Module, 0, len(names))
	sources := make(map[string][]*gyang.Module, len(names))
	for _, name := range names {
		source := resolved.getModule(name)
		module, included, err := emitModuleMetadata(set, source)
		if err != nil {
			return nil, err
		}
		if other, exists := emitter.namespaces[module.Namespace]; exists {
			return nil, fmt.Errorf("%s: modules %q and %q share namespace %q", gyang.Source(source), other, name, module.Namespace)
		}
		emitter.namespaces[module.Namespace] = name
		emitter.modules[name] = module
		modules = append(modules, module)
		sources[name] = included
	}
	for _, module := range modules {
		children, err := emitter.children(resolved.getEntry(module.Name), module, nil, false)
		if err != nil {
			return nil, err
		}
		for _, child := range children {
			// Only operation and notification roots have separate reader tables.
			//exhaustive:ignore
			switch child.Kind {
			case model.NodeRPC:
				module.RPCs = append(module.RPCs, child)
			case model.NodeNotification:
				module.Notifications = append(module.Notifications, child)
			default:
				module.Nodes = append(module.Nodes, child)
			}
		}
		if err := emitter.emitModuleDefinitions(module, sources[module.Name]); err != nil {
			return nil, err
		}
	}
	for _, module := range modules {
		slices.SortFunc(module.Grafts, func(a, b model.Graft) int { return a.Order.Compare(b.Order) })
	}
	return modules, nil
}

type schemaEmitter struct {
	modules          map[string]*model.Module
	namespaces       map[string]string
	extensionSources map[*gyang.Statement]*gyang.Module
	// refined holds the properties a refine gave an entry, whose own statement
	// declares none of them.
	refined map[*gyang.Entry]model.PropertySet
}

// emitModuleMetadata records the selected source and its include closure. Each
// source is visited once, so shared or circular includes do not duplicate it.
func emitModuleMetadata(set *sourcedModules, root *gyang.Module) (*model.Module, []*gyang.Module, error) {
	module := &model.Module{
		Name:         root.Name,
		Namespace:    valueText(root.Namespace),
		Prefix:       root.GetPrefix(),
		Organization: valueText(root.Organization),
	}
	if len(root.Revision) > 0 {
		module.Revision = root.Revision[0].Name
	}
	sources := []*gyang.Module{root}
	seen := map[*gyang.Module]bool{root: true}
	for index := 0; index < len(sources); index++ {
		source := sources[index]
		if !declaresNothing(source) {
			module.HasBody = true
		}
		if len(source.Augment) > 0 {
			module.DeclaresAugment = true
		}
		if len(source.RPC) > 0 {
			module.DeclaresRPC = true
		}
		text, present := set.texts[source]
		if !present {
			return nil, nil, fmt.Errorf("%s: no captured text for YANG source %q", gyang.Source(source), source.Name)
		}
		module.Sources = append(module.Sources, model.Source{
			Name: source.Name, File: emitOrigin(source).Location.File, Revision: source.Current(), Text: text, Prefix: source.GetPrefix(),
		})
		for _, imported := range source.Import {
			if imported.Module == nil {
				return nil, nil, fmt.Errorf("%s: import %q has no resolved module", gyang.Source(imported), imported.Name)
			}
			module.Imports = append(module.Imports, model.Import{
				Source: source.Name, Module: imported.Module.Name, Prefix: valueText(imported.Prefix), Revision: imported.Module.Current(),
			})
		}
		for _, include := range source.Include {
			if include.Module == nil {
				return nil, nil, fmt.Errorf("%s: include %q has no resolved submodule", gyang.Source(include), include.Name)
			}
			if !seen[include.Module] {
				seen[include.Module] = true
				sources = append(sources, include.Module)
			}
		}
	}
	return module, sources, nil
}

// declaresNothing reports whether module holds no statement any reader could
// take: no data node, augment, uses, rpc, notification, typedef, grouping,
// identity, extension, feature, deviation, include or extension statement.
// What remains is its header, its imports and its revisions.
func declaresNothing(module *gyang.Module) bool {
	counts := []int{
		len(module.Anydata), len(module.Anyxml), len(module.Augment), len(module.Choice),
		len(module.Container), len(module.Deviation), len(module.Extension), len(module.Extensions),
		len(module.Feature), len(module.Grouping), len(module.Identity), len(module.Include),
		len(module.Leaf), len(module.LeafList), len(module.List), len(module.Notification),
		len(module.RPC), len(module.Typedef), len(module.Uses),
	}
	for _, count := range counts {
		if count > 0 {
			return false
		}
	}
	return true
}

func (e *schemaEmitter) emitModuleDefinitions(module *model.Module, sources []*gyang.Module) error {
	for _, source := range sources {
		for _, grouping := range source.Grouping {
			entry := gyang.ToEntry(grouping)
			if err := errors.Join(entry.GetErrors()...); err != nil {
				return err
			}
			nodes, err := e.children(entry, module, nil, true)
			if err != nil {
				return err
			}
			module.Groupings = append(module.Groupings, model.Grouping{
				Name: grouping.Name, Origin: emitOrigin(grouping), Nodes: nodes,
			})
		}
		for _, identity := range source.Identity {
			compiled := model.Identity{
				Name: model.QualifiedName{Module: module.Name, Local: identity.Name}, Origin: emitOrigin(identity),
			}
			for _, base := range identity.Base {
				owner := gyang.FindModuleByPrefix(base, nodePrefix(base.Name))
				if owner == nil {
					return fmt.Errorf("%s: identity base %q has no resolved module", gyang.Source(base), base.Name)
				}
				compiled.Bases = append(compiled.Bases, model.QualifiedName{Module: belongingModule(owner), Local: localName(base.Name)})
			}
			module.Identities = append(module.Identities, compiled)
		}
	}
	return nil
}

// children visits the actual copies mounted in the target tree, where goyang
// has applied augments and bound grouping namespaces. The shallow metadata in
// Entry.Augmented gives each mounted child its graft identity, and the actual
// child keeps its complete tree. A uses-local augment stays with the copy of
// its grouping.
func (e *schemaEmitter) children(holder *gyang.Entry, module *model.Module, path []model.QualifiedName, prototype bool) ([]*model.Node, error) {
	ordered, unplaced := SchemaChildrenInDefinitionOrder(holder)
	if len(unplaced) != 0 {
		return nil, fmt.Errorf("%s: %s: children without a YANG definition position: %s",
			gyang.Source(holder.Node), holder.Path(), strings.Join(unplaced, ", "))
	}
	var children []*model.Node
	var graftNodes map[gyang.Node][]*model.Node
	for _, child := range ordered {
		augment := child.Augment.Node
		if !moduleLevelAugment(augment) {
			node, err := e.node(child.Entry, module, path, prototype)
			if err != nil {
				return nil, err
			}
			children = append(children, node)
			continue
		}
		grafter := e.modules[child.Augment.Order.Module]
		if grafter == nil {
			return nil, fmt.Errorf("%s: no compiled module owns this augment", gyang.Source(augment))
		}
		node, err := e.node(child.Entry, grafter, path, prototype)
		if err != nil {
			return nil, err
		}
		if graftNodes == nil {
			graftNodes = make(map[gyang.Node][]*model.Node)
		}
		graftNodes[augment] = append(graftNodes[augment], node)
	}
	// An applied augment can use an empty grouping and still instantiate an
	// implicit operation section. Record the graft even if it has no children.
	for _, augment := range augmentsInOrder(holder) {
		if augment.Node.ParentNode().Kind() == keywordUses {
			continue
		}
		grafter := e.modules[augment.Order.Module]
		if grafter == nil {
			return nil, fmt.Errorf("%s: no compiled module owns this augment", gyang.Source(augment.Node))
		}
		grafter.Grafts = append(grafter.Grafts, model.Graft{
			Target: slices.Clone(path), Order: augment.Order, Origin: emitOrigin(augment.Node), Nodes: graftNodes[augment.Node],
		})
	}
	return children, nil
}

func moduleLevelAugment(augment gyang.Node) bool {
	if augment == nil {
		return false
	}
	return augment.ParentNode().Kind() != keywordUses
}

// indexExtensionSources retains the lexical scope of each extension. goyang
// copies statements from uses and augments onto mounted children, which can
// have a different prefix scope in their own Node.
func indexExtensionSources(set *sourcedModules) map[*gyang.Statement]*gyang.Module {
	index := make(map[*gyang.Statement]*gyang.Module)
	for source := range set.held() {
		pending := []*gyang.Statement{source.Statement()}
		for len(pending) > 0 {
			last := len(pending) - 1
			statement := pending[last]
			pending = append(pending[:last], statement.SubStatements()...)
			if strings.Contains(statement.Keyword, ":") {
				index[statement] = source
			}
		}
	}
	return index
}
