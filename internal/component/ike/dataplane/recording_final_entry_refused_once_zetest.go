//go:build zetest

// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- dataplane backend registry
// Related: recording_spd_refused_zetest.go -- the recording backend embedded by this fixture
// Related: register_recording_zetest.go -- its registration, in the same build only

package dataplane

import (
	"errors"
	"sync"
)

// errRecordingFinalEntryRefusedOnce is the backend's answer to the first install of an
// inbound node-wide final entry. It names the test backend, so no reader takes it for a
// kernel's refusal, and it is none of the answers the engine reads as a platform
// without XFRM (engine/child.go isXFRMUnsupported).
var errRecordingFinalEntryRefusedOnce = errors.New("the recording-final-entry-refused-once test backend refuses the first install of each inbound final SPD entry")

// newRecordingFinalEntryRefusedOnceBackend is the recording backend of a host whose
// dataplane refuses the inbound node-wide final entries while the daemon starts and
// accepts them afterwards. No operator configuration makes the kernel do that: the entry
// is a fixed wildcard the backend upserts, and a process that lacks CAP_NET_ADMIN cannot
// be given it while it runs. A .ci reaches the state unprivileged with
// ze.test.ike.dataplane=recording-final-entry-refused-once.
func newRecordingFinalEntryRefusedOnceBackend() (Dataplane, error) {
	d := &recordingFinalEntryRefusedOnce{refused: map[recordedPolicyKey]bool{}}
	d.policies = map[recordedPolicyKey]SPParams{}
	return d, nil
}

// recordingFinalEntryRefusedOnce refuses the first install of each inbound node-wide
// final entry, one for each address family, and records every later one. It keeps the
// permanent refusal of recording-spd-refused, an operator entry at
// recordingSPDRefusedPriority, so a doctor answer that no longer names the final entry
// can still show that the engine's own check answered.
//
// Its zero value is not usable: the factory initializes both maps. Safe for concurrent
// use: refusedMu guards refused, and the embedded backend guards its own state.
type recordingFinalEntryRefusedOnce struct {
	recordingSPDRefused
	refusedMu sync.Mutex
	// refused holds each final entry whose one refusal was given.
	refused map[recordedPolicyKey]bool
}

// InstallPolicy refuses an inbound node-wide final entry the first time it is installed
// and hands every other install to the embedded backend.
func (d *recordingFinalEntryRefusedOnce) InstallPolicy(p SPParams) error {
	if d.refusesNow(&p) {
		return errRecordingFinalEntryRefusedOnce
	}
	return d.recordingSPDRefused.InstallPolicy(p)
}

// refusesNow reports whether this install of p is the one the backend refuses, and
// records that it was.
func (d *recordingFinalEntryRefusedOnce) refusesNow(p *SPParams) bool {
	if p.Role != PolicyRoleCatchAll {
		return false
	}
	if p.Dir != SADirIn {
		return false
	}
	d.refusedMu.Lock()
	defer d.refusedMu.Unlock()
	key := recordedKey(p)
	if d.refused[key] {
		return false
	}
	d.refused[key] = true
	return true
}
