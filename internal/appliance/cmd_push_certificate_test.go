// Design: docs/architecture/appliance/remote-operations.md -- what a failed push reports
// Related: cmd_push.go -- pushOne and certificateRefusal under test
//
// VALIDATES: ze appliance push says why it refused a device's certificate, with the fix last,
// and the fix for an unknown authority makes the next push accept the device.
// PREVENTS: a refused certificate reported as an unreachable device, which sends the operator
// to look for a network fault, and a fix for another cause than the one that refused it.

package appliance

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/certpath/certpathtest"
	"github.com/ze-software/ze/internal/core/env"
)

// setupRefusedPush writes the appliance "lab" whose device is server and whose cert.pem
// holds anchor, and answers the base directory.
func setupRefusedPush(t *testing.T, server *certpathtest.Server, anchor *certpathtest.Chain) string {
	t.Helper()
	host, portText, err := net.SplitHostPort(server.Address)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	dir := setupPushTestAppliance(t, "lab", host, port, anchor.RootPEM())
	env.ResetCache()
	return dir
}

// TestPushSaysWhyTheCertificateWasRefused pushes to a device that answers with a chain push
// refuses. The first chain reaches the appliance's authority through a CA that may not sign
// certificates, the second belongs to another authority, and the third names another address.
func TestPushSaysWhyTheCertificateWasRefused(t *testing.T) {
	for _, tc := range []struct {
		name    string
		host    string
		usage   certpathtest.IntermediateKeyUsage
		trusted bool
		problem string
		fix     func(dir string) string
	}{
		{
			"a CA on the chain may not sign", certpathtest.LoopbackHost, certpathtest.KeyUsageNoBit, true,
			"does not set keyCertSign",
			func(string) string { return "reissue that CA certificate with keyCertSign in its key usage" },
		},
		{
			"another authority", certpathtest.LoopbackHost, certpathtest.KeyUsageCertSign, false,
			"unknown authority",
			func(dir string) string {
				return "add the CA certificate that issued the device's certificate to " + filepath.Join(tLSDir(dir, "lab"), "cert.pem")
			},
		},
		{
			"another address", "192.0.2.1", certpathtest.KeyUsageCertSign, true,
			`this one names "192.0.2.1"`,
			func(dir string) string {
				return "set device.address in " + ConfigPath(dir, "lab") + " to an address the device's certificate names"
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chain := certpathtest.NewChain(t, tc.host, tc.usage)
			server := chain.Serve(t, 0)
			anchor := chain
			if !tc.trusted {
				anchor = certpathtest.NewChain(t, tc.host, certpathtest.KeyUsageCertSign)
			}
			dir := setupRefusedPush(t, server, anchor)

			code := exitOK
			stderr := captureStderr(t, func() { code = runPush([]string{"lab"}) })
			if code != exitError {
				t.Errorf("push answered %d, want %d", code, exitError)
			}
			if strings.Contains(stderr, "unreachable") {
				t.Errorf("push called the device unreachable: %s", stderr)
			}
			if !strings.Contains(stderr, "device lab at "+server.Address) || !strings.Contains(stderr, tc.problem) {
				t.Errorf("push does not name the device and say %q: %s", tc.problem, stderr)
			}
			lines := strings.Split(strings.TrimRight(stderr, "\n"), "\n")
			if last, want := lines[len(lines)-1], "fix: "+tc.fix(dir); last != want {
				t.Errorf("push ends with %q, want %q", last, want)
			}
			if count := strings.Count(stderr, "fix: "); count != 1 {
				t.Errorf("push prints %d fixes, want 1: %s", count, stderr)
			}
			if n := server.Requests(); n != 0 {
				t.Errorf("the refused device received %d requests, want none", n)
			}
		})
	}
}

// TestUnknownAuthorityFixWorks does what the refusal of a certificate from another authority
// tells the operator to do, and pushes again: the device is then sent requests.
func TestUnknownAuthorityFixWorks(t *testing.T) {
	chain := certpathtest.NewChain(t, certpathtest.LoopbackHost, certpathtest.KeyUsageCertSign)
	server := chain.Serve(t, 0)
	anchor := certpathtest.NewChain(t, certpathtest.LoopbackHost, certpathtest.KeyUsageCertSign)
	dir := setupRefusedPush(t, server, anchor)

	captureStderr(t, func() { runPush([]string{"lab"}) })
	if n := server.Requests(); n != 0 {
		t.Fatalf("the device received %d requests before the fix, want none", n)
	}

	certPath := filepath.Join(tLSDir(dir, "lab"), "cert.pem")
	if err := os.WriteFile(certPath, append(anchor.RootPEM(), chain.RootPEM()...), 0o600); err != nil {
		t.Fatal(err)
	}
	env.ResetCache()
	// This server speaks TLS and not the update protocol, so the push still ends in an
	// error. The requests prove that the certificate no longer stops it.
	stderr := captureStderr(t, func() { runPush([]string{"lab"}) })
	if strings.Contains(stderr, "certificate that was refused") {
		t.Errorf("push still refuses the certificate: %s", stderr)
	}
	if server.Requests() == 0 {
		t.Errorf("the device received no request after the fix: %s", stderr)
	}
}

// TestCertificateRefusalSeparatesItsCauses gives certificateRefusal the errors no test server
// here makes crypto/tls answer. crypto/x509 gives one reason, Expired, to a certificate that
// is too old and to one that is not valid yet, and the fixes differ. A failure to connect is
// left to the caller.
func TestCertificateRefusalSeparatesItsCauses(t *testing.T) {
	outsideItsDates := func(notBefore, notAfter time.Time) error {
		cert := &x509.Certificate{NotBefore: notBefore, NotAfter: notAfter}
		return &tls.CertificateVerificationError{
			UnverifiedCertificates: []*x509.Certificate{cert},
			Err:                    x509.CertificateInvalidError{Cert: cert, Reason: x509.Expired},
		}
	}
	now := time.Now()
	for _, tc := range []struct {
		name string
		err  error
		fix  string
	}{
		{"expired", outsideItsDates(now.Add(-48*time.Hour), now.Add(-24*time.Hour)),
			"install the device again from an image built after `./bin/ze-host appliance replace-cert lab`"},
		{"not valid yet", outsideItsDates(now.Add(24*time.Hour), now.Add(48*time.Hour)),
			"set the clock of this host to the current date and time"},
		{"names nothing", &tls.CertificateVerificationError{
			Err: x509.HostnameError{Certificate: &x509.Certificate{}, Host: "192.0.2.1"},
		}, "install the device again from an image built after `./bin/ze-host appliance replace-cert lab`"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			refusal, refused := certificateRefusal("appliances", "lab", "192.0.2.1:443", tc.err)
			if !refused {
				t.Fatal("not reported as a refused certificate")
			}
			if refusal.Fix() != tc.fix {
				t.Errorf("fix = %q, want %q", refusal.Fix(), tc.fix)
			}
		})
	}
	if other, refused := certificateRefusal("appliances", "lab", "192.0.2.1:443", errors.New("connection refused")); refused {
		t.Errorf("a failure to connect is reported as a refused certificate: %v", other)
	}
}
