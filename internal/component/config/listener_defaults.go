// Design: docs/architecture/doctor-and-health-checks.md -- AC-1/AC-2 listener defaults
// Design: docs/guide/configuration.md -- Port Conflict Detection for empty server lists

package config

import "sync"

var builtinListenerDefaultsOnce sync.Once

// ensureBuiltinListenerDefaults registers the built-in empty-list listener
// defaults once so every CollectListenersWithDefaults caller (`ze config
// validate`, commit, reload, and `ze doctor`) sees the same endpoints.
func ensureBuiltinListenerDefaults() {
	builtinListenerDefaultsOnce.Do(RegisterBuiltinListenerDefaults)
}

// RegisterBuiltinListenerDefaults registers the built-in ze:listener services
// that listen on their default endpoint when their server list is EMPTY. The
// endpoint itself is the schema's: each module refines the ip and port defaults
// of zt:listener.
//
// CollectListenersWithDefaults ensures these registrations automatically for
// `ze config validate`, commit, reload, and `ze doctor`. CollectListeners
// omits empty-list endpoints so daemon startup (such as the BGP loader) never
// refuses to start on a default-listener conflict; the conflicting service
// stays down and reports it under doctor-service-not-started.
//
// Membership is decided by the SERVICE's own config extraction: a service is
// registered here only when it listens with an empty server list. l2tp and bmp
// start nothing then, so they are absent.
func RegisterBuiltinListenerDefaults() {
	RegisterListenerWhenListEmpty("web")
	RegisterListenerWhenListEmpty("gnmi")
	RegisterListenerWhenListEmpty("mcp")
	RegisterListenerWhenListEmpty("looking-glass")
	RegisterListenerWhenListEmpty("api-server-rest")
	RegisterListenerWhenListEmpty("api-server-grpc")
	RegisterListenerWhenListEmpty("prometheus")

	// An ssh block with no server list listens on loopback, while an entry that
	// omits its ip binds the schema default, every address.
	RegisterListenerWhenListEmpty("ssh", loopbackIP)
}
