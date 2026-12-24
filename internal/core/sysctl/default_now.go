// Design: docs/architecture/module-tiers.md -- core leaf registry of the call that sets a sysctl default now
// Related: guard.go -- the other registry between the sysctl component and one that does not import it

package sysctl

import (
	"errors"
	"sync"
)

// DefaultNow sets the default of one sysctl key for source, as the (sysctl, default) event
// does, and returns only when the kernel has the value in effect. That is value, or the
// operator's own when the operator set one. It MUST return an error in every other case, a key
// of a missing device included. It MUST be safe for concurrent use, and it MUST NOT call
// SetDefaultNow or the function that removes the registration.
type DefaultNow func(key, value, source string) error

// ErrDefaultNowNotRegistered is the answer when no sysctl component runs in this process. Then
// no setting of the operator applies here either, and nothing was written.
var ErrDefaultNowNotRegistered = errors.New("sysctl: no sysctl component runs in this process, so it wrote no value")

var (
	errDefaultNowNil       = errors.New("sysctl: the call that sets a default needs a function")
	errDefaultNowDuplicate = errors.New("sysctl: a sysctl component already registered the call that sets a default")
)

var (
	defaultNowMu sync.RWMutex
	defaultNow   DefaultNow
)

// RegisterDefaultNow installs the function behind SetDefaultNow. The sysctl component calls it
// when its store starts, and not from init(): a process that links the component and does not
// run it has no store. It returns the function that removes the registration, which the
// component MUST call when it stops, before it gives the values from before Ze back: the removal
// waits for a call under way, so no value is written after it. A second registration is refused,
// because two stores would each write the kernel. Safe for concurrent use.
func RegisterDefaultNow(set DefaultNow) (func(), error) {
	if set == nil {
		return nil, errDefaultNowNil
	}
	defaultNowMu.Lock()
	defer defaultNowMu.Unlock()
	if defaultNow != nil {
		return nil, errDefaultNowDuplicate
	}
	defaultNow = set
	return sync.OnceFunc(func() {
		defaultNowMu.Lock()
		defer defaultNowMu.Unlock()
		defaultNow = nil
	}), nil
}

// SetDefaultNow asks the sysctl component for a default and waits for the result, where the
// (sysctl, default) event tells its sender nothing. An error means that the kernel does not
// have the value in effect. ErrDefaultNowNotRegistered means that nobody was there to ask.
//
// source names who asks. The caller withdraws its defaults with the event
// (sysctl, clear-source-defaults), which clears every default of that source. Safe for
// concurrent use.
func SetDefaultNow(key, value, source string) error {
	defaultNowMu.RLock()
	defer defaultNowMu.RUnlock()
	if defaultNow == nil {
		return ErrDefaultNowNotRegistered
	}
	return defaultNow(key, value, source)
}
