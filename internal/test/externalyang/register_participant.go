// Design: docs/architecture/testing/runner-architecture.md -- accepted external fixture modules.
// Related: participant.go -- the fixture's schema and participant declaration.

package externalyang

func init() {
	mustRegisterConfigDeclaration(ParticipantConfig())
}
