//go:build zetest

// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- dataplane backend registry
// Overview: recording_zetest.go -- the backend this registers

package dataplane

// The recording backends register only in a zetest build (recording_zetest.go says
// why), so `ze.test.ike.dataplane=recording`,
// `ze.test.ike.dataplane=recording-esp-form-unavailable`,
// `ze.test.ike.dataplane=recording-spd-refused` and
// `ze.test.ike.dataplane=recording-final-entry-refused-once` name no backend in a
// shipped ze.
// Register's only error is a duplicate name (dataplane.go Register), which only a Ze
// defect makes, so a refusal panics, as register_vpp.go's does.
func init() {
	if err := Register("recording-esp-form-unavailable", newRecordingESPFormUnavailableBackend); err != nil {
		panic("BUG: dataplane: recording-esp-form-unavailable registration failed: " + err.Error())
	}
	if err := Register("recording", newRecordingBackend); err != nil {
		panic("BUG: dataplane: recording registration failed: " + err.Error())
	}
	// recording_spd_refused_zetest.go: the recording backend that refuses an operator
	// SPD entry at order 4242, so a .ci reaches a refused install unprivileged.
	if err := Register("recording-spd-refused", newRecordingSPDRefusedBackend); err != nil {
		panic("BUG: dataplane: recording-spd-refused registration failed: " + err.Error())
	}
	// recording_final_entry_refused_once_zetest.go: the recording backend that refuses the
	// first install of each inbound node-wide final entry, so a .ci reaches a start with
	// no final entry and the recovery from it unprivileged.
	if err := Register("recording-final-entry-refused-once", newRecordingFinalEntryRefusedOnceBackend); err != nil {
		panic("BUG: dataplane: recording-final-entry-refused-once registration failed: " + err.Error())
	}
}
