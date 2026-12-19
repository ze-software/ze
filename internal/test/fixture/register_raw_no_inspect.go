// Design: docs/architecture/api/process-protocol.md -- "Runtime inspection", the host fallback
// Related: raw_no_inspect_fixture.go -- the body of this plugin

package fixture

// The external plugin that speaks the wire protocol with no SDK loop and knows
// no runtime-inspect callback.
func init() {
	Register("plugin/raw-no-inspect", rawNoInspectDriver)
}
