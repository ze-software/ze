// Design: docs/features/dns-resolver.md -- the appliance operates without resolv.conf
// Related: resolv_other.go -- appliance resolv.conf disable constant and stub

//go:build ze_appliance

package system

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/dnssource"
)

// TestApplianceResolversNeverTouchResolvConf verifies that on the appliance
// build, the resolver registry obtains servers exclusively from configured
// name-servers and dynamically learned leases, and never writes any
// resolv.conf file even when a path is supplied.
//
// VALIDATES: plan/records/ruling-appliance-no-resolv-conf.md -- appliance
// operates without resolv.conf across Prepare, Configure, and SetLease.
// PREVENTS: appliance builds writing resolv.conf.
func TestApplianceResolversNeverTouchResolvConf(t *testing.T) {
	if resolvConfSupported {
		t.Fatal("resolvConfSupported = true on ze_appliance, want false")
	}

	outFile := filepath.Join(t.TempDir(), "resolv.conf")

	var r Resolvers
	var seen []string
	stop := r.Watch(func(s *dnssource.Snapshot) { seen = serverTexts(s.Router.Servers) })
	defer stop()

	// Startup preparation publishes configured servers without touching disk.
	static := []NameServer{{Address: "198.51.100.53", SourceAddress: "auto"}}
	if err := r.Prepare(static, routerDefault); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if !slices.Equal(seen, []string{"198.51.100.53"}) {
		t.Fatalf("watcher after Prepare = %v, want %v", seen, []string{"198.51.100.53"})
	}
	if _, err := os.Stat(outFile); !os.IsNotExist(err) {
		t.Fatalf("Prepare created %s: %v", outFile, err)
	}

	// Configure with no static servers selects none and never writes outFile.
	if err := r.Configure(outFile, nil, routerDefault); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if len(r.Servers()) != 0 {
		t.Fatalf("servers without static or lease = %v, want none", r.Servers())
	}
	if len(r.Snapshot().Records) != 0 {
		t.Fatalf("records without leases = %+v, want none", r.Snapshot().Records)
	}
	if _, err := os.Stat(outFile); !os.IsNotExist(err) {
		t.Fatalf("Configure created %s on appliance: %v", outFile, err)
	}

	// A dynamically learned lease feeds watchers in memory and still writes no file.
	learned := []string{"192.0.2.53"}
	if err := r.SetLease(routerTestDHCPv4.Source("eth0", "0"), learned, UntilWithdrawn); err != nil {
		t.Fatalf("SetLease: %v", err)
	}
	if !slices.Equal(seen, learned) {
		t.Fatalf("watcher after SetLease = %v, want %v", seen, learned)
	}
	if _, err := os.Stat(outFile); !os.IsNotExist(err) {
		t.Fatalf("SetLease created %s on appliance: %v", outFile, err)
	}
}

// TestApplianceExtractSystemConfigDefaultsNoResolvConf verifies that
// ExtractSystemConfig defaults ResolvConfPath to empty on the appliance build.
//
// VALIDATES: plan/records/ruling-appliance-no-resolv-conf.md -- no default
// resolv.conf path on the appliance.
// PREVENTS: appliance builds defaulting to writing resolv.conf.
func TestApplianceExtractSystemConfigDefaultsNoResolvConf(t *testing.T) {
	sc := ExtractSystemConfig(config.NewTree())
	if sc.ResolvConfPath != "" {
		t.Fatalf("ExtractSystemConfig default ResolvConfPath = %q, want empty", sc.ResolvConfPath)
	}
}
