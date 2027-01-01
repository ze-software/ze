// Design: docs/functional-tests.md -- fixtures that read what the kernel holds
// Related: iface_await_output_fixture.go -- the fixtures registered here

package fixture

func init() {
	Register("iface/await-output", awaitOutput)
	Register("iface/hold-output", holdOutput)
	Register("iface/tcp-silent", tcpSilent)
}
