// Design: docs/guide/graceful-restart.md -- the Forwarding State bit of a Ze that restarted
// Related: plugin_fixture_gr_forwarding_bit.go -- the scenarios this file registers

package fixture

func init() {
	Register("plugin/gr-forwarding-bit", grForwardingBit)
}
