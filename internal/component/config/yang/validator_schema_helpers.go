// Design: docs/architecture/config/yang-config-design.md -- linked schema validation.

package yang

import (
	"regexp"
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

func isLeafNode(pos Cursor) bool {
	node := pos.Node()
	return node.IsLeaf() || node.IsLeafList()
}

func listKeys(pos Cursor) []string {
	node := pos.Node()
	switch {
	case node == nil, node.List == nil:
		return nil
	}
	return strings.Fields(node.List.Key)
}

func childOf(parents []Cursor, name string) Cursor {
	for _, parent := range parents {
		if child := parent.DataChild(name); child.Valid() {
			return child
		}
	}
	return Cursor{}
}

// topLevel finds the config sections the reference walk must validate.
// Unlike a typed path, the configured section itself has no prefix.
func (v *Validator) topLevel(own Cursor, name string) []Cursor {
	var found []Cursor
	if child := own.DataChild(name); child.Valid() {
		found = append(found, child)
	}
	if v.schema == nil {
		return found
	}
	for _, module := range v.schema.ConfModuleNames() {
		child := v.schema.ModuleRoot(module).DataChild(name)
		switch {
		case !child.Valid(), len(found) != 0 && child.SameNode(found[0]):
			continue
		}
		found = append(found, child)
	}
	return found
}

func (v *Validator) pattern(ref model.PatternRef) (string, *regexp.Regexp, bool) {
	if v.schema == nil {
		return "", nil, false
	}
	return v.schema.patternExpression(ref)
}

func (r *Resolved) patternExpression(ref model.PatternRef) (string, *regexp.Regexp, bool) {
	pattern, found := r.Pattern(ref.Module, ref.Index)
	if !found {
		return "", nil, false
	}
	module, _ := r.Module(ref.Module)
	return module.Patterns[ref.Index].Expression, pattern, true
}

// LeafConstraintMessages reads the authored messages of a linked type.
func LeafConstraintMessages(leaf Cursor, typ *model.Type) ConstraintMessages {
	if typ == nil {
		return ConstraintMessages{}
	}
	messages := ConstraintMessages{rangeText: typ.RangeMessage, lengthText: typ.LengthMessage}
	if leaf.schema == nil {
		return messages
	}
	for _, ref := range typ.Patterns {
		if ref.ErrorMessage == "" {
			continue
		}
		expression, _, found := leaf.schema.patternExpression(ref)
		if !found {
			continue
		}
		if messages.patterns == nil {
			messages.patterns = make(map[string]string)
		}
		messages.patterns[expression] = ref.ErrorMessage
	}
	return messages
}
