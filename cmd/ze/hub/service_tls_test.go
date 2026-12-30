// Design: docs/architecture/pki/tls-listeners.md -- a listener without a certificate or a store
// Related: service_tls.go -- listenerTLSMaterial

package hub

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// VALIDATES: a listener that names no certificate and has no store to keep a
// self-signed pair in gets a refusal and no material.
// PREVENTS: an empty certificate handed to a listener, which fails each
// handshake instead of the start.
//
// MUTATION: return nil, nil, nil for a nil certStore, and the test is red.
func TestListenerWithoutNameOrStoreIsRefused(t *testing.T) {
	certPEM, keyPEM, err := listenerTLSMaterial("", nil, "127.0.0.1:3443")
	require.ErrorIs(t, err, errSelfSignedNeedsStore)
	require.Empty(t, certPEM)
	require.Empty(t, keyPEM)
}
