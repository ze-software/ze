// Design: docs/architecture/config/yang-config-design.md -- Management commit lockout guard
// Related: ../../core/sourceaccess/commit_guard.go -- Surface policy evaluation

package config

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// ErrLockoutConfigParse reports that candidate or running configuration text
// could not be parsed for the management commit lockout guard.
var ErrLockoutConfigParse = errors.New("lockout check: configuration could not be parsed")

// ErrLockoutRunningConfigParse is the ErrLockoutConfigParse whose unreadable
// text is the running configuration rather than the candidate, so a caller can
// tell the operator which of the two to correct.
var ErrLockoutRunningConfigParse = fmt.Errorf("running configuration: %w", ErrLockoutConfigParse)

// LockoutMapProvider exposes the previous and candidate configuration maps
// directly for an editor that already holds its parsed trees.
type LockoutMapProvider interface {
	LockoutConfigMaps() (previous, candidate map[string]any, err error)
}

// LockoutMap lowers tree for sourceaccess.CheckCommitLockout. It is Tree.ToMap, but each
// block that a registered commit check reads is without its inactive parts and in
// Tree.ToPluginMap form, as the owner of the block receives it. ToMap does not say which
// parts are inactive, so with it a check would take a block that this commit activates for
// one that was active before. The blocks the source lists are read from stay as ToMap gives
// them. It does not change tree. Every caller of CheckCommitLockout that holds a tree MUST
// use it.
func LockoutMap(tree *Tree, schema *Schema) map[string]any {
	lowered := tree.ToMap()
	if tree == nil {
		return lowered
	}
	roots := sourceaccess.CommitCheckRoots()
	if len(roots) == 0 {
		return lowered
	}
	active := activeBlocks(tree, schema, roots)
	for _, root := range roots {
		if block, present := active[root]; present {
			lowered[root] = block
		} else {
			delete(lowered, root)
		}
	}
	return lowered
}

// activeBlocks lowers the top-level containers roots of tree, without their inactive parts,
// in Tree.ToPluginMap form. It reads no other block, because every remote commit runs it on
// two whole configs.
func activeBlocks(tree *Tree, schema *Schema, roots []string) map[string]any {
	read := NewTree()
	for _, root := range roots {
		if block := tree.GetContainer(root); block != nil {
			read.SetContainer(root, block.Clone())
		}
	}
	PruneInactive(read, schema)
	return read.ToPluginMap()
}

// checkCommitLockoutTrees evaluates the management commit lockout guard against
// parsed previous and candidate configuration trees.
func checkCommitLockoutTrees(origin sourceaccess.CommitOrigin, schema *Schema, previous, candidate *Tree) error {
	if origin.LocalVerified {
		return nil
	}
	if origin.Confirmed {
		return nil
	}
	return sourceaccess.CheckCommitLockout(origin, LockoutMap(previous, schema), LockoutMap(candidate, schema))
}

// CheckCommitLockoutContent parses previousContent and candidateContent with
// schema (or the cached YANG schema when schema is nil) and runs the shared
// management commit lockout guard. Unparseable candidate content fails closed.
func CheckCommitLockoutContent(origin sourceaccess.CommitOrigin, schema *Schema, previousContent, candidateContent string) error {
	if origin.LocalVerified {
		return nil
	}
	if origin.Confirmed {
		return nil
	}
	if !schemaHasLockoutRoots(schema) {
		loaded, err := YANGSchema()
		switch {
		case err != nil:
			// The parser skips a block that the caller's schema lacks, and a registered
			// check would then permit what it never saw.
			if !schemaHasRoots(schema, sourceaccess.CommitCheckRoots()) {
				return opererr.Wrap(err,
					"cannot verify management source access before commit",
					"the YANG schema could not be loaded to inspect management access lists",
					"run ze doctor to inspect schema load errors",
				)
			}
		case schema == nil:
			schema = loaded
		case schemaHasRoots(loaded, sourceListRoots()):
			schema = loaded
		}
	}
	candTree, err := parseLockoutConfig(candidateContent, schema)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrLockoutConfigParse, err)
	}
	prevTree, prevErr := parseLockoutConfig(previousContent, schema)
	if prevErr != nil {
		if !origin.RemoteAddr.IsValid() {
			return fmt.Errorf("%w: %w", ErrLockoutRunningConfigParse, prevErr)
		}
		prevTree = nil
	}
	return checkCommitLockoutTrees(origin, schema, prevTree, candTree)
}

// schemaHasLockoutRoots reports whether schema defines every block the guard
// reads: environment and policy for the management source access lists, and the
// blocks of the registered commit checks.
func schemaHasLockoutRoots(schema *Schema) bool {
	return schemaHasRoots(schema, append(sourceListRoots(), sourceaccess.CommitCheckRoots()...))
}

// sourceListRoots returns the blocks that hold the management source access lists.
func sourceListRoots() []string { return []string{"environment", "policy"} }

// schemaHasRoots reports whether schema defines each of the top-level blocks. A
// nil schema defines none, so it answers false even for no block.
func schemaHasRoots(schema *Schema, roots []string) bool {
	if schema == nil {
		return false
	}
	if schema.root == nil {
		return false
	}
	for _, root := range roots {
		if !schema.root.Has(root) {
			return false
		}
	}
	return true
}

// parseLockoutConfig parses config text for lockout inspection, skipping roots
// outside the linked schema so builds or tests without unrelated subsystems
// still parse environment and policy strictly.
func parseLockoutConfig(content string, schema *Schema) (*Tree, error) {
	if strings.TrimSpace(content) == "" {
		return NewTree(), nil
	}
	switch DetectFormat(content) {
	case FormatSetMeta:
		p := NewSetParser(schema)
		p.SkipUnknownRoots()
		tree, _, err := p.ParseWithMeta(content)
		return tree, err
	case FormatSet:
		p := NewSetParser(schema)
		p.SkipUnknownRoots()
		return p.Parse(content)
	case FormatHierarchical:
		p := NewParser(schema)
		p.SkipUnknownRoots()
		return p.Parse(content)
	default:
		panic("BUG: config: unknown configuration format in lockout check")
	}
}
