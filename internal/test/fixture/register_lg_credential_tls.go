// Design: docs/architecture/pki/tls-listeners.md -- looking-glass credential modes require TLS off loopback (AC-21)

package fixture

// The looking-glass credential-mode TLS driver exercises literal `ze start -`,
// literal `ze config validate -`, memory-store inherited HTTPS, disk-backed
// explicit plaintext refusal, SSH commit verify/commit, SSH config upload,
// doctor, and SIGHUP reload refusal end to end.
//
// Related: lg_credential_tls_fixture.go -- the scenario body
// Related: test/draft/plugin/lg-credential-mode-requires-tls.ci -- the run.
func init() {
	Register("plugin/lg-credential-mode-requires-tls", lgCredentialModeRequiresTLS)
}
