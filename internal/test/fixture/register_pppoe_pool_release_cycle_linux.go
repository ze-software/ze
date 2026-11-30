//go:build linux

// Design: docs/architecture/l2tp/subscriber-session-model.md -- pool release on the subscriber teardown topic.
// Related: pppoe_pool_release_cycle_linux.go -- the wire driver and RADIUS server this registers.
package fixture

func init() {
	Register("pppoe/pool-release-cycle", poolCyclePPPoEDriver, StopsDaemon)
	Register("pppoe/pool-release-cycle/radius", poolCyclePPPoERadius)
}
