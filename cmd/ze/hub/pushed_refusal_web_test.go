//go:build ze_web

// Design: docs/architecture/appliance/device-config.md -- a pushed file with a fault gives way to the stored configuration
// Related: pushed_refusal_test.go -- requirePushedRefusal and the refusals that every build makes

package hub

import (
	"testing"
	"time"
)

// VALIDATES: AC-7. A pushed text whose web certificate has no private key is refused by
// the start, because the load accepts it, and gives way to the stored configuration.
// PREVENTS: an active version whose web server stays down.
func TestPushedConfigLeavesAServiceDown(t *testing.T) {
	certificate := pushedTestCertificate(t, time.Hour)
	requirePushedRefusal(t, "set pki ca issuer certificate "+certificate+"\nset pki certificate web certificate "+certificate+"\n"+
		"set environment web enabled true\nset environment web certificate web\n"+
		"set environment web server main ip 127.0.0.1\nset environment web server main port 18093\n", "private key")
}
