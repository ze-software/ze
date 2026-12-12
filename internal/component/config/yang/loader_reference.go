// Design: docs/architecture/config/yang-config-design.md -- linked leafref checks.
// RFC: standards/rfc/short/rfc7950.md -- Sections 6.4.1, 9.9 and 9.9.2.

package yang

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ErrLeafrefPath marks a leafref whose path the linked schema cannot honor.
var ErrLeafrefPath = errors.New("YANG leafref path invalid")

type LeafrefError struct {
	Origin model.Origin
	err    error
}

func (e *LeafrefError) Error() string { return e.err.Error() }
func (e *LeafrefError) Unwrap() error { return e.err }

func RefuseLeafref(module string, origin model.Origin, path string, err error) error {
	return &LeafrefError{Origin: origin, err: fmt.Errorf("%w: module %s: %s: %s: %w",
		ErrLeafrefPath, module, sourceLocation(origin.Location), path, err)}
}

var ErrMissingLeafrefPath = errors.New("leafref has no path statement: add path \"<path to the referred leaf>\" to the type")

// CheckReferences checks paths on the linked graph so a deviation can also
// invalidate references originating outside its import closure.
func (r *Resolved) CheckReferences() error {
	return r.checkExternalReferences(nil)
}

func (r *Resolved) checkExternalReferences(owners map[string]bool) error {
	var errs []error
	for _, name := range r.ModuleNames() {
		r.checkReferencesAt(r.ModuleRoot(name), owners, &errs)
	}
	return errors.Join(errs...)
}

// checkReferencesAt follows the finite, compiled schema tree.
func (r *Resolved) checkReferencesAt(pos Cursor, owners map[string]bool, errs *[]error) {
	node := pos.Node()
	if isLeafNode(pos) && (owners == nil || owners[node.Module]) {
		if own := GetReferenceExtension(node); own != "" {
			for _, source := range appendTypeSources(nil, node.Type) {
				if own != source {
					*errs = append(*errs, fmt.Errorf("%s: leaf %s names ze:reference %q but its type names %q: remove the leaf's reference or make both sources agree",
						sourceLocation(node.Origin.Location), pos.Path(), own, source))
				}
			}
		}
		for _, typ := range leafrefMembers(node.Type) {
			if err := r.checkLeafref(pos, typ); err != nil {
				*errs = append(*errs, RefuseLeafref(pos.Module().Name, node.Origin, pos.Path(), err))
			}
		}
	}
	for child := range pos.Children() {
		r.checkReferencesAt(child, owners, errs)
	}
}

func sourceLocation(location model.Location) string {
	var text textbuf.Buffer
	if location.File != "" {
		return text.Str(location.File).Byte(':').Int(int64(location.Line)).Byte(':').Int(int64(location.Column)).String()
	}
	if location.Line != 0 {
		return text.Str("line ").Int(int64(location.Line)).Byte(':').Int(int64(location.Column)).String()
	}
	return "unknown"
}

func leafrefMembers(typ *model.Type) []*model.Type {
	if typ == nil {
		return nil
	}
	if typ.Kind == model.TypeLeafref {
		return []*model.Type{typ}
	}
	var members []*model.Type
	for _, member := range typ.Union {
		members = append(members, leafrefMembers(member)...)
	}
	return members
}

func (r *Resolved) checkLeafref(leaf Cursor, typ *model.Type) error {
	target, err := r.leafrefTarget(leaf, typ.Leafref)
	if err != nil {
		return err
	}
	if typ.RequireInstance && representsConfig(leaf) && target.Node().ReadOnly() {
		return fmt.Errorf("the leaf is configuration and requires an instance, but %s is state: "+
			"point the path at a config leaf, or add require-instance false", target.Path())
	}
	return r.checkLinkedLeafrefLoop(leaf, target)
}

func representsConfig(leaf Cursor) bool {
	if leaf.Node().ReadOnly() {
		return false
	}
	for pos := leaf; pos.Node() != nil; pos = pos.Parent() {
		node := pos.Node()
		switch {
		case node.IsOperationSection(), node.Kind == model.NodeNotification:
			return false
		}
	}
	return true
}

func (r *Resolved) checkLinkedLeafrefLoop(leaf, target Cursor) error {
	visited := make(map[*model.Node]bool)
	pending := []Cursor{target}
	for len(pending) > 0 {
		last := len(pending) - 1
		pos := pending[last]
		pending = pending[:last]
		if pos.SameNode(leaf) {
			return fmt.Errorf("the leafref chain through %s comes back to %s: break the loop", target.Path(), leaf.Path())
		}
		if visited[pos.Node()] {
			continue
		}
		visited[pos.Node()] = true
		for _, typ := range leafrefMembers(pos.Node().Type) {
			next, err := r.leafrefTarget(pos, typ.Leafref)
			if err == nil {
				pending = append(pending, next)
			}
		}
	}
	return nil
}

type linkedPathContext struct {
	schema    *Resolved
	leaf      Cursor
	operation Cursor
	params    Cursor
	ref       *model.Leafref
}

func newLinkedPathContext(schema *Resolved, leaf Cursor, ref *model.Leafref) linkedPathContext {
	context := linkedPathContext{schema: schema, leaf: leaf, ref: ref}
	for pos := leaf.Parent(); pos.Node() != nil; pos = pos.Parent() {
		if node := pos.Node(); node.IsOperationSection() {
			context.operation, context.params = pos.Parent(), pos
			break
		} else if node.Kind == model.NodeNotification {
			context.operation, context.params = pos, pos
			break
		}
	}
	return context
}

// dataParent follows the accessible tree past choices, cases and operation
// sections. Operation parameters are children of the operation itself.
func dataParent(pos Cursor) Cursor {
	parent := pos.Parent()
	for parent.Node().IsSchemaGroup() || parent.Node().IsOperationSection() {
		parent = parent.Parent()
	}
	return parent
}

func (ctx linkedPathContext) child(parent Cursor, name string) Cursor {
	if parent.SameNode(ctx.operation) {
		return ctx.params.DataChild(name)
	}
	if child := parent.DataChild(name); child.Valid() {
		return child
	}
	if operation := ctx.operation.Node(); operation != nil && operation.Name == name && dataParent(ctx.operation).SameNode(parent) {
		return ctx.operation
	}
	return Cursor{}
}

// topLevel checks the declared namespace first, including nodes in that
// namespace augmented into another module's top-level choice. An unmatched
// prefixed step then searches by local name, so the refusal can name the
// module that owns the matched node and the prefix to write.
func (ctx linkedPathContext) topLevel(name model.PathName) Cursor {
	if name.Name.Module != "" {
		if found := ctx.child(ctx.schema.ModuleRoot(name.Name.Module), name.Name.Local); found.Valid() && found.Node().Module == name.Name.Module {
			return found
		}
		for _, module := range ctx.schema.names {
			if found := ctx.child(ctx.schema.ModuleRoot(module), name.Name.Local); found.Valid() && found.Node().Module == name.Name.Module {
				return found
			}
		}
	}
	if name.Prefix != "" {
		for _, module := range ctx.schema.names {
			if found := ctx.child(ctx.schema.ModuleRoot(module), name.Name.Local); found.Valid() {
				return found
			}
		}
	}
	return Cursor{}
}

func (r *Resolved) leafrefTarget(leaf Cursor, ref *model.Leafref) (Cursor, error) {
	var tb textbuf.Buffer
	switch {
	case ref == nil, len(ref.Steps) == 0:
		return Cursor{}, ErrMissingLeafrefPath
	}
	ctx := newLinkedPathContext(r, leaf, ref)
	parent := leaf
	for range ref.Up {
		parent = dataParent(parent)
		if !parent.Valid() {
			return Cursor{}, refError(tb.Str("leafref path climbs ").Int(int64(ref.Up)).Str(" levels, above the module root: remove a \"../\""))
		}
	}
	fromRoot := ref.Absolute || parent.Node() == nil
	var node Cursor
	for index, step := range ref.Steps {
		if index == 0 && fromRoot {
			node = ctx.topLevel(step.Name)
		} else {
			node = ctx.child(parent, step.Name.Name.Local)
		}
		if !node.Valid() {
			return Cursor{}, ctx.missingStep(parent, fromRoot, index)
		}
		if err := ctx.checkQualification(step.Name, node); err != nil {
			return Cursor{}, refError(tb.Str("leafref path ").Quoted(ref.Text).Str(": ").Str(err.Error()))
		}
		if err := ctx.checkPathKeys(node, step.Keys); err != nil {
			return Cursor{}, err
		}
		parent = node
	}
	if target := node.Node(); !target.IsLeaf() && !target.IsLeafList() {
		return Cursor{}, refError(tb.Str("leafref path ").Quoted(ref.Text).Str(" ends at ").Quoted(target.Name).Str(", which is not a leaf or leaf-list: extend the path to a leaf"))
	}
	return node, nil
}

func (ctx linkedPathContext) missingStep(parent Cursor, fromRoot bool, index int) error {
	var tb textbuf.Buffer
	step := ctx.ref.Steps[index].Name
	written := writtenName(step)
	tb.Str("leafref path ").Quoted(ctx.ref.Text).Str(" names no node ").Quoted(written)
	if fromRoot {
		if fix := ctx.rootPathFix(index); fix != "" {
			return refError(tb.Str(fix))
		}
	}
	if index == 0 && fromRoot {
		parent = ctx.schema.ModuleRoot(step.Name.Module)
	}
	if operation := parent.Child(step.Name.Local).Node(); operation.IsOperation() {
		tb.Str(": ").Quoted(written).Str(" is ").Str(operationName(operation)).
			Str(", not a data node, and of the rpcs, actions and notifications the accessible tree holds only the operation the referring leaf is defined in (RFC 7950 Section 6.4.1)")
	} else if index == 0 && fromRoot && step.Prefix == "" {
		tb.Str(": an unprefixed name names a node of module ").Str(ctx.leaf.Node().Module).
			Str(" (RFC 7950 Section 6.4.1), whose top level holds none called ").Quoted(written)
	}
	return refError(tb.Str(": correct the path to name an existing leaf"))
}

func operationName(node *model.Node) string {
	// Only operation nodes reach this formatter.
	//exhaustive:ignore
	switch node.Kind {
	case model.NodeRPC:
		return "an rpc"
	case model.NodeAction:
		return "an action"
	case model.NodeNotification:
		return "a notification"
	default:
		panic("BUG: operationName requires an operation node")
	}
}

func writtenName(name model.PathName) string {
	if name.Prefix == "" {
		return name.Name.Local
	}
	return name.Prefix + ":" + name.Name.Local
}

func (ctx linkedPathContext) checkQualification(name model.PathName, pos Cursor) error {
	node := pos.Node()
	if node == nil {
		if name.Prefix == "" {
			return nil
		}
		return refError(new(textbuf.Buffer).Str("names no node ").Quoted(writtenName(name)))
	}
	if name.Name.Module == node.Module {
		return nil
	}
	var tb textbuf.Buffer
	switch {
	case name.Prefix == "":
		tb.Quoted(writtenName(name)).Str(" has no prefix, so it names module ").Str(ctx.leaf.Node().Module).
			Str(" (RFC 7950 Section 6.4.1), but ").Quoted(node.Name).Str(" belongs to module ").Str(node.Module).Str(": ")
	case name.Name.Module == "":
		tb.Str("prefix ").Quoted(name.Prefix).Str(" of ").Quoted(writtenName(name)).Str(" is neither the prefix of module ").
			Str(ctx.ref.Origin.Module).Str(", where the path is written, nor one it imports: ")
	default:
		tb.Str("prefix ").Quoted(name.Prefix).Str(" names module ").Str(name.Name.Module).
			Str(", but ").Quoted(node.Name).Str(" belongs to module ").Str(node.Module).Str(": ")
	}
	return refError(ctx.prefixFix(&tb, node.Module, name.Name.Local))
}

func (ctx linkedPathContext) checkPathKeys(pos Cursor, keys []model.PathKey) error {
	if len(keys) == 0 {
		return nil
	}
	var tb textbuf.Buffer
	node := pos.Node()
	if !node.IsList() {
		return refError(tb.Str("leafref path ").Quoted(ctx.ref.Text).Str(" puts a predicate on ").Quoted(node.Name).Str(", which is not a list: remove the predicate"))
	}
	listKeys := strings.Fields(node.List.Key)
	seen := make(map[string]bool, len(keys))
	for _, key := range keys {
		name := key.Name.Name.Local
		if !slices.Contains(listKeys, name) {
			return refError(tb.Str("leafref path ").Quoted(ctx.ref.Text).Str(" tests ").Quoted(name).Str(", which is not a key of list ").Quoted(node.Name).Str(": test only the keys ").Quoted(node.List.Key))
		}
		if seen[name] {
			return refError(tb.Str("leafref path ").Quoted(ctx.ref.Text).Str(" tests key ").Quoted(name).Str(" twice: give one equality test per key"))
		}
		seen[name] = true
		leaf := pos.DataChild(name)
		if err := ctx.checkQualification(key.Name, leaf); err != nil {
			return refError(tb.Str("leafref path ").Quoted(ctx.ref.Text).Str(": ").Str(err.Error()))
		}
		if !leaf.Valid() {
			return refError(tb.Str("leafref path ").Quoted(ctx.ref.Text).Str(" tests key ").Quoted(name).
				Str(", which list ").Quoted(node.Name).Str(" names but does not define: correct the list's key statement"))
		}
		if err := ctx.checkKeyExpression(key); err != nil {
			return refError(tb.Str("leafref path ").Quoted(ctx.ref.Text).Str(": ").Str(err.Error()))
		}
	}
	return nil
}

func (ctx linkedPathContext) checkKeyExpression(key model.PathKey) error {
	var tb textbuf.Buffer
	pos := ctx.leaf
	for range key.Up {
		pos = dataParent(pos)
		if !pos.Valid() {
			return refError(tb.Str("current() climbs above the module root"))
		}
	}
	for _, step := range key.Nodes {
		if pos.Node() == nil {
			pos = ctx.topLevel(step)
		} else {
			pos = ctx.child(pos, step.Name.Local)
		}
		if !pos.Valid() {
			return refError(tb.Str("current() expression names no node ").Quoted(writtenName(step)))
		}
		if err := ctx.checkQualification(step, pos); err != nil {
			return err
		}
	}
	if !pos.Node().IsLeaf() {
		return refError(tb.Str("current() expression ends at ").Quoted(pos.Node().Name).Str(", which is not a leaf"))
	}
	return nil
}
