// Design: docs/architecture/api/architecture.md -- registers the API config session conflict functional fixture
// Related: api_config_session_conflict_fixture.go -- fixture implementation

package fixture

func init() {
	Register("plugin/api-config-session-conflict", apiConfigSessionConflictFixture, StopsDaemon)
}
