//go:build integration

// Design: docs/architecture/dns/server-harness.md -- authoritative UDP listener.
// Related: rfc2181_server_test.go -- freePort and resolveTestConfig.
// RFC naming: untagged -- BIND client interoperability. The individual requirement proofs are in rfc7871_echo_test.go and rfc7871_server_test.go.
package geodns

import (
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/dnsserver"
)

// VALIDATES: BIND dig reads a tailored GeoDNS answer and the ECS source and scope.
// PREVENTS: A client caching the tailored answer outside its intended scope.
func TestGeoDNSClientSubnetWithDig(t *testing.T) {
	port := freePort(t)
	cfg := resolveTestConfig(t, port)
	storeApplied(cfg, 1)
	mgr := newServerManager(testLogger())
	t.Cleanup(mgr.stopAll)
	if err := mgr.reconcile(cfg, dnsserver.BindLenient); err != nil {
		t.Fatalf("start GeoDNS: %v", err)
	}

	query := func(options ...string) string {
		t.Helper()
		args := append([]string{"@127.0.0.1", "-p", strconv.Itoa(int(port)),
			"proxy.test.example.", "A", "+norecurse", "+time=2", "+tries=1", "+noall", "+comments", "+answer"}, options...)
		cmd := exec.CommandContext(t.Context(), "dig", args...)
		// An empty home environment keeps a user's .digrc out of the query.
		cmd.Env = []string{"LC_ALL=C"}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("dig %v: %v\n%s", options, err, out)
		}
		return string(out)
	}

	tailored := query("+subnet=82.219.4.0/24")
	if !strings.Contains(tailored, "CLIENT-SUBNET: 82.219.4.0/24/16") {
		t.Errorf("dig did not see the echoed /24 source with /16 scope:\n%s", tailored)
	}
	if !slices.Contains(strings.Fields(tailored), "10.0.0.1") {
		t.Errorf("dig did not get the subnet's address 10.0.0.1:\n%s", tailored)
	}
	plain := query()
	if strings.Contains(plain, "CLIENT-SUBNET:") {
		t.Errorf("dig received a subnet option in reply to a query without one:\n%s", plain)
	}
	if !slices.Contains(strings.Fields(plain), "10.0.0.2") {
		t.Errorf("dig did not get the packet-source address 10.0.0.2:\n%s", plain)
	}
}
