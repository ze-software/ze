// Design: docs/architecture/module-tiers.md -- core leaf sysctl known-keys registry
// Detail: known_linux.go -- Linux sysctl key registrations
//
// Package sysctl provides a registry of known kernel tunables. Plugins
// register keys at init time with metadata (type, range, description,
// platform). The sysctl plugin uses this registry for validation, tab
// completion, and describe output. Unknown keys bypass validation.
//
// Follows the internal/core/family/ pattern: leaf package with types +
// MustRegister, no plugin dependencies. Imported by plugin init() functions.
package sysctl

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
)

// ValueType describes the type of a sysctl value for validation.
type ValueType int

const (
	// TypeBool accepts "0" or "1".
	TypeBool ValueType = iota
	// TypeInt accepts any 32-bit integer that ParseInteger reads.
	TypeInt
	// TypeIntRange accepts integers in [Min, Max] that ParseInteger reads.
	TypeIntRange
)

// Platform restricts a key to specific operating systems.
type Platform int

const (
	// PlatformAll means the key is available on all platforms.
	PlatformAll Platform = iota
	// PlatformLinux means the key is Linux-only.
	PlatformLinux
	// PlatformDarwin means the key is Darwin-only.
	PlatformDarwin
)

// KeyDef describes a known sysctl key.
type KeyDef struct {
	Name        string    // Kernel-native name (e.g., "net.ipv4.conf.all.forwarding")
	Type        ValueType // Value type for validation
	Min         int       // Minimum value (TypeIntRange only)
	Max         int       // Maximum value (TypeIntRange only)
	Description string    // Human-readable description
	Platform    Platform  // Platform availability
	Template    bool      // True if Name contains <iface> placeholder

	// Propagates names the per-interface templates into which the kernel copies
	// the value of a write to this key. Linux copies a write of
	// net.ipv6.conf.all.forwarding into every device's forwarding, so after such
	// a write the sysctl store re-applies each instance it manages; the kernel's
	// copy stands on every other one. Empty for a key whose write is copied nowhere.
	Propagates []string

	// AlsoWrites names the other keys, or per-interface templates, that a write
	// of this key can change to a value that is not the written one. The store
	// re-applies those it manages, as for Propagates.
	AlsoWrites []string

	// Inverts names the keys that a write of this key sets to the opposite: 1 for a
	// 0, and 0 for any other value. The store re-applies those it manages, as for
	// Propagates.
	Inverts []string

	// ZeroClears names an `all` key. A write of 0 to this key sets every device's
	// value of that one to 0 and leaves its own value, so the store writes the
	// device keys again after such a write. Empty for a key that does this to no other.
	ZeroClears string

	// SameAs names the key, or for a template the template, whose kernel value this
	// one is another name of. State about the value is kept under that name
	// (Canonical), and that definition alone declares what a write does. Empty for a
	// value with one name, and for the name that the others point at.
	SameAs string

	// OtherUnit says that this key counts in another unit than SameAs, so equal
	// numbers under the two names are different values.
	OtherUnit bool

	// Constraint refuses a value the Type admits but Ze cannot run with: the
	// key's own registration declares it, so no caller names the key. It runs
	// after the type and range check, on every path Validate guards (config
	// verify and apply, a transient `set sysctl`, a plugin default), and returns
	// nil to accept the value or an operator error naming the problem, why and
	// the fix. Nil for a key whose type is its whole rule. MUST be safe for
	// concurrent use and MUST NOT write a sysctl.
	Constraint func(value string) error
}

var (
	mu       sync.RWMutex
	registry = map[string]KeyDef{}
)

// MustRegister registers a known sysctl key. Panics on duplicate registration.
// Called from plugin init() functions where a duplicate indicates a programming bug.
func MustRegister(k KeyDef) {
	mu.Lock()
	defer mu.Unlock()

	if _, exists := registry[k.Name]; exists {
		panic("BUG: sysctl: duplicate registration for " + strconv.Quote(k.Name))
	}
	registry[k.Name] = k
}

// Lookup returns the key definition for a known key, or false if not known.
func Lookup(name string) (KeyDef, bool) {
	mu.RLock()
	defer mu.RUnlock()

	k, ok := registry[name]
	return k, ok
}

// MatchTemplate checks if a concrete key (e.g., "net.ipv4.conf.eth0.forwarding")
// matches any registered template key (e.g., "net.ipv4.conf.<iface>.forwarding").
// Returns the template KeyDef and true if matched, or zero value and false.
// Note: if templates overlap (e.g., sharing a prefix), the first match wins.
// Current registrations avoid overlap; callers should not depend on match order.
func MatchTemplate(concreteKey string) (KeyDef, bool) {
	mu.RLock()
	defer mu.RUnlock()

	for key := range registry {
		if !registry[key].Template {
			continue
		}
		if matchesTemplate(registry[key].Name, concreteKey) {
			return registry[key], true
		}
	}
	return KeyDef{}, false
}

// Definition returns the definition of key, by its name or as an instance of a template.
func Definition(key string) (KeyDef, bool) {
	if k, known := Lookup(key); known {
		return k, true
	}
	return MatchTemplate(key)
}

// Canonical returns the one name for the kernel value of key: that of KeyDef.SameAs, with the
// interface of key in it, or key itself when the value has no other name.
func Canonical(key string) string {
	k, known := Definition(key)
	if !known {
		return key
	}
	if k.SameAs == "" {
		return key
	}
	if !k.Template {
		return k.SameAs
	}
	prefix, suffix, _ := strings.Cut(k.Name, "<iface>")
	device := strings.TrimSuffix(strings.TrimPrefix(key, prefix), suffix)
	return strings.Replace(k.SameAs, "<iface>", device, 1)
}

// matchesTemplate checks if a concrete key matches a template pattern.
// The template has exactly one <iface> placeholder segment.
func matchesTemplate(template, concrete string) bool {
	prefix, suffix, ok := strings.Cut(template, "<iface>")
	if !ok {
		return false
	}
	if !strings.HasPrefix(concrete, prefix) {
		return false
	}
	if !strings.HasSuffix(concrete, suffix) {
		return false
	}
	// The middle part (interface name) must be non-empty.
	middle := concrete[len(prefix) : len(concrete)-len(suffix)]
	return middle != ""
}

// All returns a copy of all registered known keys.
func All() []KeyDef {
	mu.RLock()
	defer mu.RUnlock()

	result := make([]KeyDef, 0, len(registry))
	for key := range registry {
		result = append(result, registry[key])
	}
	return result
}

// Validate checks a value against the known key's type constraints.
// Returns nil for unknown keys (they bypass validation).
// Returns an error if the value does not match the key's type or range, or if
// the key's Constraint refuses it.
func Validate(key, value string) error {
	if k, known := Definition(key); known {
		if err := validateValue(k, key, value); err != nil {
			return err
		}
		if k.Constraint != nil {
			return k.Constraint(value)
		}
	}
	return nil // The kernel judges the value of an unknown key.
}

// validateValue checks value against the type of k. key is the name to show: k can be a template.
func validateValue(k KeyDef, key, value string) error {
	switch k.Type {
	case TypeBool:
		if value != "0" && value != "1" {
			return fmt.Errorf("sysctl %s: value %q is not a valid bool (must be 0 or 1)", key, value)
		}
	case TypeInt:
		return validateInteger(key, value, math.MinInt32, math.MaxInt32)
	case TypeIntRange:
		return validateInteger(key, value, int64(k.Min), int64(k.Max))
	default:
		panic("BUG: sysctl: invalid registered value type")
	}
	return nil
}

func validateInteger(name, value string, low, high int64) error {
	v, err := ParseInteger(value)
	if err != nil {
		return fmt.Errorf("sysctl %s: value %q is not a valid integer: %w", name, value, err)
	}
	inRange := v >= low && v <= high
	if !inRange {
		return fmt.Errorf("sysctl %s: value %d not in range [%d, %d]", name, v, low, high)
	}
	return nil
}

// ParseInteger reads text as Linux reads a number written under /proc/sys: hexadecimal
// after 0x, octal after 0, else decimal, with spaces around it (kernel/sysctl.c
// proc_get_long, strtoul_lenient). It refuses the 0b1, 0o1, 1_0 and +1 of Go, as Linux does.
func ParseInteger(text string) (int64, error) {
	digits, negative := strings.CutPrefix(strings.TrimSpace(text), "-")
	base := 10
	if strings.HasPrefix(digits, "0") && len(digits) > 1 {
		base = 8
		if digits[1] == 'x' || digits[1] == 'X' {
			digits, base = digits[2:], 16
		}
	}
	value, err := strconv.ParseUint(digits, base, 63)
	if err != nil {
		return 0, err
	}
	number := int64(value) //nolint:gosec // ParseUint refuses what 63 bits do not hold
	if negative {
		return -number, nil
	}
	return number, nil
}

// ResetRegistry clears all registrations and answers what puts them back. Only for use in tests:
// a test that leaves the registry empty takes the known keys from each test after it.
func ResetRegistry() (restore func()) {
	mu.Lock()
	defer mu.Unlock()
	held := registry
	registry = map[string]KeyDef{}
	return func() {
		mu.Lock()
		defer mu.Unlock()
		registry = held
	}
}
