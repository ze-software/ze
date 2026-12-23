// Design: docs/functional-tests.md -- fixtures that read what the kernel holds
// Related: iface_await_device_fixture.go -- the fixture registered here

package fixture

func init() {
	Register("iface/await-device", awaitDevices)
}
