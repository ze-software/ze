// Design: docs/architecture/config/yang-config-design.md -- redistribution config extraction
// Design: docs/architecture/core-design.md -- redistribution config extraction
// Overview: loader.go -- config file loading

package config

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// redistributeRoot is the name of the block that holds the redistribution rules, at
// the top level and in a network instance.
const redistributeRoot = "redistribute"

// redistributeInstanceRoot is the same block in a network instance, as a declared root
// (DeclaredRootPaths).
const redistributeInstanceRoot = networkinstance.ConfigRoot + PathSep + networkinstance.InstanceListKey + PathSep +
	registry.AnyEntry + PathSep + redistributeRoot

// redistributeBlock is one `redistribute` block of a config: the one at the top level,
// whose rules belong to the main table, or the one of a named network instance.
type redistributeBlock struct {
	// instance is the name of the network instance, empty for the top-level block.
	instance string
	// path is the config path of the block, as an operator types it.
	path string
	// table is the route table of every rule of the block.
	table uint32
	// block is the block, and scope the tree it is written in, which also has the
	// blocks of the protocols its rules can name.
	block, scope *Tree
}

// redistributeBlocks answers each `redistribute` block of tree: the top-level one
// first, then the one of each network instance, by name. The table of an instance is
// what its `table` leaf says and is not judged here. It is 0 for a leaf that is absent
// or no number.
func redistributeBlocks(tree *Tree) []redistributeBlock {
	raw := instanceConfigBlocks(tree, redistributeRoot)
	if len(raw) == 0 {
		return nil
	}
	blocks := make([]redistributeBlock, len(raw))
	for i := range raw {
		blocks[i] = redistributeBlock{
			instance: raw[i].instance,
			path:     raw[i].operatorPath,
			table:    raw[i].tableID,
			block:    raw[i].block,
			scope:    raw[i].scope,
		}
	}
	return blocks
}

// ExtractRedistributeRules extracts the redistribution import rules of a config: those
// of the top-level "redistribute" container, which state the main table, then those of
// each network instance, which state the table of the instance. A caller that speaks
// for one table MUST keep the rules of that table alone.
//
// Returns nil with no error when no block has a rule. Returns an error when a source
// name is not in the registry, when an import names filters with no final
// (importChain), or when an instance with rules has no table of its own.
func ExtractRedistributeRules(tree *Tree) ([]redistribute.ImportRule, error) {
	var rules []redistribute.ImportRule
	blocks := redistributeBlocks(tree)
	for i := range blocks {
		b := &blocks[i]
		if b.instance != "" {
			if err := networkinstance.ValidateTableID(b.instance, b.table); err != nil {
				return nil, err
			}
		}
		found, err := b.rules()
		if err != nil {
			return nil, err
		}
		rules = append(rules, found...)
	}
	return rules, nil
}

// ExtractInstanceRedistributeRules extracts the rules of the "redistribute" block of
// one network instance from the config section the engine delivers for it. That section
// has the block at its place in the config and no `table` leaf, so instance and table
// come from the section itself. A section with no block has no rules.
func ExtractInstanceRedistributeRules(tree *Tree, instance string, table uint32) ([]redistribute.ImportRule, error) {
	var rules []redistribute.ImportRule
	blocks := redistributeBlocks(tree)
	for i := range blocks {
		b := &blocks[i]
		if b.instance != instance {
			return nil, fmt.Errorf("redistribute: the section of network instance %q holds the block %q", instance, b.path)
		}
		if err := networkinstance.ValidateTableID(instance, table); err != nil {
			return nil, err
		}
		b.table = table
		found, err := b.rules()
		if err != nil {
			return nil, err
		}
		rules = append(rules, found...)
	}
	return rules, nil
}

// rules reads the import rules of the block, in the order they are written.
func (b *redistributeBlock) rules() ([]redistribute.ImportRule, error) {
	var rules []redistribute.ImportRule
	for _, dest := range b.block.GetListOrdered("destination") {
		entries := dest.Value.GetListOrdered("import")
		if len(entries) == 0 {
			// Scalar fallback: "import ipsec;" stores as key-value, not list entry.
			// It carries no chain, so every route moves; use the list form to filter.
			if scalar, ok := dest.Value.Get("import"); ok && scalar != "" {
				if _, ok := redistribute.LookupSource(scalar); !ok {
					return nil, fmt.Errorf("%s: unknown source %q under destination %q", b.path, scalar, dest.Key)
				}
				rules = append(rules, redistribute.ImportRule{Table: b.table, Source: scalar, Destination: dest.Key})
				continue
			}
			// A destination that imports nothing states an intention the
			// daemon cannot act on. Producing no rule for it looks exactly
			// like producing one that rejects everything, so name it instead
			// (ai/rules/principles.md).
			return nil, fmt.Errorf("%s: destination %q imports nothing; name at least one source or remove the destination", b.path, dest.Key)
		}
		for _, entry := range entries {
			source := entry.Key

			if _, ok := redistribute.LookupSource(source); !ok {
				return nil, fmt.Errorf("%s: unknown source %q under destination %q", b.path, source, dest.Key)
			}

			rule, err := b.importChain(entry.Value, source, dest.Key)
			if err != nil {
				return nil, err
			}
			rules = append(rules, rule)
		}
	}
	return rules, nil
}

// RefuseRedistributeRules refuses a config with a `redistribute` block that cannot
// act: every refusal of the rule parser, a destination no protocol declared (a typo
// such as `destination ospv3`), and a rule that names a source or a destination whose
// protocol has no config root in this config. It checks the top-level block and the
// block of each network instance, and reports what is wrong in each.
//
// It needs the whole tree, which only the config doors hold: LoadConfig (boot
// and reload) and VerifyPluginConfigMapTransition (`ze config validate`, the
// editor and API commit). The redistribute orchestrator sees its own root only,
// so it cannot tell that a `bgp` block is missing, and BGP does not start at
// all without one. Without this check `destination bgp` on a router with no
// `bgp` block stopped the daemon at startup with "missing required bgp { }
// block", and `import bgp` moved nothing and said nothing. `destination isis`
// or `destination ospf` with no block of its own booted and moved nothing.
//
// The root a source or a destination needs is declared statically, from the
// protocol's own init() (RouteSource.ConfigRoot, Destination.ConfigRoot), so
// this check names no protocol and needs no plugin running. A destination's
// consumer is no help here: IS-IS and OSPF register theirs only when their
// plugin starts, after this check has run. Every rule that fails is reported,
// so the operator fixes them in one pass.
//
// The table of an instance is not judged here: the check of the `network` block
// refuses a wrong one.
func RefuseRedistributeRules(tree *Tree) error {
	var refusals []error
	blocks := redistributeBlocks(tree)
	for i := range blocks {
		b := &blocks[i]
		rules, err := b.rules()
		if err != nil {
			refusals = append(refusals, err)
			continue
		}
		refusals = append(refusals, b.refuse(rules)...)
	}
	return errors.Join(refusals...)
}

// refuse answers the refusals of rules, the rules of the block. For each rule the
// source is judged before the destination. When every import under a destination
// is refused, the source refusal offers deleting the destination rather than a
// single import (which would leave an empty destination block that fails validation).
func (b *redistributeBlock) refuse(rules []redistribute.ImportRule) []error {
	totalByDest := make(map[string]int)
	refusedByDest := make(map[string]int)
	for i := range rules {
		rule := &rules[i]
		totalByDest[rule.Destination]++
		if src, ok := redistribute.LookupSource(rule.Source); ok && b.sourceIsRefused(src) {
			refusedByDest[rule.Destination]++
		}
	}

	var refusals []error
	// A destination is refused once, however many imports sit under it.
	refusedDestinations := make(map[string]bool)
	for i := range rules {
		rule := &rules[i]
		if src, ok := redistribute.LookupSource(rule.Source); ok {
			allRefused := totalByDest[rule.Destination] > 0 && refusedByDest[rule.Destination] == totalByDest[rule.Destination]
			if refusal := b.refuseSource(src, rule, allRefused); refusal != nil {
				refusals = append(refusals, refusal)
			}
		}
		if refusedDestinations[rule.Destination] {
			continue
		}
		if refusal := b.refuseDestination(rule.Destination); refusal != nil {
			refusedDestinations[rule.Destination] = true
			refusals = append(refusals, refusal)
		}
	}
	return refusals
}

// sourceIsRefused reports whether src cannot supply routes to b.scope.
func (b *redistributeBlock) sourceIsRefused(src *redistribute.RouteSource) bool {
	if src.ConfigRoot != "" && b.scope.GetContainer(src.ConfigRoot) == nil {
		return true
	}
	return b.instance != "" && !src.InstanceRoutes
}

// refuseSource answers the refusal of the source of rule, and nil when the source can
// give a route to the table of the block. When allImportsRefused is true, the fix
// deletes the whole destination entry rather than leaving an empty destination block.
func (b *redistributeBlock) refuseSource(src *redistribute.RouteSource, rule *redistribute.ImportRule, allImportsRefused bool) error {
	destPath := b.path + " destination " + configtext.QuoteCommandWord(rule.Destination)
	importPath := destPath + " import " + configtext.QuoteCommandWord(rule.Source)
	remove := "import " + rule.Source
	deleteTarget := importPath
	if allImportsRefused {
		remove = "destination " + rule.Destination
		deleteTarget = destPath
	}
	absent := b.refuseAbsentRoot(src.ConfigRoot, `"import `+rule.Source+`" under "destination `+rule.Destination+`"`, remove)
	if b.instance == "" {
		return absent
	}
	if src.InstanceRoutes {
		return absent
	}
	return opererr.New(
		importPath+": the source "+rule.Source+" has no route in the table of a network instance",
		"its routes are in the default instance only, so this rule would move no route",
		"delete "+deleteTarget,
	)
}

// refuseDestination answers the refusal of a destination, and nil when its protocol
// can take the routes of the block. A destination of an instance MUST have its block
// in that instance, because a protocol serves only the instance its block is in.
func (b *redistributeBlock) refuseDestination(name string) error {
	dest, ok := redistribute.LookupDestination(name)
	if !ok {
		return b.refuseUndeclaredDestination(name)
	}
	if b.instance == "" {
		return b.refuseAbsentRoot(dest.ConfigRoot, `"destination `+name+`"`, "destination "+name)
	}
	if dest.ConfigRoot != "" && b.scope.GetContainer(dest.ConfigRoot) != nil {
		return nil
	}
	statement := b.path + " destination " + configtext.QuoteCommandWord(name)
	return opererr.New(
		statement+": "+name+" does not run in network instance "+b.instance,
		"a rule of a network instance gives routes only to a protocol that has its block in the same instance, so the rules under it would move no route",
		"delete "+statement,
	)
}

// refuseUndeclaredDestination answers the refusal for a destination name no
// protocol declared (redistribute.RegisterDestination). Nothing in this build
// can receive routes under that name, so the rules under it would move nothing.
// The declared names come from the registry, so the list is what this build
// holds, never a copy of it.
func (b *redistributeBlock) refuseUndeclaredDestination(name string) error {
	declared := "none in this build"
	if names := redistribute.DestinationNames(); len(names) > 0 {
		declared = strings.Join(names, ", ")
	}
	return fmt.Errorf("%s: %q names no protocol that receives redistributed routes, so the rules under it would move no route\n"+
		"  declared destinations: %s\n"+
		"  fix: rename %q to one of the declared destinations, or remove %q from the %s block",
		b.path, "destination "+name, declared, name, "destination "+name, b.path)
}

// refuseAbsentRoot answers the refusal for a statement whose protocol needs
// root when the scope of the block has none, and nil when root is empty or present.
// statement names what the operator wrote and where, already quoted; remove is
// the statement the fix tells them to delete.
func (b *redistributeBlock) refuseAbsentRoot(root, statement, remove string) error {
	if root == "" {
		return nil
	}
	if b.scope.GetContainer(root) != nil {
		return nil
	}
	where := "this config"
	if b.instance != "" {
		where = "network instance " + b.instance
	}
	return fmt.Errorf("%s: %s needs %s configured, and %s has no %s { } block\n"+
		"  without it no %s runs, so the rule would move no route\n"+
		"  fix: configure %s in a %s { } block, or remove %q from the %s block",
		b.path, statement, root, where, root, root, root, root, remove, b.path)
}

// importChain reads one import entry's chain: `filters [ ... ]` and `final`.
// An entry with neither imports every route of the source. Filters with no
// final are refused by name rather than given a default decision, the rule
// every configured policy follows. The names are checked, and the chain
// compiled, by the redistribute orchestrator against the policy root, which
// this package cannot import.
func (b *redistributeBlock) importChain(entry *Tree, source, destination string) (redistribute.ImportRule, error) {
	rule := redistribute.ImportRule{Table: b.table, Source: source, Destination: destination, Filters: entry.GetMultiValues("filters")}
	final, ok := entry.Get("final")
	if !ok {
		if len(rule.Filters) > 0 {
			return redistribute.ImportRule{}, fmt.Errorf("%s: import %q under destination %q names filters and no final; "+
				"every configured policy requires a final decision; write import %s { filters [ NAME ]; final accept; } or final deny",
				b.path, source, destination, source)
		}
		return rule, nil
	}
	switch final {
	case "accept", "deny":
		rule.Final = final
		return rule, nil
	}
	return redistribute.ImportRule{}, fmt.Errorf("%s: import %q under destination %q has an invalid final %q; write final accept or final deny",
		b.path, source, destination, final)
}
