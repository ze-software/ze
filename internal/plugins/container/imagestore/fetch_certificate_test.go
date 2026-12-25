//go:build linux

// Design: docs/architecture/container/image-store.md -- the failures of a fetch and the fix of each
// Related: fetch_steps.go -- registryFailed under test
//
// VALIDATES: a fetch from a registry that answers with a certificate Ze refuses says so, and
// offers a trust anchor only when an unknown authority is the cause.
// PREVENTS: "could not be reached" for a registry that answered, which sends the operator to
// look for a network fault.

package imagestore

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/certpath/certpathtest"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/plugins/container"
	"github.com/ze-software/ze/internal/plugins/container/registry"
	"github.com/ze-software/ze/internal/test/ociregistry"
)

func TestFetchSaysTheRegistryCertificateWasRefused(t *testing.T) {
	for _, tc := range []struct {
		name    string
		usage   certpathtest.IntermediateKeyUsage
		trusted bool
		fix     func(host, reference string) string
	}{
		{"a CA on the chain may not sign", certpathtest.KeyUsageNoBit, true,
			func(_, reference string) string { return container.FixFetch(reference) }},
		{"another authority", certpathtest.KeyUsageCertSign, false,
			func(host, _ string) string { return "set container registry " + host + " trust-anchor CA" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chain := certpathtest.NewChain(t, certpathtest.LoopbackHost, tc.usage)
			server := chain.Serve(t, 0)
			anchor := chain
			if !tc.trusted {
				anchor = certpathtest.NewChain(t, certpathtest.LoopbackHost, certpathtest.KeyUsageCertSign)
			}
			f := newFetchFixture(t, ociregistry.Options{Auth: ociregistry.AuthNone})
			f.store.clientConfig = func(reference registry.Reference) (registry.Config, error) {
				config, err := defaultClientConfig(reference)
				config.SourceAddress = network.SourceAddressAuto()
				config.TrustAnchor = anchor.Roots()
				return config, err
			}

			reference := server.Address + "/team/app:1"
			_, err := f.store.FetchImage(f.ctx, reference)
			f.requireFailure(t, reference, err, container.CodeRegistryUnreachable, tc.fix(server.Address, reference))
			text := err.Error()
			if strings.Contains(text, "could not be reached") {
				t.Errorf("the fetch calls a registry that answered unreachable: %s", text)
			}
			if !strings.Contains(text, "the certificate of "+server.Address+" was refused") {
				t.Errorf("the fetch does not say whose certificate was refused: %s", text)
			}
			if count := strings.Count(text, "fix: "); count != 1 {
				t.Errorf("the fetch prints %d fixes, want 1: %s", count, text)
			}
			if n := server.Requests(); n != 0 {
				t.Errorf("the refused registry received %d requests, want none", n)
			}
		})
	}
}
