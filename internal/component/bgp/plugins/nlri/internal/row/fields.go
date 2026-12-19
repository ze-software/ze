// Design: docs/architecture/config/syntax.md -- named fields in compact NLRI rows.
// Related: ../../flowspec/yang/ze-flowspec-conf.yang -- bracketed match terms.

// Package row reads the named fields shared by compact BGP family grammars.
// Each plugin supplies its compiled grouping, so new leaves and restrictions
// reach both directions without a separate list of accepted names.
package row

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/suggest"
)

// Fields maps keywords to a plugin's compiled payload. A nonempty Leading
// names the leaf that precedes the keyword pairs without its own keyword.
// Set Brackets for families whose encoder groups repeated values in brackets.
type Fields struct {
	Node     *model.Node
	Leading  string
	Brackets bool
	Aliases  map[string]string
}

// Payload returns the one container of the plugin's route grouping.
func Payload(module *model.Module) *model.Node {
	group, found := module.Grouping("route")
	if !found {
		panic("BUG: missing route grouping in " + module.Name)
	}
	if len(group.Nodes) != 1 {
		panic("BUG: expected one route container in " + module.Name)
	}
	return group.Nodes[0]
}

// Parse consumes the plugin's positional field followed by named fields.
func (f Fields) Parse(words []string) (*config.Tree, error) {
	tree := config.NewTree()
	if f.Leading != "" {
		if len(words) == 0 {
			return nil, fmt.Errorf("missing %s for %s", f.Leading, f.Node.Name)
		}
		if err := Set(tree, f.Node, f.Leading, words[0]); err != nil {
			return nil, err
		}
		words = words[1:]
	}
	for len(words) > 0 {
		key := words[0]
		if alias, ok := f.Aliases[key]; ok {
			key = alias
		}
		if len(words) < 2 {
			return nil, fmt.Errorf("missing value for %s", key)
		}
		values := words[1:2]
		words = words[2:]
		if values[0] == "[" {
			if !f.Brackets {
				return nil, fmt.Errorf("%s takes a single value", key)
			}
			end := slices.Index(words, "]")
			if end <= 0 {
				return nil, fmt.Errorf("%s requires a nonempty list ending in ]", key)
			}
			values, words = words[:end], words[end+1:]
		}
		if err := Set(tree, f.Node, key, values...); err != nil {
			return nil, err
		}
	}
	return tree, nil
}

// Set checks the field against its YANG type. Append all terms in a bracketed
// match together so the leaf-list's scalar mirror is built only once.
func Set(tree *config.Tree, node *model.Node, key string, values ...string) error {
	field := node.DataChild(key)
	if field == nil {
		var names []string
		for child := range node.DataChildren() {
			names = append(names, child.Name)
		}
		if fix := suggest.Command(key, names); fix != "" {
			return fmt.Errorf("unknown %s field %q, did you mean %s?", node.Name, key, fix)
		}
		return fmt.Errorf("unknown %s field %q, use one of %s", node.Name, key, strings.Join(names, ", "))
	}
	if !field.IsLeafList() {
		if !field.IsLeaf() {
			return fmt.Errorf("%s requires a block", key)
		}
		if len(values) != 1 {
			return fmt.Errorf("%s requires exactly one value", key)
		}
		if _, present := tree.Get(key); present {
			return fmt.Errorf("duplicate %s field %q", node.Name, key)
		}
	}
	validator, err := config.YANGValidator()
	if err != nil {
		return err
	}
	for _, value := range values {
		if err := validator.ValidateType(key, field.Type, value); err != nil {
			return fmt.Errorf("%s %q: %w", key, value, err)
		}
	}
	if field.IsLeafList() {
		tree.AppendSequence(key, values)
		return nil
	}
	tree.Set(key, values[0])
	return nil
}

// Format prints the positional field first. A leading RD stays before the
// operation, and the remaining fields keep the order the operator wrote.
func (f Fields) Format(tree *config.Tree) ([]string, error) {
	var words []string
	if f.Leading != "" {
		first, ok := tree.Get(f.Leading)
		if !ok {
			return nil, fmt.Errorf("missing %s for %s", f.Leading, f.Node.Name)
		}
		words = append(words, first)
	}
	// Only families with no positional route type put the RD before the
	// operation. Other families keep it among the route's named fields.
	const rd = "rd"
	if f.Leading == "" {
		if value, ok := tree.Get(rd); ok {
			words = append(words, rd, value)
		}
	}
	for _, key := range tree.Values() {
		if key == f.Leading {
			continue
		}
		if f.Leading == "" && key == rd {
			continue
		}
		field := f.Node.DataChild(key)
		if field == nil {
			return nil, fmt.Errorf("unknown %s field %q", f.Node.Name, key)
		}
		if field.IsLeafList() {
			values := tree.GetSlice(key)
			if f.Brackets && len(values) > 1 {
				words = append(words, key, "[")
				words = append(words, values...)
				words = append(words, "]")
				continue
			}
			for _, v := range values {
				words = append(words, key, v)
			}
			continue
		}
		if v, ok := tree.Get(key); ok {
			words = append(words, key, v)
		}
	}
	return words, nil
}
