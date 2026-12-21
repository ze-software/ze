//go:build ze_core

// Design: docs/architecture/pki/pki-store.md -- the connections that apply the path rules

package main

import (
	"testing"

	"github.com/ze-software/ze/internal/core/certpath/certpathtest"
)

// TestMainAppliesThePathRulesBeforeDispatch proves that main puts the
// certification path rules on the default HTTP transport before it dispatches a
// command. Without the call every HTTPS client that uses that transport connects
// without them, and nothing else reports it. The source is read because main
// ends the process.
func TestMainAppliesThePathRulesBeforeDispatch(t *testing.T) {
	certpathtest.RequireMainEnforces(t, "main.go", "dispatchMain")
}
