// Design: docs/architecture/config/yang-config-design.md -- synthesized bus participant schema augmentation.
// Related: link.go -- applies participants after target discovery, before deviations.

package yang

import (
	"errors"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	busParticipantsNamespace   = "urn:ze:bus:participants"
	busParticipantsPrefix      = "buspart"
	busParticipantsSource      = busParticipantsModuleName + ".yang"
	busParticipantsRevision    = "2026-11-24"
	busParticipantGroupingName = "participant-bus"
	busParticipantPresence     = "Configure bus delivery rules for this participant."
	busParticipantDescription  = "Message bus delivery and filtering rules for this participant."
	busParticipantHelp         = "Configure message bus delivery and filtering rules for this participant."
)

var participantBusTemplate = model.Node{
	Name:            busContainerName,
	Module:          busParticipantsModuleName,
	Prefix:          busParticipantsPrefix,
	Kind:            model.NodeContainer,
	EffectiveConfig: model.True,
	Presence:        true,
	Description:     busParticipantDescription,
}

type busParticipantTarget struct {
	path []model.QualifiedName
	pos  Cursor
}

// addBusParticipantGrafts instantiates the bus template at the selected
// registered targets over the graph before deviations. The caller passes a
// single sorted, deduplicated BusParticipantTargets snapshot per candidate.
func (s *Resolved) addBusParticipantGrafts(targets []string) error {
	if len(targets) == 0 {
		return nil
	}
	plugin, havePlugin := s.modules[busPluginConfModuleName]
	// refuse-by-default: guards assembleDeclarations -- linking a subset without the plugin schema cannot add participant grafts
	if !havePlugin {
		return nil
	}
	// refuse-by-default: guards assembleDeclarations -- linking a subset without Ze extensions cannot add participant grafts
	if _, haveExtensions := s.modules[busExtensionsModuleName]; !haveExtensions {
		return nil
	}

	confModules := s.ConfModuleNames()
	var eligible []busParticipantTarget
	for _, target := range targets {
		if resolved, ok := s.resolveBusParticipantTarget(confModules, target); ok {
			eligible = append(eligible, resolved)
		}
	}
	if len(eligible) == 0 {
		return nil
	}
	if _, held := s.modules[busParticipantsModuleName]; held {
		return &LinkConflict{Kind: LinkDuplicateModule, Module: busParticipantsModuleName}
	}
	grouping, found := plugin.Grouping(busParticipantGroupingName)
	if !found {
		return errors.New("module " + quoted(plugin.Name) + " has no grouping " + quoted(busParticipantGroupingName))
	}
	module := s.busParticipantModule(eligible, grouping)
	for index, target := range eligible {
		graft := &module.Grafts[index]
		pending := pendingGraft{
			module:       module.Name,
			graft:        graft,
			insertBefore: s.nextParticipantSibling(target, graft.Order),
		}
		owner := target.path[0].Module
		updated, applied, err := pending.applyToModule(s.modules[owner])
		if err != nil {
			return err
		}
		if !applied {
			return pending.conflict(LinkMissingTarget, "")
		}
		s.modules[owner] = updated
	}
	s.modules[module.Name] = module
	index, _ := slices.BinarySearch(s.names, module.Name)
	s.names = slices.Insert(s.names, index, module.Name)
	return nil
}

// resolveBusParticipantTarget uses direct writable containers and lists, the
// nodes the text synthesizer indexed. Choices and cases cannot be targeted by
// a registered short path. The path retains each grafted child's namespace.
func (s *Resolved) resolveBusParticipantTarget(confModules []string, registered string) (busParticipantTarget, bool) {
	parts := strings.Split(strings.TrimPrefix(registered, "/"), "/")
	for _, name := range confModules {
		pos := s.ModuleRoot(name)
		path := make([]model.QualifiedName, 0, len(parts))
		for _, part := range parts {
			pos = pos.Child(part)
			if !writableParticipantNode(pos.Node()) {
				break
			}
			node := pos.Node()
			path = append(path, model.QualifiedName{Module: node.Module, Local: node.Name})
		}
		if len(path) != len(parts) {
			continue
		}
		if writableParticipantNode(pos.Child(busContainerName).Node()) {
			return busParticipantTarget{}, false
		}
		return busParticipantTarget{path: path, pos: pos}, true
	}
	return busParticipantTarget{}, false
}

func writableParticipantNode(node *model.Node) bool {
	switch {
	case node == nil, node.EffectiveConfig == model.False:
		return false
	case node.Kind == model.NodeList, node.Kind == model.NodeContainer:
		return true
	default:
		return false
	}
}

// nextParticipantSibling finds the next already-applied contribution to the
// same target in definition order. Target discovery needs the ordinary grafts
// first, yet a contribution ordered after the bus module still follows bus.
func (s *Resolved) nextParticipantSibling(target busParticipantTarget, order model.OrderKey) string {
	var follower *model.Graft
	for _, name := range s.names {
		module := s.modules[name]
		for index := range module.Grafts {
			graft := &module.Grafts[index]
			if len(graft.Nodes) == 0 {
				continue
			}
			if graft.Order.Compare(order) <= 0 {
				continue
			}
			if !slices.Equal(graft.Target, target.path) {
				continue
			}
			if follower != nil && graft.Order.Compare(follower.Order) >= 0 {
				continue
			}
			if target.pos.Child(graft.Nodes[0].Name).Valid() {
				follower = graft
			}
		}
	}
	if follower != nil {
		return follower.Nodes[0].Name
	}
	return ""
}

func (s *Resolved) busParticipantModule(targets []busParticipantTarget, grouping *model.Grouping) *model.Module {
	imports := s.busParticipantImports(targets)
	module := &model.Module{
		Name:            busParticipantsModuleName,
		Namespace:       busParticipantsNamespace,
		Prefix:          busParticipantsPrefix,
		HasBody:         true,
		DeclaresAugment: true,
		Imports:         imports,
		Sources: []model.Source{{
			Name: busParticipantsModuleName, File: busParticipantsSource,
			Prefix: busParticipantsPrefix, Revision: busParticipantsRevision,
		}},
		Grafts: make([]model.Graft, 0, len(targets)),
	}
	children := make([]*model.Node, 0, len(grouping.Nodes))
	for _, node := range grouping.Nodes {
		children = append(children, instantiateParticipantNode(node))
	}
	for index, target := range targets {
		// The virtual source has namespace, prefix, imports, description and
		// revision before its grafts. Each rendered graft occupies nine lines.
		position := len(imports) + 4 + index
		line := 12 + len(imports) + 9*index
		bus := participantBusTemplate
		bus.Origin = busParticipantOrigin(line+1, 9)
		bus.Order = busParticipantOrder(position, 0)
		bus.Children = children
		bus.Extensions = []model.Extension{{
			Name:        model.QualifiedName{Module: busExtensionsModuleName, Local: "help"},
			Argument:    busParticipantHelp,
			HasArgument: true,
			Origin:      busParticipantOrigin(line+4, 13),
		}}
		module.Grafts = append(module.Grafts, model.Graft{
			Target: target.path, Order: busParticipantOrder(position),
			Origin: busParticipantOrigin(line, 5), Nodes: []*model.Node{&bus},
		})
	}
	return module
}

func (s *Resolved) busParticipantImports(targets []busParticipantTarget) []model.Import {
	prefixes := map[string]string{busExtensionsModuleName: "ze", busPluginConfModuleName: "plug"}
	names := []string{busExtensionsModuleName, busPluginConfModuleName}
	for _, target := range targets {
		for _, part := range target.path {
			if _, seen := prefixes[part.Module]; !seen {
				prefixes[part.Module] = ""
				names = append(names, part.Module)
			}
		}
	}
	slices.Sort(names[2:])
	imports := make([]model.Import, len(names))
	for index, name := range names {
		prefix := prefixes[name]
		if index >= 2 {
			var value textbuf.Buffer
			prefix = value.Byte('m').Int(int64(index - 2)).String()
		}
		var revision string
		for _, source := range s.modules[name].Sources {
			if source.Name == name {
				revision = source.Revision
				break
			}
		}
		imports[index] = model.Import{Module: name, Prefix: prefix, Source: busParticipantsModuleName, Revision: revision}
	}
	return imports
}

func busParticipantOrigin(line, column int) model.Origin {
	return model.Origin{
		Module: busParticipantsModuleName, Source: busParticipantsModuleName,
		Location: model.Location{File: busParticipantsSource, Line: line, Column: column},
	}
}

func busParticipantOrder(position ...int) model.OrderKey {
	return model.OrderKey{Module: busParticipantsModuleName, Source: busParticipantsModuleName, Position: position}
}

// instantiateParticipantNode retains lexical provenance and compiled pattern
// ownership while binding the grouping instance to the virtual namespace.
func instantiateParticipantNode(source *model.Node) *model.Node {
	instantiated := *source
	instantiated.Module = busParticipantsModuleName
	instantiated.Prefix = busParticipantsPrefix
	instantiated.Children = slices.Clone(source.Children)
	for index, child := range source.Children {
		instantiated.Children[index] = instantiateParticipantNode(child)
	}
	instantiated.Type = instantiateParticipantType(source.Type)
	return &instantiated
}

func instantiateParticipantType(source *model.Type) *model.Type {
	if source == nil {
		return nil
	}
	if source.Leafref != nil {
		instantiated := *source
		instantiated.Leafref = instantiateParticipantLeafref(source.Leafref)
		return &instantiated
	}
	var members []*model.Type
	for index, member := range source.Union {
		instantiated := instantiateParticipantType(member)
		if instantiated == member {
			continue
		}
		if members == nil {
			members = slices.Clone(source.Union)
		}
		members[index] = instantiated
	}
	if members == nil {
		return source
	}
	instantiated := *source
	instantiated.Union = members
	return &instantiated
}

func instantiateParticipantLeafref(source *model.Leafref) *model.Leafref {
	instantiated := *source
	instantiated.Steps = slices.Clone(source.Steps)
	for index := range instantiated.Steps {
		step := &instantiated.Steps[index]
		step.Name = participantPathName(step.Name)
		step.Keys = slices.Clone(step.Keys)
		for ki := range step.Keys {
			key := &step.Keys[ki]
			key.Name = participantPathName(key.Name)
			key.Nodes = slices.Clone(key.Nodes)
			for ni := range key.Nodes {
				key.Nodes[ni] = participantPathName(key.Nodes[ni])
			}
		}
	}
	return &instantiated
}

func participantPathName(name model.PathName) model.PathName {
	if name.Prefix == "" {
		name.Name.Module = busParticipantsModuleName
	}
	return name
}
