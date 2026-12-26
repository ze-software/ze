// Design: docs/architecture/hub-architecture.md -- the answer of a subsystem command reached before its subsystem started
// Related: poststartup.go -- postStartupHeld, the fact SubsystemsStarting reads
// Related: ../dispatch/subsystem_absence.go -- SubsystemPhase, SubsystemPhaseOf, SubsystemAbsence

package server

// SubsystemsStarting reports whether the daemon has not yet announced that its
// subsystems started: true from HoldPostStartup until the release the engine
// runs after its last subsystem started (cmd/ze/hub/ready_announcement.go). A
// server whose owner never armed the hold starts no subsystem after its
// plugins, and answers false. It also stays true after a start that failed,
// while the daemon rolls that start back and stops.
//
// Safe for concurrent use.
func (s *Server) SubsystemsStarting() bool {
	return s.postStartupHeld.Load()
}
