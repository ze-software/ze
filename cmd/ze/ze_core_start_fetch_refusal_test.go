// Design: docs/architecture/fleet-config.md -- first start of a managed client
// Related: ze_core_start.go -- fetchInitialConfig and fetchRefusal under test

//go:build ze_core

package main

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/certpath/certpathtest"
)

// TestFetchRefusalEndsWithTheFixOfItsCause fetches the first config from a hub whose
// certificate the client refuses, and reads what the operator is told.
// VALIDATES: a hub chain that breaks a certification path rule ends with the fix of that rule,
// and a hub the client has no authority for still ends with ze init.
// PREVENTS: sending the operator to ze init on the client when a certificate of the hub is at
// fault, and printing two fixes for one refusal.
func TestFetchRefusalEndsWithTheFixOfItsCause(t *testing.T) {
	const (
		reissue = "fix: reissue that CA certificate with keyCertSign in its key usage"
		zeInit  = "fix: ze init --managed --force --hub-ca <file>"
	)
	for _, tc := range []struct {
		name     string
		usage    certpathtest.IntermediateKeyUsage
		trusted  bool
		firstUse bool
		problem  string
		fix      string
	}{
		{"a CA on the chain may not sign", certpathtest.KeyUsageNoBit, true, false, "does not set keyCertSign", reissue},
		{"a CA on the chain may not sign, on first use", certpathtest.KeyUsageNoBit, false, true, "does not set keyCertSign", reissue},
		{"another authority", certpathtest.KeyUsageCertSign, false, false, "could not be verified", zeInit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chain := certpathtest.NewChain(t, certpathtest.LoopbackHost, tc.usage)
			server := chain.Serve(t, 0)
			boot := managedBootstrap{server: server.Address, name: bootClient, token: bootToken, firstUse: tc.firstUse}
			switch {
			case tc.trusted:
				boot.root = chain.Root
			case !tc.firstUse:
				boot.root = certpathtest.NewChain(t, certpathtest.LoopbackHost, certpathtest.KeyUsageCertSign).Root
			}

			_, _, err := fetchInitialConfig(boot)
			if err == nil {
				t.Fatal("the client accepted the certificate of the hub")
			}
			text := fetchRefusal(boot, err).Error()
			if !strings.Contains(text, server.Address) || !strings.Contains(text, tc.problem) {
				t.Errorf("the refusal does not name the hub and say %q: %s", tc.problem, text)
			}
			lines := strings.Split(text, "\n")
			if last := lines[len(lines)-1]; !strings.HasPrefix(last, tc.fix) {
				t.Errorf("the refusal ends with %q, want %q", last, tc.fix)
			}
			if count := strings.Count(text, "fix: "); count != 1 {
				t.Errorf("the refusal holds %d fixes, want 1: %s", count, text)
			}
		})
	}
}
