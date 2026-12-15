// Design: docs/architecture/ike/ipsec-3-data-model.md -- IPsec data model types
// RFC: standards/rfc/short/rfc7296.md -- certificate payloads (Section 3.6), conformance set (Section 4)
// Related: config.go -- parseAuthConfig, which calls both parsers here
// Related: identity.go -- the remote-id-type name-to-number mapping these read

package ipsec

import (
	"fmt"
	"net/netip"
	"strconv"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// parseIdentityPolicy reads the accept-side identity policy: remote-id-type.
//
// Every value the config framework delivers is a STRING, whatever the YANG type says
// (ai/rules/config.md). The enum is therefore looked up by name rather
// than type-asserted.
func parseIdentityPolicy(peerName string, t *config.Tree, auth *AuthConfig) error {
	v, ok := t.Get("remote-id-type")
	if !ok || v == "" {
		return nil
	}
	idType, known := parseRemoteIDType(v)
	if !known {
		return fmt.Errorf(
			"ipsec peer %q remote-id-type: unsupported value %q (valid: %v)",
			peerName, v, RemoteIDTypeNames())
	}
	auth.RemoteIDType = idType
	return nil
}

// parseSessionResumption reads the session-resumption leaf, whose YANG default
// is true.
//
// THE DEFAULT IS WRITTEN HERE rather than left to the Go zero value, because the
// two disagree: config.Tree.Get answers "absent" for a leaf the operator never
// set, and a bool that stayed false would turn resumption off for every peer
// that never named it. The same reason puts DefaultCertificateCount in
// AuthConfig.EffectiveCertificateCount, and this leaf can state its default
// directly because the parser is the only producer of an operator's AuthConfig.
func parseSessionResumption(peerName string, t *config.Tree, auth *AuthConfig) error {
	auth.SessionResumption = true
	v, ok := t.Get("session-resumption")
	if !ok || v == "" {
		return nil
	}
	enabled, err := strconv.ParseBool(v)
	if err != nil {
		return fmt.Errorf(
			"ipsec peer %q session-resumption: %q is not a boolean (%w); give true or false",
			peerName, v, err)
	}
	auth.SessionResumption = enabled
	return nil
}

// parseCertificateStatusRequest reads the certificate-status-request leaf, whose
// YANG default is false.
//
// The default needs no write here, unlike session-resumption above: the YANG
// default and the Go zero value agree, so a peer the operator never touched
// checks revocation by crl alone. It is still REFUSED rather than defaulted when
// the value does not parse, because a leaf an operator set and ze then ignored
// is the shape ai/rules/protocol.md forbids.
func parseCertificateStatusRequest(peerName string, t *config.Tree, auth *AuthConfig) error {
	v, ok := t.Get("certificate-status-request")
	if !ok || v == "" {
		return nil
	}
	enabled, err := strconv.ParseBool(v)
	if err != nil {
		return fmt.Errorf(
			"ipsec peer %q certificate-status-request: %q is not a boolean (%w); give true or false",
			peerName, v, err)
	}
	auth.CertificateStatusRequest = enabled
	return nil
}

// parseCertificatePolicy reads the X.509 chain and Hash-and-URL policy:
// certificate-count, hash-and-url, certificate-url and certificate-url-allow.
//
// Each malformed value is REFUSED rather than defaulted. A silently defaulted bound is
// the shape ai/rules/protocol.md forbids: the operator asked for something the
// daemon then did not do, and nothing said so.
func parseCertificatePolicy(peerName string, t *config.Tree, auth *AuthConfig, groups policygroup.Lookup) error {
	if v, ok := t.Get("certificate-count"); ok && v != "" {
		n, err := strconv.ParseUint(v, 10, 8)
		if err != nil {
			return fmt.Errorf(
				"ipsec peer %q certificate-count: %q is not a number (%w); "+
					"give a value from 1 to %d", peerName, v, err, DefaultCertificateCount)
		}
		if n < 1 || n > uint64(DefaultCertificateCount) {
			return fmt.Errorf(
				"ipsec peer %q certificate-count: %d is out of range 1..%d. RFC 7296 "+
					"Section 3.6 sets the figure ze must be configurable to reach at %d",
				peerName, n, DefaultCertificateCount, DefaultCertificateCount)
		}
		auth.CertificateCount = uint8(n)
	}

	if v, ok := t.Get("hash-and-url"); ok && v != "" {
		enabled, err := strconv.ParseBool(v)
		if err != nil {
			return fmt.Errorf(
				"ipsec peer %q hash-and-url: %q is not a boolean (%w); give true or false",
				peerName, v, err)
		}
		auth.HashAndURL = enabled
	}

	if v, ok := t.Get("certificate-url"); ok && v != "" {
		auth.CertificateURL = v
	}

	allowMembers := readAddressLeafList(t, "certificate-url-allow")
	hasAllowList := allowMembers != nil
	if hasAllowList {
		var tb textbuf.Buffer
		leaf := tb.Str("vpn ipsec site-to-site peer ").Str(peerName).
			Str(" authentication certificate-url-allow").String()
		res, err := policygroup.ResolveStatic(leaf, allowMembers, groups)
		if err != nil {
			prefix := tb.Reset().Str("ipsec peer ").Quoted(peerName).Str(" certificate-url-allow").String()
			return &policyGroupError{
				prefix: prefix,
				cause:  err,
			}
		}
		seen := make(map[netip.Prefix]struct{}, len(res.IPv4)+len(res.IPv6))
		for i := range res.Values {
			c := &res.Values[i]
			for _, p := range c.IPv4 {
				m := p.Masked()
				if _, dup := seen[m]; dup {
					continue
				}
				seen[m] = struct{}{}
				auth.CertificateURLAllow = append(auth.CertificateURLAllow, m)
			}
			for _, p := range c.IPv6 {
				m := p.Masked()
				if _, dup := seen[m]; dup {
					continue
				}
				seen[m] = struct{}{}
				auth.CertificateURLAllow = append(auth.CertificateURLAllow, m)
			}
		}
	}

	// hash-and-url without a certificate-url is a half-configured peer. Ze would
	// advertise HTTP_CERT_LOOKUP_SUPPORTED and then have no URL to publish. It would
	// fall back to sending the certificate inline, and the operator would never learn
	// the leaf did nothing. Refuse it at commit instead (ai/rules/protocol.md).
	if auth.HashAndURL && auth.CertificateURL == "" {
		return fmt.Errorf(
			"ipsec peer %q: hash-and-url is true and certificate-url is empty, so ze has no "+
				"URL to publish its certificate at. Set certificate-url to an http URL, or set "+
				"hash-and-url to false", peerName)
	}
	if !auth.HashAndURL && hasAllowList {
		return fmt.Errorf(
			"ipsec peer %q: certificate-url-allow names a destination and hash-and-url is "+
				"false, so ze performs no lookup and the allowance has no effect. Set "+
				"hash-and-url to true, or remove certificate-url-allow", peerName)
	}
	return nil
}

// parseEAPTLSIdentityPolicy reads the EAP-TLS certificate identity leaves:
// allowed-identities and server-identity.
//
// Read in every mode so ValidateEAPTLSIdentities can refuse either leaf on a
// non-eap-tls peer or on the wrong connection-type, rather than silently
// ignoring a leaf the operator configured. AuthConfig.Additions stays nil when
// both leaves and every other addition are absent.
func parseEAPTLSIdentityPolicy(t *config.Tree, auth *AuthConfig) {
	allowed := t.GetSlice("allowed-identities")
	serverID, hasServerID := t.Get("server-identity")
	if !hasServerID {
		serverID = ""
	}
	if len(allowed) == 0 && serverID == "" {
		return
	}
	if auth.Additions == nil {
		auth.Additions = &AuthAdditions{}
	}
	if len(allowed) > 0 {
		auth.Additions.AllowedIdentities = allowed
	}
	if serverID != "" {
		auth.Additions.ServerIdentity = serverID
	}
}
