// Design: docs/architecture/pki/tls-listeners.md -- the geodns certificate finding of a chain a path rule refuses

package geodns

import (
	"crypto/x509"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/pki"
	"github.com/ze-software/ze/internal/core/certpath/certpathtest"
)

func TestGeodnsTLSDiagnosticGivesTheFixOfAPathRule(t *testing.T) {
	// VALIDATES: when a rule for certification paths refuses the chain of the named
	// certificate, the finding carries the fix of that rule.
	// PREVENTS: a finding that names the fault and drops its fix.
	chain := certpathtest.NewChain(t, "dns.example.net", certpathtest.KeyUsageNoBit)
	cfg := &pki.PKIConfig{
		CACerts: map[string]*pki.CACertEntry{"root": {Name: "root", Certificate: chain.Root, Raw: chain.Root.Raw}},
		Certificates: map[string]*pki.CertificateEntry{"svc-cert": {
			Name: "svc-cert", Certificate: chain.Leaf, Raw: chain.Leaf.Raw,
			Intermediates: []*x509.Certificate{chain.Intermediate}, RawIntermediates: [][]byte{chain.Intermediate.Raw},
		}},
	}

	// The entry has no private key and expires soon, so other findings stand beside this one.
	diags := geodnsTLSDiagnostic(true, false, "", "", "svc-cert", cfg, time.Now())
	for _, diag := range diags {
		if !strings.Contains(diag.Message, "does not set keyCertSign") {
			continue
		}
		if want := "reissue that CA certificate with keyCertSign in its key usage"; diag.Fix != want {
			t.Errorf("the fix is %q, want %q", diag.Fix, want)
		}
		return
	}
	t.Fatalf("no finding names the key usage of the intermediate CA: %+v", diags)
}
