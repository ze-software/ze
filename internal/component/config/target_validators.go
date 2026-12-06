// Design: docs/architecture/config/yang-config-design.md -- validation in a deployment context.
// Related: tree_validators.go -- structural validation shared by start, commit and reload.

package config

import (
	"fmt"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/core/diagnostic"
)

type validationTarget uint8

const (
	validationTargetDetached validationTarget = iota
	validationTargetLocal
	validationTargetDaemon
)

// IsLocalStart permits a validator to inspect the local configuration target
// under the caller's authority. A daemon must use only its accepted evidence.
func (c ValidationContext) IsLocalStart() bool { return c.target == validationTargetLocal }

// IsDaemon reports whether the validation serves a running daemon's request.
func (c ValidationContext) IsDaemon() bool { return c.target == validationTargetDaemon }

type targetValidator struct {
	name     string
	validate func(*Tree, string, ValidationContext) []diagnostic.Diagnostic
}

var targetValidators struct {
	sync.RWMutex
	entries []targetValidator
}

// RegisterTargetValidator adds an owner check for deployment-dependent
// validation after syntax and structure. The owner MUST register in init and
// the validator MUST leave the tree and filesystem unchanged. It may read
// host files only when ValidationContext.IsLocalStart says so.
func RegisterTargetValidator(name string, validate func(*Tree, string, ValidationContext) []diagnostic.Diagnostic) error {
	if name == "" {
		return fmt.Errorf("target validator requires a name")
	}
	if validate == nil {
		return fmt.Errorf("target validator %q requires a function", name)
	}
	targetValidators.Lock()
	defer targetValidators.Unlock()
	for _, registered := range targetValidators.entries {
		if name == registered.name {
			return fmt.Errorf("target validator %q is already registered", name)
		}
	}
	targetValidators.entries = append(targetValidators.entries, targetValidator{name: name, validate: validate})
	return nil
}

// ValidateTarget runs deployment checks against the caller's chosen context.
// Path is a file or stdin only for the local start route. On every other route
// it is an untrusted label and MUST NOT be opened or used to resolve a store.
func ValidateTarget(tree *Tree, path string, ctx ValidationContext) []diagnostic.Diagnostic {
	targetValidators.RLock()
	entries := slices.Clone(targetValidators.entries)
	targetValidators.RUnlock()
	findings := make([]diagnostic.Diagnostic, 0, len(entries))
	for _, entry := range entries {
		findings = append(findings, entry.validate(tree, path, ctx)...)
	}
	return findings
}
