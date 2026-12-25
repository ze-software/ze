// Design: docs/architecture/config/yang-config-design.md — original-tree validation.

package config

import (
	"fmt"
	"slices"
	"strings"
	"sync"
)

var treeValidators struct {
	sync.RWMutex
	functions []treeValidator
}

type treeValidator struct {
	name     string
	validate func(*Tree) []treeValidatorFailure
}

type treeValidatorFailure struct {
	name      string
	blockPath string
	err       error
}

// RegisterTreeValidator registers a component's original-tree validation boundary.
// Callers MUST register during init. A validator MUST NOT modify the tree and MUST
// be safe for concurrent use; it runs after inactive subtrees are pruned and before
// inheritance or defaults can conceal an invalid explicitly configured layer.
func RegisterTreeValidator(name string, validate func(*Tree) error) error {
	return registerTreeValidator(name, "", validate)
}

// RegisterScopedTreeValidator registers an original-tree validator owned by a
// specific service config block path (e.g. "environment/looking-glass/next-hop-range"
// or "l2tp"). Any leading "/" on blockPath is stripped. Strict callers
// (LoadConfig, ReadConfig, validate, commit, reload) refuse on failure;
// LoadConfigForStart drops blockPath from the in-memory tree instead, or keeps it
// there when it is a closed block (RegisterClosedBlock).
// Callers MUST register during init. Safe for concurrent use.
func RegisterScopedTreeValidator(name, blockPath string, validate func(*Tree) error) error {
	normalized := strings.TrimLeft(blockPath, PathSep)
	if normalized == "" {
		return fmt.Errorf("scoped tree validator %q requires a non-empty block path", name)
	}
	return registerTreeValidator(name, normalized, validate)
}

func registerTreeValidator(name, blockPath string, validate func(*Tree) error) error {
	if validate == nil {
		return fmt.Errorf("tree validator %q has no validation function", name)
	}
	return registerTreeCheck(name, func(tree *Tree) []treeValidatorFailure {
		if err := validate(tree); err != nil {
			return []treeValidatorFailure{{name: name, blockPath: blockPath, err: err}}
		}
		return nil
	})
}

// RegisterEntryTreeValidator checks each entry beneath a list path ending
// in "[*]". Callers MUST register during init. The callback receives the
// entry and its key, MUST be safe for concurrent use and MUST NOT edit it.
// Startup can exclude each failed entry separately, including an empty one, and
// keeps a failed entry of a closed block (RegisterClosedBlock).
func RegisterEntryTreeValidator(name, blockPath string, validate func(*Tree, string) error) error {
	if validate == nil {
		return fmt.Errorf("tree validator %q has no validation function", name)
	}
	prefix, err := entryBlockPrefix(strings.TrimLeft(blockPath, PathSep), false)
	if err != nil {
		return err
	}
	return registerTreeCheck(name, func(tree *Tree) []treeValidatorFailure {
		parent, list := entryBlockList(tree, prefix)
		if parent == nil {
			return nil
		}
		var failures []treeValidatorFailure
		for _, entry := range parent.GetListOrdered(list) {
			if err := validate(entry.Value, parent.ListEntryKey(list, entry.Key)); err != nil {
				failures = append(failures, treeValidatorFailure{
					name:      name,
					blockPath: prefix + "[" + entry.Key + "]",
					err:       err,
				})
			}
		}
		return failures
	})
}

// RegisterEntryLeafTreeValidator checks one fixed leaf beneath each entry of a
// list path of the form "prefix[*]/<leaf>". Failures report at
// "prefix[key]/<leaf>" so LoadConfigForStart matches a closed leaf registered
// via RegisterClosedBlock("prefix[*]/<leaf>", ...). Callers MUST register
// during init. Safe for concurrent use.
func RegisterEntryLeafTreeValidator(name, blockPath string, validate func(*Tree, string) error) error {
	if validate == nil {
		return fmt.Errorf("tree validator %q has no validation function", name)
	}
	normalized := strings.TrimLeft(blockPath, PathSep)
	prefix, _, leaf, wildcard, err := parseClosedBlockPath(normalized)
	if err != nil {
		return err
	}
	if !wildcard {
		return fmt.Errorf("entry leaf tree validator %q requires a path of the form prefix[*]/<leaf>, got %q", name, blockPath)
	}
	if leaf == "" {
		return fmt.Errorf("entry leaf tree validator %q requires a leaf name in %q", name, blockPath)
	}
	return registerTreeCheck(name, func(tree *Tree) []treeValidatorFailure {
		parent, list := entryBlockList(tree, prefix)
		if parent == nil {
			return nil
		}
		var failures []treeValidatorFailure
		for _, entry := range parent.GetListOrdered(list) {
			if err := validate(entry.Value, parent.ListEntryKey(list, entry.Key)); err != nil {
				failures = append(failures, treeValidatorFailure{
					name:      name,
					blockPath: prefix + "[" + entry.Key + "]" + PathSep + leaf,
					err:       err,
				})
			}
		}
		return failures
	})
}

func registerTreeCheck(name string, validate func(*Tree) []treeValidatorFailure) error {
	if name == "" {
		return fmt.Errorf("tree validator registration requires a name")
	}
	treeValidators.Lock()
	defer treeValidators.Unlock()
	for _, registered := range treeValidators.functions {
		if registered.name == name {
			return fmt.Errorf("tree validator %q is already registered", name)
		}
	}
	treeValidators.functions = append(treeValidators.functions, treeValidator{
		name:     name,
		validate: validate,
	})
	return nil
}

// validateOriginalTree runs the registered validators before publishing a tree.
// Validators MUST NOT modify the tree or register another validator here.
func validateOriginalTree(tree *Tree) error {
	treeValidators.RLock()
	defer treeValidators.RUnlock()
	for _, registered := range treeValidators.functions {
		if failures := registered.validate(tree); len(failures) != 0 {
			return failures[0].err
		}
	}
	return nil
}

// validateOriginalTreeAll runs every registered original-tree validator and
// collects all failures together with each validator's owning block path (empty
// when unscoped). Validators MUST NOT modify the tree or register another
// validator here.
func validateOriginalTreeAll(tree *Tree) []treeValidatorFailure {
	treeValidators.RLock()
	defer treeValidators.RUnlock()
	var failures []treeValidatorFailure
	for _, registered := range treeValidators.functions {
		found := registered.validate(tree)
		if len(found) == 0 {
			continue
		}
		if failures == nil {
			failures = make([]treeValidatorFailure, 0, max(len(found), len(treeValidators.functions)))
		}
		failures = append(failures, found...)
	}
	return failures
}

// snapshotTreeValidators saves the current original-tree validator registry and
// returns a function that restores it, so unit tests never leak registrations.
func snapshotTreeValidators() func() {
	treeValidators.Lock()
	saved := slices.Clone(treeValidators.functions)
	treeValidators.Unlock()
	return func() {
		treeValidators.Lock()
		treeValidators.functions = saved
		treeValidators.Unlock()
	}
}
