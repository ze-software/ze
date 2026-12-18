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

// checkCommitLockoutTrees evaluates the management commit lockout guard against
// parsed previous and candidate configuration trees.
func checkCommitLockoutTrees(origin sourceaccess.CommitOrigin, previous, candidate *Tree) error {
	if origin.LocalVerified {
		return nil
	}
	if origin.Confirmed {
		return nil
	}
	var prevMap, candMap map[string]any
	if previous != nil {
		prevMap = previous.ToMap()
	}
	if candidate != nil {
		candMap = candidate.ToMap()
	}
	return sourceaccess.CheckCommitLockout(origin, prevMap, candMap)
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
		if err == nil && schemaHasLockoutRoots(loaded) {
			schema = loaded
		} else if schema == nil {
			if err != nil {
				return opererr.Wrap(err,
					"cannot verify management source access before commit",
					"the YANG schema could not be loaded to inspect management access lists",
					"run ze doctor to inspect schema load errors",
				)
			}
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
	return checkCommitLockoutTrees(origin, prevTree, candTree)
}

// schemaHasLockoutRoots reports whether schema defines both the environment
// and policy roots needed to inspect management source access lists.
func schemaHasLockoutRoots(schema *Schema) bool {
	if schema == nil {
		return false
	}
	if schema.root == nil {
		return false
	}
	return schema.root.Has("environment") && schema.root.Has("policy")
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
