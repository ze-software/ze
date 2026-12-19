// Design: docs/architecture/pki/pki-store.md -- what a local CA leaves in logs, in displays and on disk
// Related: pki_local_ca_cases_fixture.go -- the bodies of these steps

package fixture

// The judgements of the inline and the legacy-recovery local CA tests, and the
// export endpoint that leaves a mark when a live start runs it.
func init() {
	Register("plugin/pki-inline-check", pkiInlineCheck)
	Register("plugin/pki-legacy-refused", pkiLegacyRefused)
	Register("plugin/pki-legacy-export", pkiLegacyExport)
}
