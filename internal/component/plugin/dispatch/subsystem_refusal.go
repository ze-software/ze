// Design: docs/architecture/hub-architecture.md -- the answer of a subsystem command whose subsystem could not start
// Related: subsystem_absence.go -- SubsystemAbsence.Response, which reads the record

package dispatch

import "sync"

// startRefusals holds the Subject of each subsystem that is configured and that
// a refused start left down.
var startRefusals sync.Map

// SetSubsystemStartRefused records whether the subsystem named subject, the
// Subject of its SubsystemAbsence, is down because it refused to start. The hub
// calls it from the engine's availability callback. Safe for concurrent use.
func SetSubsystemStartRefused(subject string, refused bool) {
	if refused {
		startRefusals.Store(subject, struct{}{})
		return
	}
	startRefusals.Delete(subject)
}

// ResetSubsystemStartRefused forgets every record. The hub calls it when it
// empties the report `ze doctor` reads, so that no command points at a finding
// of an earlier start in the same process. Safe for concurrent use.
func ResetSubsystemStartRefused() {
	startRefusals.Clear()
}

// SubsystemStartRefused reports what SetSubsystemStartRefused last recorded for
// subject. Safe for concurrent use.
func SubsystemStartRefused(subject string) bool {
	_, refused := startRefusals.Load(subject)
	return refused
}
