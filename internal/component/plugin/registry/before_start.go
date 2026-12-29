// Design: docs/architecture/hub-architecture.md -- the work a plugin does before the first plugin phase
// Related: registry.go -- Registration.BeforeStart

package registry

import (
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/ze"
)

// BeforeStartInput is what the plugin server gives a Registration.BeforeStart
// hook. The daemon keeps ownership of every value.
type BeforeStartInput struct {
	// Config is the whole lowered configuration the daemon starts with. The hook
	// MUST NOT modify it. Nil when the server has no reactor to hold one.
	Config map[string]any
	// Store is the daemon's store. Nil when the daemon has none, which the hook
	// MUST accept. The hook MUST NOT close it.
	Store statestore.Storage
	// EventBus is the daemon's bus. No plugin has started, so an event emitted
	// inside the hook reaches no plugin.
	EventBus ze.EventBus
}
