//go:build ze_lg

// Design: docs/architecture/pki/tls-listeners.md -- a reload refuses a looking-glass certificate that does not resolve
// Overview: main_reload_pki_test.go -- the shared bodies, and the same reloads with a server entry
//
// The looking glass of these reloads has no server entry, so it is on the
// default endpoint of its schema. Only a build with ze_lg links that schema.

package hub

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/env"
)

// VALIDATES: AC-10 -- with no server entry, a reload takes the certificate name
// from ze.looking-glass.certificate and not from the config file.
// PREVENTS: a reload that finds no listener in such a block and skips the
// certificate the default endpoint presents.
func TestLGCertificateEnvWinsOnReloadWithNoServerEntry(t *testing.T) {
	require.NoError(t, env.Set("ze.looking-glass.certificate", "pinned"))
	t.Cleanup(func() { _ = env.Set("ze.looking-glass.certificate", "") })

	requireReloadReadsPinnedLGCertificate(t, nil)
}

// VALIDATES: AC-5 and R-5 -- with no server entry, a reload whose certificate
// does not resolve is refused, the listener is untouched and the prior store is
// put back.
// PREVENTS: a broken reference accepted because the block writes no endpoint.
func TestReloadRejectsBrokenLGCertificateReferenceWithNoServerEntry(t *testing.T) {
	requireReloadRejectsBrokenLGReference(t, nil)
}
