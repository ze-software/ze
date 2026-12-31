// Design: docs/architecture/appliance/device-config.md -- a pushed file with a fault gives way to the stored configuration

package hub

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/env"
)

// requirePushedRefusal runs one start with text as a pushed file and requires that
// the start ends with a request to start again on the stored configuration, whose
// cause names want.
func requirePushedRefusal(t *testing.T, text, want string) {
	t.Helper()
	t.Chdir(t.TempDir())
	resetAAABundleForTest(t)
	clearAPIEnv(t)
	oldDir := env.Get("ze.config.dir")
	require.NoError(t, env.Set("ze.config.dir", t.TempDir()))
	t.Cleanup(func() { require.NoError(t, env.Set("ze.config.dir", oldDir)) })
	savedRescue := ConfigRescue
	t.Cleanup(func() { ConfigRescue = savedRescue })
	var requests []RescueRequest
	ConfigRescue = func(req RescueRequest) { requests = append(requests, req) }

	bind := pushedTryStore(t)
	before := configKeysOf(t, bind())
	var active, failed int
	setTestTry(t, newTestTry(text, &active, &failed))
	require.Equal(t, 1, runYANGConfig(bind(), pushedTryName, []byte(text), nil, 0, -1,
		false, false, "", false, "", "", false, nil))
	require.Len(t, requests, 1)
	require.True(t, requests[0].Pushed)
	require.ErrorContains(t, requests[0].Cause, want)
	require.Zero(t, active)
	require.Equal(t, before, configKeysOf(t, bind()), "the stored configuration is unchanged")
}

// VALIDATES: AC-7. A pushed text that needs a kernel feature this host lacks gives way to
// the stored configuration.
// PREVENTS: an exit 1 that leaves a Ze started by hand stopped.
func TestPushedConfigNeedsAKernelFeature(t *testing.T) {
	t.Cleanup(kernelcap.SnapshotForTest())
	kernelcap.EnrolForTest(kernelcap.Capability{
		Subsystem: "pushed-probe", Component: "hub", Kernel: "CONFIG_PUSHED_PROBE", ConfigLeaf: "system host",
		ModuleSource: kernelcap.SourceBuiltIn, CodeAbsent: "doctor-pushed-probe-unavailable",
		CodeUnknown: "doctor-pushed-probe-unknown", Order: 997,
		InUse: func(*zeconfig.Tree) bool { return true },
		Probe: func() kernelcap.Result { return kernelcap.Result{State: kernelcap.StateAbsent} },
	})
	requirePushedRefusal(t, "set system host pushed-router\n", "CONFIG_PUSHED_PROBE")
}

// VALIDATES: AC-7. A pushed text with an expired certificate gives way to the stored
// configuration. A plugin verifier refuses it at the load, so this test does not reach
// the refusal of the certificate store later in the start.
// PREVENTS: a refusal at the load that ends the start with no request to start again.
func TestPushedConfigHoldsAnExpiredCertificate(t *testing.T) {
	requirePushedRefusal(t, "set pki ca old certificate "+pushedTestCertificate(t, -time.Hour)+"\n", "expired")
}

// pushedTestCertificate answers a self-signed certificate that ends after left, as the
// certificate leaf takes it.
func pushedTestCertificate(t *testing.T, left time.Duration) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Pushed test"},
		NotBefore:             time.Now().Add(-48 * time.Hour),
		NotAfter:              time.Now().Add(left),
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(der)
}

// VALIDATES: AC-7. A Ze that runs as root refuses the daemon user of a pushed text,
// because its store is open by then, and goes on with the stored configuration.
// PREVENTS: an exit 1 on an appliance, where Ze runs as root.
func TestPushedConfigNamesADaemonUser(t *testing.T) {
	saved := processUID
	t.Cleanup(func() { processUID = saved })
	processUID = func() int { return 0 }
	requirePushedRefusal(t, "set environment daemon user nobody\n", "nobody")
}

// VALIDATES: AC-7. A pushed text whose web certificate has no private key is refused by
// the start, because the load accepts it, and gives way to the stored configuration.
// PREVENTS: an active version whose web server stays down.
func TestPushedConfigLeavesAServiceDown(t *testing.T) {
	certificate := pushedTestCertificate(t, time.Hour)
	requirePushedRefusal(t, "set pki ca issuer certificate "+certificate+"\nset pki certificate web certificate "+certificate+"\n"+
		"set environment web enabled true\nset environment web certificate web\n"+
		"set environment web server main ip 127.0.0.1\nset environment web server main port 18093\n", "private key")
}

// VALIDATES: AC-7. A pushed text whose plugin hub serves managed devices with a
// certificate that has no private key gives way to the stored configuration.
// PREVENTS: an active version whose managed listener stays down.
func TestPushedConfigLeavesTheManagedListenerDown(t *testing.T) {
	certificate := pushedTestCertificate(t, time.Hour)
	requirePushedRefusal(t, "set pki ca issuer certificate "+certificate+"\nset pki certificate hub certificate "+certificate+"\n"+
		"set bus hub server main ip 127.0.0.1\nset bus hub server main port 18091\nset bus hub server main certificate hub\n"+
		"set bus hub server main client edge1 secret 0123456789abcdef0123456789abcdef\n", "private key")
}
