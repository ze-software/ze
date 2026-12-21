// Design: docs/architecture/fleet-config.md -- how a managed client authenticates its hub
// Related: tls.go -- clientTLSConfig, FirstUseTLSConfig
//
// VALIDATES: each TLS configuration a managed client authenticates its hub with (a named
// CA, a stored root, the system roots, first use) refuses a chain that breaks a
// certification path rule crypto/x509 leaves out. These tests dial with the
// configuration themselves. session_failure_path_rules_test.go drives the client's own
// connection, with a stored root.
// PREVENTS: clientTLSConfig or FirstUseTLSConfig answering a configuration without the
// check, and first use keeping the authority of a chain it refused.

package managed

import (
	"context"
	"crypto/tls"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/pki"
	"github.com/ze-software/ze/internal/core/certpath/certpathtest"
)

// pathRuleHub is a hub address whose host is the one the test server's
// certificate names. The tests dial the server's own port.
const pathRuleHub = certpathtest.LoopbackHost + ":1791"

func TestManagedClientAppliesThePathRules(t *testing.T) {
	clientConfig := func(t *testing.T, cfg *ClientConfig) *tls.Config {
		t.Helper()
		config, err := clientTLSConfig(cfg)
		if err != nil {
			t.Fatalf("clientTLSConfig: %v", err)
		}
		return config
	}
	for name, build := range map[string]func(t *testing.T, chain *certpathtest.Chain) *tls.Config{
		"named ca": func(t *testing.T, chain *certpathtest.Chain) *tls.Config {
			if err := pki.Load(&pki.PKIConfig{
				CACerts: map[string]*pki.CACertEntry{
					"fleet-hub": {Name: "fleet-hub", Certificate: chain.Root, Raw: chain.Root.Raw},
				},
				Certificates: map[string]*pki.CertificateEntry{},
			}); err != nil {
				t.Fatalf("load the pki store: %v", err)
			}
			t.Cleanup(func() {
				if err := pki.Load(nil); err != nil {
					t.Errorf("clear the pki store: %v", err)
				}
			})
			return clientConfig(t, &ClientConfig{Server: pathRuleHub, CA: "fleet-hub"})
		},
		"stored root": func(t *testing.T, chain *certpathtest.Chain) *tls.Config {
			return clientConfig(t, &ClientConfig{Server: pathRuleHub, HubRoot: chain.Root})
		},
		"system pool": func(t *testing.T, chain *certpathtest.Chain) *tls.Config {
			config := clientConfig(t, &ClientConfig{Server: pathRuleHub})
			if config.RootCAs != nil {
				t.Fatal("this form no longer uses the system pool")
			}
			config.RootCAs = chain.Roots() // stands in for the host's roots
			return config
		},
	} {
		t.Run(name, func(t *testing.T) {
			certpathtest.RequireConfigEnforces(t, certpathtest.LoopbackHost, build)
		})
	}
}

// TestFirstUseAppliesThePathRules covers the form that verifies the chain itself,
// so its refusal is ErrHubPresentedNoAuthority and it keeps nothing.
func TestFirstUseAppliesThePathRules(t *testing.T) {
	connect := func(t *testing.T, usage certpathtest.IntermediateKeyUsage) (bool, error) {
		t.Helper()
		server := certpathtest.NewChain(t, certpathtest.LoopbackHost, usage).Serve(t, 0)
		config, kept := FirstUseTLSConfig(server.Address)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		conn, err := (&tls.Dialer{Config: config}).DialContext(ctx, "tcp", server.Address)
		if err == nil {
			err = conn.Close()
		}
		return kept() != nil, err
	}

	kept, err := connect(t, certpathtest.KeyUsageCertSign)
	if err != nil {
		t.Fatalf("a sound chain was refused: %v", err)
	}
	if !kept {
		t.Error("first use kept no authority from a sound chain")
	}

	kept, err = connect(t, certpathtest.KeyUsageNoBit)
	if !errors.Is(err, ErrHubPresentedNoAuthority) {
		t.Fatalf("error = %v, want ErrHubPresentedNoAuthority", err)
	}
	if !strings.Contains(err.Error(), "keyCertSign") {
		t.Errorf("error = %v, want it to name keyCertSign", err)
	}
	if kept {
		t.Error("first use kept the authority of a chain it refused")
	}
}
