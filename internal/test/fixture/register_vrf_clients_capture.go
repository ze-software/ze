// Design: docs/architecture/testing/ci-format.md -- registration of VRF client capture, decoy watch, and marker fixtures
// Related: vrf_clients_capture_fixture.go -- fixture implementations

package fixture

func init() {
	Register("client/vrf-bmp-collector", runVRFBMPCollectorDriver)
	Register("client/vrf-decoy-watch", runVRFDecoyWatchDriver)
	Register("client/vrf-file-mark", runVRFFileMark)
}
