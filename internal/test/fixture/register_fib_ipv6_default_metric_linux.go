// Design: docs/architecture/core-design.md -- FIB Linux kernel administrative-distance priority

//go:build linux

package fixture

func init() {
	Register("plugin/fib-ipv6-default-metric-coexist",
		observer02("fib-v6def-test", fibIPv6DefaultMetricCoexist), StopsDaemon)
}
