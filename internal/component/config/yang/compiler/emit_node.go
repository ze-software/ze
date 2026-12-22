// Design: docs/architecture/config/yang-config-design.md -- modules compiled at build time.
// Related: emit.go -- module metadata and graft extraction.

package compiler

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	gyang "github.com/openconfig/goyang/pkg/yang"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

func (e *schemaEmitter) node(entry *gyang.Entry, module *model.Module, parent []model.QualifiedName, prototype bool) (*model.Node, error) {
	kind, err := emitNodeKind(entry)
	if err != nil {
		return nil, err
	}
	var owner string
	if !prototype {
		namespace := valueText(entry.Namespace())
		owner = e.namespaces[namespace]
		if owner == "" {
			return nil, fmt.Errorf("%s: %s has no module for namespace %q", gyang.Source(entry.Node), entry.Path(), namespace)
		}
	}
	node := &model.Node{
		Name:            entry.Name,
		Module:          owner,
		Prefix:          valueText(entry.Prefix),
		Kind:            kind,
		Origin:          emitOrigin(entry.Node),
		Order:           StatementOrder(entry.Node),
		Config:          emitTriState(entry.Config),
		EffectiveConfig: model.True,
		Mandatory:       emitTriState(entry.Mandatory),
		Presence:        len(entry.Extra["presence"]) != 0,
		Description:     entry.Description,
		Units:           entry.Units,
		Defaults:        slices.Clone(entry.Default),
		When:            extraArguments(entry, "when"),
		Must:            extraArguments(entry, "must"),
	}
	if entry.ReadOnly() {
		node.EffectiveConfig = model.False
	}
	// The artificial case shares the member's statement and copies its config,
	// but only the member declared those properties. A refine can give the case
	// a config of its own.
	statement := entry.Node.Statement()
	if kind != model.NodeCase || statement.Keyword == keywordCase {
		node.Declared = emitDeclaredProperties(statement)
	} else if e.refined[entry]&model.PropertyConfig == 0 {
		node.Config = model.Unspecified
	}
	node.Declared |= e.refined[entry]
	if entry.ListAttr != nil {
		node.List = &model.List{
			Key:           entry.Key,
			Unique:        extraArguments(entry, "unique"),
			MinElements:   entry.ListAttr.MinElements,
			MaxElements:   entry.ListAttr.MaxElements,
			OrderedByUser: entry.ListAttr.OrderedByUser,
		}
	}
	if kind == model.NodeLeaf || kind == model.NodeLeafList {
		node.Type, err = emitType(entryTypeStatement(entry), owner, module)
		if err != nil {
			if invalid, isSyntax := errors.AsType[*leafrefSyntaxError](err); isSyntax {
				root := entry
				for root.Parent != nil {
					root = root.Parent
				}
				return nil, configyang.RefuseLeafref(root.Name, node.Origin, entry.Path(), invalid)
			}
			return nil, err
		}
	}
	node.Extensions, err = e.extensions(entry.Exts)
	if err != nil {
		return nil, err
	}
	// A fresh slice: appending to parent would let siblings share its spare capacity.
	path := slices.Concat(parent, []model.QualifiedName{{Module: owner, Local: entry.Name}})
	node.Children, err = e.children(entry, module, path, prototype)
	if err != nil {
		return nil, err
	}
	if entry.RPC != nil {
		sections, err := e.operationSections(entry.RPC, module, path, prototype)
		if err != nil {
			return nil, err
		}
		node.Children = append(node.Children, sections...)
	}
	return node, nil
}

func (e *schemaEmitter) operationSections(rpc *gyang.RPCEntry, module *model.Module, path []model.QualifiedName, prototype bool) ([]*model.Node, error) {
	var sections []*model.Node
	var implicit []*model.Node
	for _, section := range [...]*gyang.Entry{rpc.Input, rpc.Output} {
		if section == nil {
			continue
		}
		if section.Node == nil {
			node, kept, err := e.implicitSection(section, module, path, prototype)
			if err != nil {
				return nil, err
			}
			if kept {
				implicit = append(implicit, node)
			}
			continue
		}
		node, err := e.node(section, module, path, prototype)
		if err != nil {
			return nil, err
		}
		sections = append(sections, node)
	}
	slices.SortFunc(sections, func(a, b *model.Node) int { return a.Order.Compare(b.Order) })
	return append(sections, implicit...), nil
}

// implicitSection keeps a section created by a uses-local augment with its
// grouping instance, and answers kept true with it. For a module-level augment
// it records only the graft and answers kept false: linking the selected graft
// creates the section.
func (e *schemaEmitter) implicitSection(section *gyang.Entry, module *model.Module, path []model.QualifiedName, prototype bool) (node *model.Node, kept bool, err error) {
	owner := path[len(path)-1].Module
	sectionPath := slices.Concat(path, []model.QualifiedName{{Module: owner, Local: section.Name}})
	children, err := e.children(section, module, sectionPath, prototype)
	if err != nil {
		return nil, false, err
	}
	hasLocalAugment := slices.ContainsFunc(section.Augmented, func(augment *gyang.Entry) bool {
		return augment.Node != nil && augment.Node.ParentNode().Kind() == keywordUses
	})
	if !hasLocalAugment {
		return nil, false, nil
	}
	kind := model.NodeInput
	if section.Kind == gyang.OutputEntry {
		kind = model.NodeOutput
	}
	config := model.True
	if section.ReadOnly() {
		config = model.False
	}
	return &model.Node{
		Name: section.Name, Module: owner, Kind: kind, EffectiveConfig: config, Children: children,
	}, true, nil
}

func emitNodeKind(entry *gyang.Entry) (model.NodeKind, error) {
	if entry.Node == nil {
		return model.NodeUnspecified, fmt.Errorf("%s: schema node has no declaration", entry.Path())
	}
	if entry.IsLeafList() {
		// goyang represents a leaf-list as a leaf AST with list attributes.
		return model.NodeLeafList, nil
	}
	switch entry.Node.Kind() {
	case keywordContainer:
		return model.NodeContainer, nil
	case keywordList:
		return model.NodeList, nil
	case keywordLeaf:
		return model.NodeLeaf, nil
	case keywordChoice:
		return model.NodeChoice, nil
	case keywordCase:
		return model.NodeCase, nil
	case "rpc":
		return model.NodeRPC, nil
	case "action":
		return model.NodeAction, nil
	case "input":
		return model.NodeInput, nil
	case "output":
		return model.NodeOutput, nil
	case "notification":
		return model.NodeNotification, nil
	case keywordAnydata:
		return model.NodeAnyData, nil
	case keywordAnyxml:
		return model.NodeAnyXML, nil
	default:
		return model.NodeUnspecified, fmt.Errorf("%s: %s: unsupported schema node kind %q",
			gyang.Source(entry.Node), entry.Path(), entry.Node.Kind())
	}
}

func emitTriState(state gyang.TriState) model.TriState {
	switch state {
	case gyang.TSUnset:
		return model.Unspecified
	case gyang.TSFalse:
		return model.False
	case gyang.TSTrue:
		return model.True
	default:
		panic("BUG: unexpected tri-state in resolved YANG entry")
	}
}

func emitDeclaredProperties(statement *gyang.Statement) model.PropertySet {
	var properties model.PropertySet
	for _, property := range statement.SubStatements() {
		switch property.Keyword {
		case "config":
			properties |= model.PropertyConfig
		case "default":
			properties |= model.PropertyDefault
		case "mandatory":
			properties |= model.PropertyMandatory
		case "min-elements":
			properties |= model.PropertyMinElements
		case "max-elements":
			properties |= model.PropertyMaxElements
		case "must":
			properties |= model.PropertyMust
		case "type":
			properties |= model.PropertyType
		case "unique":
			properties |= model.PropertyUnique
		case "units":
			properties |= model.PropertyUnits
		}
	}
	return properties
}

func extraArguments(entry *gyang.Entry, keyword string) []string {
	var values []string
	for _, extra := range entry.Extra[keyword] {
		if node, ok := extra.(gyang.Node); ok {
			values = append(values, node.NName())
		}
	}
	return values
}

func (e *schemaEmitter) extensions(statements []*gyang.Statement) ([]model.Extension, error) {
	return emitExtensions(statements, func(statement *gyang.Statement) *gyang.Module {
		return e.extensionSources[statement]
	})
}

// emitExtensions resolves each extension in the module that declared it.
// A node may combine statements from several modules through an augment.
func emitExtensions(statements []*gyang.Statement, declaredIn func(*gyang.Statement) *gyang.Module) ([]model.Extension, error) {
	var extensions []model.Extension
	for _, statement := range statements {
		prefix, keyword, qualified := strings.Cut(statement.Keyword, ":")
		source := declaredIn(statement)
		switch {
		case source == nil, !qualified:
			return nil, fmt.Errorf("%s: no source for extension %q", statement.Location(), statement.Keyword)
		}
		owner := gyang.FindModuleByPrefix(source, prefix)
		if owner == nil {
			return nil, fmt.Errorf("%s: no module for extension %q", statement.Location(), statement.Keyword)
		}
		origin := emitOrigin(source)
		origin.Location = emitStatementLocation(statement)
		extensions = append(extensions, model.Extension{
			Name:          model.QualifiedName{Module: belongingModule(owner), Local: keyword},
			Argument:      statement.Argument,
			HasArgument:   statement.HasArgument,
			Origin:        origin,
			Substatements: emitExtensionStatements(statement.SubStatements(), origin),
		})
	}
	return extensions, nil
}

// emitExtensionStatements descends through the source's parsed statement tree.
func emitExtensionStatements(statements []*gyang.Statement, origin model.Origin) []model.Statement {
	if len(statements) == 0 {
		return nil
	}
	emitted := make([]model.Statement, 0, len(statements))
	for _, statement := range statements {
		at := origin
		at.Location = emitStatementLocation(statement)
		emitted = append(emitted, model.Statement{
			Keyword:       statement.Keyword,
			Argument:      statement.Argument,
			HasArgument:   statement.HasArgument,
			Origin:        at,
			Substatements: emitExtensionStatements(statement.SubStatements(), at),
		})
	}
	return emitted
}

// The YANG statement keywords the compiler branches on, as goyang's
// Statement.Keyword and Node.Kind spell them.
const (
	keywordAnydata   = "anydata"
	keywordAnyxml    = "anyxml"
	keywordCase      = "case"
	keywordChoice    = "choice"
	keywordContainer = "container"
	keywordLeaf      = "leaf"
	keywordLeafList  = "leaf-list"
	keywordList      = "list"
	keywordUses      = "uses"
)
