// Design: docs/architecture/resolve.md -- no built-in RIR fallback URLs
// Related: rir.go -- delegationSourceURLs, FetchDelegationTable
// Related: known_rir_sources.go -- KnownRIRDelegationSources

package irr

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/certpath/certpathtest"
	"github.com/ze-software/ze/internal/core/network"
)

// VALIDATES: spec-no-built-in-servers AC-2(c) -- delegationSourceURLs and
// FetchDelegationTable refuse an empty or partial source map instead of
// falling back to built-in RIR URLs.
// PREVENTS: a daemon refresh or helper silently contacting a registry URL
// the operator never configured.
func TestMissingDelegationSourcesAreRefused(t *testing.T) {
	if _, err := delegationSourceURLs(nil); err == nil {
		t.Fatal("delegationSourceURLs(nil) succeeded; want refusal when registries are missing")
	}

	gotErr := func() error {
		_, err := delegationSourceURLs(map[string]string{
			"ripencc": "http://127.0.0.1:9/ripe",
		})
		return err
	}()
	if gotErr == nil {
		t.Fatal("delegationSourceURLs with 1 of 5 registries succeeded; want refusal")
	}
	for _, missing := range []string{"afrinic", "apnic", "arin", "lacnic"} {
		if !strings.Contains(gotErr.Error(), missing) {
			t.Errorf("error %q should name missing registry %q", gotErr.Error(), missing)
		}
	}

	fetched := false
	_, _, err := FetchDelegationTable(context.Background(), nil, func(_ context.Context, _ string) (io.ReadCloser, error) {
		fetched = true
		return nil, errors.New("unexpected fetch")
	})
	if err == nil {
		t.Fatal("FetchDelegationTable(nil sources) succeeded; want refusal")
	}
	if fetched {
		t.Fatal("FetchDelegationTable called fetch despite missing delegation sources")
	}
}

// VALIDATES: KnownRIRDelegationSources covers every registry token with a
// display name and HTTPS URL, and each token has a canonical name and whois host.
// PREVENTS: a registry token lacking a completion suggestion or lookup metadata.
func TestEveryRegistryTokenHasSuggestedSource(t *testing.T) {
	tokens := RegistryTokens()
	known := KnownRIRDelegationSources()
	if len(known) != len(tokens) {
		t.Fatalf("KnownRIRDelegationSources has %d entries, want %d", len(known), len(tokens))
	}
	for _, token := range tokens {
		if SuggestedRIRDelegationURL(token) == "" {
			t.Errorf("SuggestedRIRDelegationURL(%q) is empty", token)
		}
		if rirWhois[token] == "" {
			t.Errorf("rirWhois[%q] is empty", token)
		}
		if rirNames[token] == "" {
			t.Errorf("rirNames[%q] is empty", token)
		}
	}
}

// VALIDATES: httpDelegationClientForSource enforces Ze's certification path
// rules (certpath.Enforce) and TLS 1.2 minimum on its source-bound transport.
// PREVENTS: source-bound RIR delegation fetches silently dropping
// certpath.Enforce when replacing http.DefaultTransport.
func TestDelegationFetchEnforcesCertPath(t *testing.T) {
	certpathtest.RequireClientEnforces(t, func(t *testing.T, chain *certpathtest.Chain) *http.Client {
		client, err := httpDelegationClientForSource(network.SourceAddressAuto())
		if err != nil {
			t.Fatalf("httpDelegationClientForSource: %v", err)
		}
		transport, ok := client.Transport.(*http.Transport)
		if !ok {
			t.Fatalf("delegation client transport is %T, want *http.Transport", client.Transport)
		}
		if transport.TLSClientConfig == nil {
			t.Fatal("delegation client transport has nil TLSClientConfig; certpath.Enforce is missing")
		}
		transport.TLSClientConfig.RootCAs = chain.Roots()
		return client
	})
}
