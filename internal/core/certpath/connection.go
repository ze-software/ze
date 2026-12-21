// Design: docs/architecture/pki/pki-store.md -- the connections that apply the path rules
// Related: certpath.go -- the rules these functions put on a TLS connection
// RFC: standards/rfc/short/rfc5280.md -- Sections 4.2.1.3, 4.2.1.10 and 6.1

package certpath

import (
	"crypto/tls"
	"net/http"
)

// Enforce makes every connection opened with config refuse a server whose
// verified chains all break a rule of this package, and answers config.
//
// It installs tls.Config.VerifyConnection, which crypto/tls calls after its own
// verification on a full handshake and on a resumed one, with the chains the
// session was first verified by. A VerifyConnection already set still runs, after
// this check and with the chains that passed it. The refusal is a
// *tls.CertificateVerificationError, the type crypto/tls answers for its own, so
// a caller that tells an untrusted peer from a network fault keeps doing so.
//
// config MUST be a client's, and crypto/tls MUST verify the chain for it. Under
// InsecureSkipVerify there is no verified chain, and every connection is refused.
// The check cannot pass one instead: tls.ConnectionState does not say whether
// verification was off, so "no chain" would let a server nobody verified through.
// A clone keeps the check, so a caller that turns verification off on a clone MUST
// give it a tls.Config of its own and not set InsecureSkipVerify on the cloned one.
// Call it before config is first used.
func Enforce(config *tls.Config) *tls.Config {
	next := config.VerifyConnection
	config.VerifyConnection = func(state tls.ConnectionState) error {
		// RFC 5280 Sections 4.2.1.3, 4.2.1.10 and 6.1
		conforming, err := Conforming(state.VerifiedChains)
		if err != nil {
			return &tls.CertificateVerificationError{UnverifiedCertificates: state.PeerCertificates, Err: err}
		}
		if next == nil {
			return nil
		}
		state.VerifiedChains = conforming
		return next(state)
	}
	return config
}

// EnforceDefaultTransport applies Enforce to http.DefaultTransport, which every
// http.Client with no transport of its own uses, and which a caller clones to
// adjust one setting.
//
// A program calls it first in main, before it starts a goroutine or sends a
// request, because net/http reads the transport without a lock. HTTP/2 stays on:
// the default transport asks for it whatever its TLS configuration.
func EnforceDefaultTransport() {
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		panic("BUG: http.DefaultTransport was replaced before main applied the certification path rules")
	}
	if transport.TLSClientConfig == nil {
		transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	Enforce(transport.TLSClientConfig)
}
