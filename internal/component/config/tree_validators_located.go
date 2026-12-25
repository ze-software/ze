// Design: docs/architecture/config/yang-config-design.md -- original-tree validation.
// Overview: tree_validators.go -- the registry and the validators of one block

package config

import (
	"fmt"
	"strings"
)

// TreeFailure is one refusal of a validator registered with
// RegisterLocatedTreeValidator.
type TreeFailure struct {
	// BlockPath is the block that is wrong, such as
	// "environment/ssh/server[main]". Any leading "/" is stripped. Empty means
	// that no single block is wrong, so a start is refused as a whole.
	BlockPath string
	// Err says what is wrong and how to correct it. It MUST NOT be nil.
	Err error
}

// RegisterLocatedTreeValidator registers an original-tree validator that sees
// the whole tree and answers every failure with the block it belongs to. Use it
// when the check of one entry needs another part of the config, which
// RegisterEntryTreeValidator does not hand over. Validation, commit and reload
// refuse the config on any failure, and report the first one;
// LoadConfigForStart leaves out each failing block separately, or keeps it when
// it is a closed block (RegisterClosedBlock).
//
// Callers MUST register during init. The callback MUST NOT modify the tree and
// MUST be safe for concurrent use.
func RegisterLocatedTreeValidator(name string, validate func(*Tree) []TreeFailure) error {
	if validate == nil {
		return fmt.Errorf("tree validator %q has no validation function", name)
	}
	return registerTreeCheck(name, func(tree *Tree) []treeValidatorFailure {
		found := validate(tree)
		if len(found) == 0 {
			return nil
		}
		failures := make([]treeValidatorFailure, 0, len(found))
		for _, failure := range found {
			failures = append(failures, treeValidatorFailure{
				name:      name,
				blockPath: strings.TrimLeft(failure.BlockPath, PathSep),
				err:       failure.Err,
			})
		}
		return failures
	})
}
