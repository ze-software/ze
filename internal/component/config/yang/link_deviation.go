// Design: docs/architecture/config/yang-config-design.md -- modules compiled at build time.
// Related: link.go -- deviations follow all grafts.

package yang

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

type pendingDeviation struct {
	module string
	record *model.Deviation
}

func (s *Resolved) applyDeviations() error {
	var pending []pendingDeviation
	for _, name := range s.names {
		deviations := s.modules[name].Deviations
		for index := range deviations {
			pending = append(pending, pendingDeviation{module: name, record: &deviations[index]})
		}
	}
	// The text loader processes module declarations before submodules. Source
	// keys make the order between modules within each group reproducible.
	slices.SortStableFunc(pending, func(a, b pendingDeviation) int {
		aSource, bSource := a.record.Order, b.record.Order
		if order := cmp.Compare(deviationSourceRank(aSource), deviationSourceRank(bSource)); order != 0 {
			return order
		}
		return aSource.Compare(bSource)
	})
	for _, deviation := range pending {
		if err := s.applyDeviation(deviation); err != nil {
			return err
		}
	}
	return nil
}

func deviationSourceRank(order model.OrderKey) int {
	if order.Source == order.Module {
		return 0
	}
	return 1
}

func (s *Resolved) applyDeviation(deviation pendingDeviation) error {
	target := deviation.record.Target
	if !validGraftTarget(target) {
		return deviation.conflict(deviation.record.Origin.Location, errors.New("empty or unqualified target"))
	}
	module := s.modules[target[0].Module]
	if module != nil {
		updated := *module
		for _, roots := range [...]*[]*model.Node{&updated.Nodes, &updated.RPCs, &updated.Notifications} {
			nodes, found, err := deviation.applyToNodes(*roots, target, model.True)
			if err != nil {
				return err
			}
			if found {
				*roots = nodes
				s.modules[updated.Name] = &updated
				return nil
			}
		}
	}
	return deviation.conflict(deviation.record.Origin.Location, errors.New("target does not exist"))
}

// applyToNodes copies only the path to the target. Recursion advances by one
// step of the checked deviation target for each call.
func (d pendingDeviation) applyToNodes(nodes []*model.Node, path []model.QualifiedName, inherited model.TriState) ([]*model.Node, bool, error) {
	index := compiledNodeIndex(nodes, path[0])
	if index < 0 {
		return nil, false, nil
	}
	old := nodes[index]
	if len(path) == 1 {
		node, deleted, err := d.applyToNode(old, inherited)
		if err != nil {
			return nil, true, err
		}
		updated := slices.Clone(nodes)
		if deleted {
			return slices.Delete(updated, index, index+1), true, nil
		}
		updated[index] = node
		return updated, true, nil
	}
	children := childrenForTarget(old, path[1])
	children, found, err := d.applyToNodes(children, path[1:], old.EffectiveConfig)
	if err != nil {
		return nil, found, err
	}
	if !found {
		return nil, false, nil
	}
	parent := *old
	parent.Children = children
	updated := slices.Clone(nodes)
	updated[index] = &parent
	return updated, true, nil
}

func (d pendingDeviation) applyToNode(node *model.Node, inherited model.TriState) (*model.Node, bool, error) {
	updated := *node
	for i := range d.record.Operations {
		operation := &d.record.Operations[i]
		var err error
		switch operation.Kind {
		case model.DeviationAdd:
			if err = checkDeviationAdd(&updated, operation); err == nil {
				err = addDeviationProperties(&updated, operation)
			}
		case model.DeviationReplace:
			err = addDeviationProperties(&updated, operation)
		case model.DeviationDelete:
			err = deleteDeviationProperties(&updated, operation)
		case model.DeviationNotSupported:
			return nil, true, nil
		case model.DeviationUnspecified:
			err = errors.New("deviation operation has no kind")
		default:
			err = fmt.Errorf("unknown deviation operation kind %d", operation.Kind)
		}
		if err != nil {
			return nil, false, d.conflict(operation.Origin.Location, err)
		}
	}
	if updated.Config == node.Config {
		return &updated, false, nil
	}
	return refreshCompiledConfig(&updated, inherited), false, nil
}

func (d pendingDeviation) conflict(location model.Location, cause error) *LinkConflict {
	return &LinkConflict{
		Kind: LinkInvalidDeviation, Module: d.module, Location: location,
		Target: slices.Clone(d.record.Target), Cause: cause,
	}
}

func checkDeviationAdd(node *model.Node, op *model.DeviationOperation) error {
	if op.Declared&model.PropertyType != 0 {
		return errors.New("type is not permitted in deviate add; use deviate replace on a leaf or leaf-list with an existing type")
	}
	overlap := node.Declared & op.Declared
	if node.Kind == model.NodeLeafList {
		overlap &^= model.PropertyDefault
	}
	for _, property := range [...]struct {
		flag model.PropertySet
		name string
	}{
		{model.PropertyConfig, "config"},
		{model.PropertyDefault, "default"},
		{model.PropertyMandatory, "mandatory"},
		{model.PropertyMinElements, "min-elements"},
		{model.PropertyMaxElements, "max-elements"},
		{model.PropertyUnits, "units"},
	} {
		if overlap&property.flag != 0 {
			return fmt.Errorf("cannot deviate add %s: target already has that property; use deviate replace instead", property.name)
		}
	}
	return nil
}

func addDeviationProperties(node *model.Node, op *model.DeviationOperation) error {
	if op.Declared&model.PropertyConfig != 0 {
		node.Config = op.Config
	}
	if op.Declared&model.PropertyDefault != 0 {
		if op.Kind == model.DeviationAdd && node.Kind == model.NodeLeafList {
			node.Defaults = append(slices.Clone(node.Defaults), op.Defaults...)
		} else {
			node.Defaults = slices.Clone(op.Defaults)
		}
	}
	if op.Declared&model.PropertyMandatory != 0 {
		node.Mandatory = op.Mandatory
	}
	if op.Declared&model.PropertyUnits != 0 {
		node.Units = op.Units
	}
	if op.Declared&model.PropertyType != 0 {
		node.Type = op.Type
	}
	if len(op.Must) != 0 {
		node.Must = append(slices.Clone(node.Must), op.Must...)
	}
	if err := deviateListBounds(node, op); err != nil {
		return err
	}
	// The text loader retains unique separately from the applied operands.
	node.Declared |= op.Declared &^ model.PropertyUnique
	return nil
}

func deleteDeviationProperties(node *model.Node, op *model.DeviationOperation) error {
	if op.Declared&model.PropertyConfig != 0 {
		node.Config = model.Unspecified
	}
	if op.Declared&model.PropertyDefault != 0 {
		if node.Kind == model.NodeLeafList {
			return errors.New("deviate delete on default statements unsupported for leaf-lists, please use replace instead")
		}
		if len(node.Defaults) == 0 {
			return errors.New("tried to deviate delete a default statement that doesn't exist")
		}
		if !slices.Equal(node.Defaults[:1], op.Defaults) {
			return errors.New("tried to deviate delete a default statement with a non-matching keyword")
		}
		node.Defaults = nil
	}
	if op.Declared&model.PropertyMandatory != 0 {
		node.Mandatory = model.Unspecified
	}
	if err := deviateListBounds(node, op); err != nil {
		return err
	}
	if len(op.Must) != 0 {
		must := slices.Clone(node.Must)
		for _, value := range op.Must {
			index := slices.Index(must, value)
			if index < 0 {
				return fmt.Errorf("must statement %q marked for deletion but was not found", value)
			}
			must[index] = must[len(must)-1]
			must = must[:len(must)-1]
		}
		node.Must = must
		if len(must) == 0 {
			node.Declared &^= model.PropertyMust
		}
	}
	// Match the properties cleared by the text loader's delete operation.
	node.Declared &^= op.Declared & (model.PropertyConfig | model.PropertyDefault | model.PropertyMandatory |
		model.PropertyMinElements | model.PropertyMaxElements)
	return nil
}

func deviateListBounds(node *model.Node, op *model.DeviationOperation) error {
	minimum := op.Declared&model.PropertyMinElements != 0
	maximum := op.Declared&model.PropertyMaxElements != 0
	if !minimum && !maximum {
		return nil
	}
	if node.List == nil {
		return errors.New("tried to deviate min-elements or max-elements on a non-list type")
	}
	list := *node.List
	if minimum {
		min := op.MinElements
		if op.Kind == model.DeviationDelete {
			if list.MinElements != min {
				return fmt.Errorf("min-element value %d differs from deviation's min-element value %d", list.MinElements, min)
			}
			min = 0
		}
		list.MinElements = min
	}
	if maximum {
		max := op.MaxElements
		if op.Kind == model.DeviationDelete {
			if list.MaxElements != max {
				return fmt.Errorf("max-element value %d differs from deviation's max-element value %d", list.MaxElements, max)
			}
			max = math.MaxUint64
		}
		list.MaxElements = max
	}
	node.List = &list
	return nil
}

// refreshCompiledConfig recomputes inherited config for a changed subtree.
// Only the nodes whose effective flag or children change need a copy.
func refreshCompiledConfig(node *model.Node, inherited model.TriState) *model.Node {
	effective := inherited
	switch {
	case node.Kind == model.NodeOutput:
		effective = model.False
	case node.Config != model.Unspecified:
		effective = node.Config
	case node.Kind == model.NodeCase && len(node.Children) != 0:
		member := node.Children[0]
		if member.Name == node.Name && member.Origin == node.Origin && member.Config != model.Unspecified {
			effective = member.Config
		}
	}
	var children []*model.Node
	for index, child := range node.Children {
		updated := refreshCompiledConfig(child, effective)
		if updated == child {
			continue
		}
		if children == nil {
			children = slices.Clone(node.Children)
		}
		children[index] = updated
	}
	if effective == node.EffectiveConfig && children == nil {
		return node
	}
	candidate := *node
	candidate.EffectiveConfig = effective
	if children != nil {
		candidate.Children = children
	}
	return &candidate
}
