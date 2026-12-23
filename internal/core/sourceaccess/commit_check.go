// Design: docs/architecture/config/yang-config-design.md -- Management commit lockout guard
// Related: commit_guard.go -- CheckCommitLockout, which runs these checks after the source lists

package sourceaccess

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// CommitCheck is one more judgement of the commit lockout guard. A component that can cut
// a management session in another way than by a source list registers one, so this package
// names no component.
type CommitCheck struct {
	// Name identifies the check. Two checks cannot have one name.
	Name string
	// Roots lists the top-level config blocks that Judge reads. A caller of
	// CheckCommitLockout gives these blocks without their inactive parts.
	Roots []string
	// Judge refuses a commit that would cut the session of origin, or that it cannot judge.
	// It is not called for a confirmed commit or a local console. origin.RemoteAddr can be
	// invalid, and previous is nil when nobody could read the running config. Judge MUST NOT
	// change the maps and MUST be safe for concurrent use.
	Judge func(origin CommitOrigin, previous, candidate map[string]any) error
}

// ErrInvalidCommitCheck is returned for a CommitCheck that is incomplete or has the name of
// a registered one.
var ErrInvalidCommitCheck = errors.New("sourceaccess: invalid commit check")

var commitChecks struct {
	sync.RWMutex
	registered []CommitCheck
}

// RegisterCommitCheck adds check to the commit lockout guard. A component MUST call it
// during init. Safe for concurrent use.
func RegisterCommitCheck(check CommitCheck) error {
	if check.Name == "" {
		return fmt.Errorf("%w: it has no name", ErrInvalidCommitCheck)
	}
	if check.Judge == nil {
		return fmt.Errorf("%w: %s has no Judge", ErrInvalidCommitCheck, check.Name)
	}
	if len(check.Roots) == 0 {
		return fmt.Errorf("%w: %s names no config block", ErrInvalidCommitCheck, check.Name)
	}
	if slices.Contains(check.Roots, "") {
		return fmt.Errorf("%w: %s names an empty config block", ErrInvalidCommitCheck, check.Name)
	}

	commitChecks.Lock()
	defer commitChecks.Unlock()
	for i := range commitChecks.registered {
		if commitChecks.registered[i].Name == check.Name {
			return fmt.Errorf("%w: %s is registered twice", ErrInvalidCommitCheck, check.Name)
		}
	}
	check.Roots = slices.Clone(check.Roots)
	commitChecks.registered = append(commitChecks.registered, check)
	slices.SortFunc(commitChecks.registered, func(a, b CommitCheck) int { return strings.Compare(a.Name, b.Name) })
	return nil
}

// CommitCheckRoots returns the top-level config blocks that the registered checks read,
// sorted. The caller owns the result. Safe for concurrent use.
func CommitCheckRoots() []string {
	commitChecks.RLock()
	defer commitChecks.RUnlock()
	var roots []string
	for i := range commitChecks.registered {
		roots = append(roots, commitChecks.registered[i].Roots...)
	}
	slices.Sort(roots)
	return slices.Compact(roots)
}

// ReplaceCommitChecksForTest makes checks the only registered ones and returns the function
// that puts the earlier ones back. Only a test calls it.
func ReplaceCommitChecksForTest(checks ...CommitCheck) (restore func()) {
	commitChecks.Lock()
	defer commitChecks.Unlock()
	saved := commitChecks.registered
	commitChecks.registered = slices.Clone(checks)
	return func() {
		commitChecks.Lock()
		defer commitChecks.Unlock()
		commitChecks.registered = saved
	}
}

// runCommitChecks answers the refusal of the first registered check that refuses. It holds
// no lock while a check runs, because a check can ask the kernel.
func runCommitChecks(origin CommitOrigin, previous, candidate map[string]any) error {
	commitChecks.RLock()
	checks := slices.Clone(commitChecks.registered)
	commitChecks.RUnlock()
	for i := range checks {
		if err := checks[i].Judge(origin, previous, candidate); err != nil {
			return err
		}
	}
	return nil
}
