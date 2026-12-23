// Design: docs/architecture/plugin/component-boundaries.md -- Subsystem interface

package ze

import (
	"context"
	"errors"
)

// ErrSubsystemAwaitsRestart is what Reload answers when the subsystem accepts
// the configuration but refused to start with ze, and only a restart of ze
// starts it. The Engine then keeps the subsystem down and does not count the
// answer as a refused reload.
var ErrSubsystemAwaitsRestart = errors.New("the subsystem did not start with ze and waits for a restart")

// ErrSubsystemNotConfigured is what Reload answers when the subsystem refused
// to start with ze, only a restart of ze starts it, and the configuration does
// not ask for it. The Engine then keeps the subsystem down and does not count
// the answer as a refused reload. Nothing is wrong while that configuration is
// in force, so the subsystem is not reported as down until a later Reload
// answers ErrSubsystemAwaitsRestart, or until the caller of this Reload gives it
// up and the configuration from before it is in force again.
var ErrSubsystemNotConfigured = errors.New("the subsystem did not start with ze and the configuration does not ask for it")

// Subsystem is a first-class daemon that owns external I/O.
//
// A subsystem listens on TCP sockets, runs protocol state machines,
// parses/encodes wire bytes, and emits/subscribes to events on the
// EventBus. It is supervised by the Engine and receives EventBus +
// ConfigProvider at startup.
//
// The BGP daemon is a subsystem. Plugins (bgp-rib, bgp-rs, bgp-gr) are not —
// they extend subsystem behavior by reacting to EventBus events.
type Subsystem interface {
	// Name returns the subsystem identifier (e.g., "bgp").
	Name() string

	// Start launches the subsystem with access to the event bus and config.
	// The subsystem registers event types, starts listeners, and begins
	// emitting events. A Start that answers an error MUST first release
	// everything it can of what it opened: the Engine can go on without the
	// subsystem. It MUST report a release that failed, in its error or in the
	// log, and SHOULD keep for Stop one that a later attempt can finish.
	Start(ctx context.Context, eventBus EventBus, config ConfigProvider) error

	// Stop gracefully shuts down the subsystem. The Engine also calls it on a
	// subsystem it keeps down after a refused Start, which then retries the
	// releases that Start kept for it and has nothing else to stop.
	Stop(ctx context.Context) error

	// Reload applies configuration changes from the config provider. On a
	// subsystem the Engine keeps down after a refused Start, nil means one
	// thing: the subsystem is up again and follows every later configuration.
	// ErrSubsystemAwaitsRestart means that the configuration is valid and only
	// a restart of ze serves it, and ErrSubsystemNotConfigured that the
	// configuration does not ask for the subsystem, which stays down. Any other
	// error refuses the reload, except one that takes back an unconfirmed
	// configuration: the Engine then leaves down a subsystem that was down
	// before that configuration, and calls Stop first when it runs.
	Reload(ctx context.Context, config ConfigProvider) error
}
