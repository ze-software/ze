// Design: docs/architecture/config/yang-config-design.md -- linked leafref diagnostics.
// RFC: standards/rfc/short/rfc7950.md -- Sections 6.4.1 and 9.9.2.

package yang

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/textbuf"
)

type referenceError struct{ message string }

func (e *referenceError) Error() string { return e.message }

func refError(text *textbuf.Buffer) error {
	return &referenceError{message: text.String()}
}

func (ctx linkedPathContext) rootPathFix(failed int) string {
	steps := ctx.ref.Steps
	if !slices.ContainsFunc(steps[:failed+1], func(step model.PathStep) bool { return step.Name.Prefix == "" }) {
		return ""
	}
	if fix := ctx.rootStepsFix(steps); fix != "" {
		return fix
	}
	return ctx.rootStepsFix(steps[:failed+1])
}

// rootStepsFix finds a candidate path by local names and suggests the
// exact prefixes and imports needed for its actual namespaces.
func (ctx linkedPathContext) rootStepsFix(steps []model.PathStep) string {
	if ctx.ref.Origin.Module == "" {
		return ""
	}
	for _, step := range steps {
		if len(step.Keys) != 0 {
			return ""
		}
	}
	for _, module := range ctx.schema.names {
		nodes := ctx.localChain(ctx.schema.ModuleRoot(module), steps)
		if len(nodes) != 0 {
			return ctx.describeRootFix(nodes)
		}
	}
	return ""
}

func (ctx linkedPathContext) localChain(parent Cursor, steps []model.PathStep) []*model.Node {
	nodes := make([]*model.Node, 0, len(steps))
	for _, step := range steps {
		child := ctx.child(parent, step.Name.Name.Local)
		if !child.Valid() {
			return nil
		}
		nodes = append(nodes, child.Node())
		parent = child
	}
	return nodes
}

func (ctx linkedPathContext) describeRootFix(nodes []*model.Node) string {
	var path textbuf.Buffer
	var imports []string
	for _, node := range nodes {
		prefix, held := ctx.writtenPrefix(node.Module)
		if imp := importSuggestion(node.Module, prefix); !held && !slices.Contains(imports, imp) {
			imports = append(imports, imp)
		}
		path.Byte('/').Str(prefix).Byte(':').Str(node.Name)
	}
	var message textbuf.Buffer
	holder, namespace := nodes[0].Module, ctx.leaf.Node().Module
	if holder == namespace {
		message.Str(": module ").Str(holder).Str(", the module of the referring node, holds this path: ")
	} else {
		message.Str(": an unprefixed name names a node of module ").Str(namespace).
			Str(" (RFC 7950 Section 6.4.1), and module ").Str(holder).Str(" holds this path: ")
	}
	if len(imports) != 0 {
		message.Str("add ")
		for index, imp := range imports {
			if index != 0 {
				message.Str(" and ")
			}
			message.Quoted(imp)
		}
		message.Str(" to module ").Str(ctx.ref.Origin.Module).Str(" and ")
	}
	return message.Str("write ").Quoted(path.String()).String()
}

func (ctx linkedPathContext) prefixFix(message *textbuf.Buffer, owner, local string) *textbuf.Buffer {
	written := ctx.ref.Origin
	prefix, imported := ctx.writtenPrefix(owner)
	if written.Module != owner && ctx.ref.InGrouping && ctx.leaf.Node().Module == owner {
		return message.Str("the path is written in a grouping of module ").Str(written.Module).Str(" used in module ").
			Str(owner).Str(", where an unprefixed name takes the namespace of the using module: write ").Quoted(local).
			Str(" with no prefix")
	}
	if !imported {
		message.Str("module ").Str(written.Module).Str(" does not import ").Str(owner).Str(": add ").
			Quoted(importSuggestion(owner, prefix)).Str(" to module ").Str(written.Module).Str(" and ")
	}
	return message.Str("write ").Quoted(prefix + ":" + local)
}

func importSuggestion(owner, prefix string) string {
	return "import " + owner + " { prefix " + prefix + "; }"
}

// writtenPrefix reads the exact lexical import scope in which the path was
// written. An included submodule has its own imports and belongs-to prefix.
func (ctx linkedPathContext) writtenPrefix(owner string) (string, bool) {
	origin := ctx.ref.Origin
	if written, found := ctx.schema.Module(origin.Module); found {
		if origin.Module == owner {
			return sourcePrefix(written, origin.Source), true
		}
		for _, imported := range written.Imports {
			if imported.Source == origin.Source && imported.Module == owner {
				return imported.Prefix, true
			}
		}
	}
	if module, found := ctx.schema.Module(owner); found {
		return module.Prefix, false
	}
	return owner, false
}

func sourcePrefix(module *model.Module, sourceName string) string {
	for _, source := range module.Sources {
		if source.Name == sourceName {
			return source.Prefix
		}
	}
	return module.Prefix
}
