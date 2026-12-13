// Design: docs/guide/config-archive.md -- config archive credential functional fixture registration

package fixture

// register_config_archive_credentials.go names the scenario that proves
// config archive HTTP Basic credentials upload securely, mask in show/running,
// encode as $9$ in dump/archive bodies, and refuse URL userinfo and remote HTTP.
//
// Related: config_archive_credentials_fixture.go -- the scenario body
// Related: test/ui/config-archive-credentials.ci -- the run

func init() {
	Register("ui/config-archive-credentials", configArchiveCredentials)
}
