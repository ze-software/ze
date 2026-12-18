// Design: docs/architecture/api/commands.md — two servers in one process declare under two scopes
// Related: column_order.go — declarationRegistry, which records each declaration's owner
// Related: alias.go — the alias registry's owner record
// Related: protocol_provider.go — the provider registry's owner record

package command

import (
	"strings"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// DeclarationScope is the plugin server that a plugin's command declarations
// belong to. The declaration registries are process-wide, and a process can run
// more than one server (an in-process chaos sweep runs one for each worker), so
// the plugin name alone does not say whose declaration a path holds: the plugin
// `sysctl` of one server and the plugin `sysctl` of another are two owners.
//
// Within one scope a command path has one plugin owner, and a second is
// refused. Across scopes an EQUAL declaration is held beside the first, and
// each server's stop takes back its own alone. A DIFFERENT one is refused:
// every reader of these registries asks by command path and names no server, so
// it could not tell which of two answers is its own.
type DeclarationScope uint64

// ProcessScope is the scope of a caller that runs no server, such as the
// offline example check of `le`. Its owners are the plain plugin names.
const ProcessScope DeclarationScope = 0

// ownerScopeSeparator separates the scope from the plugin name in an owner. No
// plugin name holds it: a name is a configuration key, which is printable text.
const ownerScopeSeparator = "\x00"

// declarationScopeLast is the scope NewDeclarationScope handed out last.
var declarationScopeLast atomic.Uint64

// NewDeclarationScope answers a scope no other server of this process has.
//
// Safe for concurrent use.
func NewDeclarationScope() DeclarationScope {
	return DeclarationScope(declarationScopeLast.Add(1))
}

// Owner answers the owner a plugin of this scope declares under, which every
// RegisterPlugin function takes, and which the matching UnregisterPlugin
// function MUST be given to take the declaration back.
//
// The empty plugin name stays empty in every scope: it is compiledInOwner,
// which the registries refuse from a plugin.
func (s DeclarationScope) Owner(plugin string) string {
	if plugin == compiledInOwner {
		return compiledInOwner
	}
	if s == ProcessScope {
		return plugin
	}
	var tb textbuf.Buffer
	return tb.Uint(uint64(s)).Str(ownerScopeSeparator).Str(plugin).String()
}

// DeclarationOwnerPlugin answers the plugin name in an owner, for a message a
// person reads.
func DeclarationOwnerPlugin(owner string) string {
	_, plugin := splitDeclarationOwner(owner)
	return plugin
}

// splitDeclarationOwner answers the scope and the plugin name an owner was
// built from. The scope of a ProcessScope owner is empty.
func splitDeclarationOwner(owner string) (scope, plugin string) {
	scope, plugin, scoped := strings.Cut(owner, ownerScopeSeparator)
	if !scoped {
		return "", owner
	}
	return scope, plugin
}

// sameDeclarationScope reports whether two owners declare for one server.
func sameDeclarationScope(a, b string) bool {
	scopeA, _ := splitDeclarationOwner(a)
	scopeB, _ := splitDeclarationOwner(b)
	return scopeA == scopeB
}
