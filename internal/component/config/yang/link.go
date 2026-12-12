// Design: docs/architecture/config/yang-config-design.md -- Decided, not built: modules compiled at build time.

package yang

import (
	"regexp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// Resolved holds a schema after its modules' grafts have been applied. Its
// zero value is invalid. Callers MUST treat the nodes as immutable. A
// successfully linked value is safe for concurrent readers.
type Resolved struct {
	projections        map[string]*ProjectionPlan
	moduleEndpoints    map[string]string
	declarations       []*model.Module // pre-graft declarations in the current selected set
	participantTargets []string
	modules            map[string]*model.Module
	names              []string
	patterns           map[string][]*regexp.Regexp
	identities         map[model.QualifiedName][]model.QualifiedName
	firstPassPaths     []string
}

// Link assembles the schema for modules. It shares untouched declarations
// with the input and copies the path to each graft target before adding
// its children. Callers MUST keep modules and their declarations immutable
// for the lifetime of the linked schema.
func Link(modules []*model.Module) (*Resolved, error) {
	return LinkWithBusParticipants(modules, nil)
}

// LinkWithBusParticipants links the declarations with an explicit sorted,
// normalized participant target snapshot. The build, default set and external
// joins each pass the paths available to their input set.
func LinkWithBusParticipants(modules []*model.Module, participantTargets []string) (*Resolved, error) {
	linked, err := assembleDeclarations(modules, participantTargets)
	if err != nil {
		return nil, err
	}
	for _, module := range modules {
		if len(module.Deviations) != 0 {
			if err := linked.CheckReferences(); err != nil {
				return nil, err
			}
			break
		}
	}
	return linked, nil
}

func assembleDeclarations(modules []*model.Module, participantTargets []string) (*Resolved, error) {
	linked, err := indexLinkedModules(modules)
	if err != nil {
		return nil, err
	}
	pending, err := linked.prepareGrafts()
	if err != nil {
		return nil, err
	}
	pending, err = linked.applyAvailableGrafts(pending)
	if err != nil {
		return nil, err
	}
	if err := linked.addBusParticipantGrafts(participantTargets); err != nil {
		return nil, err
	}
	if len(pending) != 0 && len(participantTargets) != 0 {
		// An ordinary graft may address a section the participant template
		// only just instantiated.
		pending, err = linked.applyAvailableGrafts(pending)
		if err != nil {
			return nil, err
		}
	}
	if len(pending) != 0 {
		return nil, pending[0].conflict(LinkMissingTarget, "")
	}
	if err := linked.applyDeviations(); err != nil {
		return nil, err
	}
	linked.declarations = slices.Clone(modules)
	linked.participantTargets = slices.Clone(participantTargets)
	linked.identities, err = linked.identityClosure()
	if err != nil {
		return nil, err
	}
	linked.firstPassPaths = collectFirstPassPaths(linked)
	return linked, nil
}

// Module returns the linked contents and original metadata of the named
// module. Its contents MUST NOT be modified.
func (s *Resolved) Module(name string) (*model.Module, bool) {
	s.requireLinked()
	module, found := s.modules[name]
	return module, found
}

// ModuleNames returns the names of the linked modules in name order.
func (s *Resolved) ModuleNames() []string {
	s.requireLinked()
	return slices.Clone(s.names)
}

// DerivedIdentities returns all identities derived from base and whether the
// base exists in the linked set. The returned slice MUST remain immutable.
func (s *Resolved) DerivedIdentities(base model.QualifiedName) ([]model.QualifiedName, bool) {
	s.requireLinked()
	derived, found := s.identities[base]
	return derived, found
}

// Pattern returns the compiled expression at index in module's table. The
// returned expression MUST NOT be changed with methods such as Longest.
func (s *Resolved) Pattern(module string, index int) (*regexp.Regexp, bool) {
	s.requireLinked()
	if index < 0 {
		return nil, false
	}
	patterns := s.patterns[module]
	if index >= len(patterns) {
		return nil, false
	}
	return patterns[index], true
}

func (s *Resolved) requireLinked() {
	if s == nil {
		panic("BUG: yang: read a nil linked schema")
	}
	if s.modules == nil {
		panic("BUG: yang: read an uninitialized linked schema")
	}
}

func indexLinkedModules(modules []*model.Module) (*Resolved, error) {
	linked := &Resolved{
		modules:  make(map[string]*model.Module, len(modules)),
		names:    make([]string, 0, len(modules)),
		patterns: make(map[string][]*regexp.Regexp),
	}
	for _, module := range modules {
		if module == nil {
			return nil, &LinkConflict{Kind: LinkInvalidModule}
		}
		if module.Name == "" {
			return nil, &LinkConflict{Kind: LinkInvalidModule}
		}
		if _, exists := linked.modules[module.Name]; exists {
			return nil, &LinkConflict{Kind: LinkDuplicateModule, Module: module.Name}
		}
		linked.modules[module.Name] = module
		linked.names = append(linked.names, module.Name)
	}
	slices.Sort(linked.names)
	return linked, nil
}

type pendingGraft struct {
	module       string
	graft        *model.Graft
	insertBefore string // optional existing sibling for a participant graft
}

func (s *Resolved) prepareGrafts() ([]pendingGraft, error) {
	var pending []pendingGraft
	for _, name := range s.names {
		module := s.modules[name]
		if err := s.compileModulePatterns(module); err != nil {
			return nil, err
		}
		for index := range module.Grafts {
			graft := pendingGraft{module: name, graft: &module.Grafts[index]}
			if !validGraftTarget(graft.graft.Target) {
				return nil, graft.conflict(LinkInvalidTarget, "")
			}
			pending = append(pending, graft)
		}
	}
	slices.SortStableFunc(pending, func(first, second pendingGraft) int {
		return first.graft.Order.Compare(second.graft.Order)
	})
	return pending, nil
}

func validGraftTarget(path []model.QualifiedName) bool {
	if len(path) == 0 {
		return false
	}
	for _, step := range path {
		if step.Module == "" {
			return false
		}
		if step.Local == "" {
			return false
		}
	}
	return true
}

func (s *Resolved) compileModulePatterns(module *model.Module) error {
	if len(module.Patterns) == 0 {
		return nil
	}
	patterns := make([]*regexp.Regexp, len(module.Patterns))
	for index, pattern := range module.Patterns {
		compiled, err := CompilePattern(pattern.Expression)
		if err != nil {
			return &LinkConflict{
				Kind: LinkInvalidPattern, Module: module.Name,
				Location: pattern.Origin.Location, Pattern: pattern.Expression, Cause: err,
			}
		}
		patterns[index] = compiled
	}
	s.patterns[module.Name] = patterns
	return nil
}

// applyAvailableGrafts applies all grafts whose target exists. A remaining
// graft can be retried after participant synthesis creates its target.
func (s *Resolved) applyAvailableGrafts(pending []pendingGraft) ([]pendingGraft, error) {
	for len(pending) > 0 {
		applied, err := s.applyNextGraft(pending)
		if err != nil {
			return nil, err
		}
		if applied < 0 {
			break
		}
		pending = slices.Delete(pending, applied, applied+1)
	}
	return pending, nil
}

// applyNextGraft chooses the earliest graft whose target is available. A
// later graft may create an earlier one's target. The next scan begins
// with that earlier graft so later additions to the same target cannot
// overtake it. Each successful scan consumes one graft.
func (s *Resolved) applyNextGraft(pending []pendingGraft) (int, error) {
	for index, graft := range pending {
		name := graft.graft.Target[0].Module
		owner := s.modules[name]
		if owner == nil {
			continue
		}
		updated, found, err := graft.applyToModule(owner)
		if err != nil {
			return 0, err
		}
		if found {
			s.modules[name] = updated
			return index, nil
		}
	}
	return -1, nil
}

func (g pendingGraft) applyToModule(module *model.Module) (*model.Module, bool, error) {
	candidate := *module
	for index, roots := range [...]*[]*model.Node{&candidate.Nodes, &candidate.RPCs, &candidate.Notifications} {
		updated, found, err := g.applyToNodes(*roots, g.graft.Target)
		if err != nil {
			return nil, false, err
		}
		if found {
			configData := index == 0 && strings.HasSuffix(module.Name, "-conf")
			if configData {
				if err := g.checkEffectiveConfigChildren(*roots); err != nil {
					return nil, false, err
				}
			}
			*roots = updated
			return &candidate, true, nil
		}
	}
	return nil, false, nil
}

// applyToNodes copies a path only when it can reach the complete target.
// Recursion is bounded by the path length. The compiler validates the
// schema-node identifier that supplies that path.
func (g pendingGraft) applyToNodes(nodes []*model.Node, path []model.QualifiedName) ([]*model.Node, bool, error) {
	index := compiledNodeIndex(nodes, path[0])
	if index < 0 {
		return nil, false, nil
	}
	node := nodes[index]
	var children []*model.Node
	var found bool
	var err error
	if len(path) == 1 {
		if !acceptsGraft(node.Kind) {
			return nil, false, g.conflict(LinkNonAugmentableTarget, "")
		}
		children, err = g.appendChildren(node.Children)
		found = err == nil
	} else {
		children, found, err = g.applyToNodes(childrenForTarget(node, path[1]), path[1:])
	}
	if err != nil {
		return nil, false, err
	}
	if !found {
		return nil, false, nil
	}
	candidate := *node
	candidate.Children = children
	updated := slices.Clone(nodes)
	updated[index] = &candidate
	return updated, true, nil
}

// acceptsGraft checks the seven supported target kinds against the linked
// node. The source compiler already checks the same rule before emission.
func acceptsGraft(kind model.NodeKind) bool {
	switch kind {
	case model.NodeContainer, model.NodeList, model.NodeChoice, model.NodeCase,
		model.NodeInput, model.NodeOutput, model.NodeNotification:
		return true
	case model.NodeUnspecified, model.NodeLeaf, model.NodeLeafList, model.NodeRPC,
		model.NodeAction, model.NodeAnyData, model.NodeAnyXML:
		return false
	default:
		// An invalid model value cannot be augmented.
		return false
	}
}

func (g pendingGraft) appendChildren(children []*model.Node) ([]*model.Node, error) {
	updated := make([]*model.Node, 0, len(children)+len(g.graft.Nodes))
	updated = append(updated, children...)
	for _, node := range g.graft.Nodes {
		if node == nil {
			return nil, g.conflict(LinkInvalidChild, "")
		}
		if node.Name == "" {
			return nil, g.conflict(LinkInvalidChild, "")
		}
		if node.Module == "" {
			return nil, g.conflict(LinkInvalidChild, node.Name)
		}
		if slices.ContainsFunc(updated, func(existing *model.Node) bool {
			return existing != nil && existing.Name == node.Name
		}) {
			return nil, g.conflict(LinkDuplicateChild, node.Name)
		}
		updated = append(updated, node)
	}
	if g.insertBefore == "" {
		return updated, nil
	}
	// A participant graft appends one bus container. Move it in front of
	// the first ordinary sibling that follows it in declaration order.
	index := slices.IndexFunc(children, func(node *model.Node) bool {
		return node.Name == g.insertBefore
	})
	if index >= 0 {
		last := len(updated) - 1
		bus := updated[last]
		copy(updated[index+1:], updated[index:last])
		updated[index] = bus
	}
	return updated, nil
}

// ConfModuleNames returns sorted names of resolved config modules (suffix "-conf").
func (r *Resolved) ConfModuleNames() []string {
	return r.moduleNamesBySuffix("-conf")
}

// APIModuleNames returns sorted names of resolved API modules (suffix "-api").
func (r *Resolved) APIModuleNames() []string {
	return r.moduleNamesBySuffix("-api")
}

func (r *Resolved) moduleNamesBySuffix(suffix string) []string {
	var names []string
	for _, name := range r.ModuleNames() {
		if strings.HasSuffix(name, suffix) {
			names = append(names, name)
		}
	}
	return names
}
