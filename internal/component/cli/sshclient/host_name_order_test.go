// Design: docs/guide/operations.md -- verified remote SSH connections.
// Related: answer.go -- checkHostResolves, dialDaemonContext

package sshclient

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
)

// VALIDATES: a host name that does not resolve is reported before a missing
// SSH trust file, and a name that resolves still meets the trust file before
// any connection to the device.
// PREVENTS: an operator with neither a DNS server nor a trust file enrolling a
// key under a name, then being told to connect by address, which that key does
// not serve.
func TestHostNameIsReportedBeforeTrustFile(t *testing.T) {
	const trustFile = "host-key trust file could not be loaded"
	answering := func(records []string, status string) network.DNSClient {
		return network.DNSClientFunc(func(_ context.Context, _ string, qtype uint16) ([]string, uint32, string, error) {
			if qtype != network.DNSTypeA {
				return nil, 0, status, nil
			}
			return records, 0, status, nil
		})
	}
	for _, tc := range []struct {
		name   string
		client network.DNSClient
		want   string
		reject string
	}{
		{"no DNS server", nil, "no DNS server is configured", trustFile},
		{"name does not exist", answering(nil, "NXDOMAIN"), "lookup router1.example.net", trustFile},
		{"name resolves", answering([]string{"192.0.2.1"}, "NOERROR"), trustFile, "lookup"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := hostKeyTestEnvironment(t)
			t.Setenv("ze.config.dir", filepath.Join(home, "no-configuration"))
			env.ResetCache()
			t.Cleanup(network.RegisterDNSClient(tc.client))

			_, err := ExecCommand(Credentials{
				Host: "router1.example.net", Port: "2222", Username: "operator", Auth: "unused",
			}, "show version")
			if err == nil {
				t.Fatal("the command ran with no usable trust file")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not say %q", err, tc.want)
			}
			if strings.Contains(err.Error(), tc.reject) {
				t.Errorf("error %q says %q", err, tc.reject)
			}
		})
	}
}
