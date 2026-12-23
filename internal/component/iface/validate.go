// Design: docs/features/interfaces.md -- Interface-name validation
// Related: validate_linux.go -- VLAN/MTU range helpers (Linux-only)

package iface

import (
	"fmt"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/naming"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Interface name length limits (Linux kernel IFNAMSIZ = 16, including
// NUL). Applied on every platform so `ze config validate` rejects
// oversized names uniformly regardless of where ze was built.
const (
	minIfaceNameLen = 1
	maxIfaceNameLen = 15
)

// reservedIfaceNames holds CLI keywords that MUST NOT be used as
// interface names -- every direct child of the `show interface` or
// `clear interface` containers in the YANG command tree. Allowing an
// operator to call an interface `counters` (or `scan`, `rate`, etc.)
// would let an interface name read as a command word of those trees.
// A word that leaves both trees, as `brief` and `errors` did when they
// became the `| summary` and `| errors` pipes, leaves this set with it:
// `show interface` takes no positional name, so it cannot collide.
//
// Populated once from the YANG command tree (see loadReservedIfaceNames)
// so the list stays in sync with whatever is in ze-cli-show-cmd.yang
// and ze-cli-clear-cmd.yang -- no separate hand-maintained copy to
// drift (rules/derive-not-hardcode.md). The YANG grammar itself does
// not enforce this (YANG patterns are POSIX regex with awkward
// exclusion syntax); rejection instead happens at every call site
// that validates a name (config parser, backend ops) so the reserved
// name fails at verify time with a clear message.
var (
	reservedIfaceNames     = map[string]string{}
	reservedIfaceNamesOnce sync.Once
	// reservedIfaceNamesErr is the YANG loader failure, cached with the map:
	// without the command tree the reserved set is unknown, and an empty map
	// would accept every reserved name.
	reservedIfaceNamesErr error
)

// loadReservedIfaceNames walks the merged YANG command tree and
// collects every direct child of `show interface` and `clear interface`.
// Called lazily on first ValidateIfaceName invocation so the YANG
// modules have time to register via init(). In a test binary where no
// -cmd schema is imported the map stays empty and the reserved check
// becomes a no-op -- tests that want to exercise the check
// blank-import the relevant schema packages.
func loadReservedIfaceNames() {
	schema, err := yang.DefaultLoader()
	if err != nil {
		reservedIfaceNamesErr = fmt.Errorf("iface: reserved CLI keywords unavailable: YANG schema: %w", err)
		return
	}
	tree := yang.BuildCommandTree(schema)
	if tree == nil {
		return
	}
	// enumeration: exempt (these two are the command roots this validator walks for reserved interface names, a policy list)
	for _, root := range []string{"show", "clear"} {
		rootNode := tree.Children[root]
		if rootNode == nil {
			continue
		}
		ifaceNode := rootNode.Children["interface"]
		if ifaceNode == nil {
			continue
		}
		for name := range ifaceNode.Children {
			if _, seen := reservedIfaceNames[name]; !seen {
				reservedIfaceNames[name] = root + " interface " + name
			}
		}
	}
}

// validateUnitName checks that a unit name follows the shared node-name
// pattern (lowercase alphanumeric and hyphens, 1-64 chars).
func validateUnitName(name string) error {
	return naming.ValidateNodeName("unit", name, 64)
}

// reservedIfaceNamesKeeper names the reserved set in the refusal of a publish
// that comes too late (yang.PublishExternalModules).
const reservedIfaceNamesKeeper = "the reserved interface names"

// ifaceNameLengthError is the ValidateIfaceName refusal of a name whose length
// no device name can have. It is a type so LongListenDevice can tell a name no
// device can have from a backend that could not read its devices.
type ifaceNameLengthError struct {
	name string
}

func (e *ifaceNameLengthError) Error() string {
	var tb textbuf.Buffer
	return tb.Str("iface: name ").Quoted(e.name).Str(" length ").Int(int64(len(e.name))).
		Str(" not in [").Int(minIfaceNameLen).Str(", ").Int(maxIfaceNameLen).Str("]").String()
}

// ValidateIfaceName checks that name is a valid interface name for
// every platform ze targets. The Linux kernel forbids '/' and NUL in
// interface names (IFNAMSIZ); we also reject whitespace, "?", ".."
// path-traversal sequences, and a small set of names reserved by the
// CLI command grammar (see reservedIfaceNames).
//
// "?" is refused because it is MirrorDestinationUnresolved, the destination a
// backend reports for a mirror whose device it cannot name. That sentinel is
// only useful while no configuration can ask for it: an interface an operator
// named "?" would compare equal to it, and the reconcile would read an
// unresolvable mirror as the one the config asks for and leave it standing.
//
// Exported so backend implementations AND the config parser can use
// it -- the parser invocation ensures `ze config validate` rejects
// reserved names up front, not only at apply/runtime.
func ValidateIfaceName(name string) error {
	n := len(name)
	if n < minIfaceNameLen || n > maxIfaceNameLen {
		return &ifaceNameLengthError{name: name}
	}
	for i := range n {
		c := name[i]
		if c == '/' || c == 0 || c == '?' || c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			return fmt.Errorf("iface: name %q contains forbidden character", name)
		}
	}
	if strings.Contains(name, "..") {
		return fmt.Errorf("iface: name %q contains path traversal sequence", name)
	}
	// The reserved set is built once for the life of the process, from the
	// command tree of the module set. That is correct when the process
	// published the modules of its external plugins before it validated its
	// first interface name; recording the set here, on every use, makes a
	// publish that comes after a use a refusal rather than a stale set.
	yang.KeepsModuleSet(reservedIfaceNamesKeeper)
	reservedIfaceNamesOnce.Do(loadReservedIfaceNames)
	if reservedIfaceNamesErr != nil {
		return reservedIfaceNamesErr
	}
	if usage, reserved := reservedIfaceNames[name]; reserved {
		return fmt.Errorf("iface: name %q is a reserved CLI keyword (used by %q); rename the interface",
			name, usage)
	}
	return nil
}
