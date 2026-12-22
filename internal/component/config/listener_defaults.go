// Design: docs/architecture/doctor-and-health-checks.md -- AC-1/AC-2 listener defaults

package config

// RegisterBuiltinListenerDefaults registers the built-in ze:listener services
// that listen on their default endpoint when their server list is EMPTY. The
// endpoint itself is the schema's: each module refines the ip and port defaults
// of zt:listener.
//
// Its only non-test caller is registerListenerDefaultsOnce.Do in
// collectSchemaListeners (internal/component/doctor/checks_listener.go), so it
// runs when `ze doctor` collects listeners and NEVER for `ze config validate` or
// any other CollectListeners caller. That is why a fact every caller needs --
// which transport a service binds -- is seeded in a package var in listener.go
// instead of being registered here: registered here it would be absent exactly
// where conflict detection runs, and a listener with the wrong transport there
// misses a real port clash silently.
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
