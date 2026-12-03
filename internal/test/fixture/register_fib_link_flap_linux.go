// Design: docs/architecture/core-design.md -- FIB kernel route monitoring

//go:build linux

package fixture

func init() {
	Register("plugin/fib-link-flap", observer02("fib-link-flap-test", fibLinkFlap), StopsDaemon)
}
