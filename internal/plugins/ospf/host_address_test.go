// Design: docs/architecture/ospf/ospf-4-component-config.md -- the Router ID an interface address gives

package ospf

import (
	"bytes"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

const hostAddressBackendName = "ospf-host-address-test"

// hostAddressBackend answers one list of interfaces. The methods this test does not reach
// are absent.
type hostAddressBackend struct{ iface.Backend }

func (hostAddressBackend) ListInterfaces() ([]iface.InterfaceInfo, error) {
	return hostAddressInterfaces()
}

func (hostAddressBackend) Close() error { return nil }

// hostAddressInterfaces is what the backend answers. A test sets it before it reads.
var hostAddressInterfaces func() ([]iface.InterfaceInfo, error)

var registerHostAddressBackend = sync.OnceValue(func() error {
	return iface.RegisterBackend(hostAddressBackendName, func() (iface.Backend, error) {
		return hostAddressBackend{}, nil
	})
})

// loadHostAddressBackend makes the fake the interface backend until the test ends. The
// backend is global, so a test that calls this MUST NOT run in parallel.
func loadHostAddressBackend(t *testing.T) {
	t.Helper()
	if err := registerHostAddressBackend(); err != nil {
		t.Fatal(err)
	}
	previous := iface.ActiveBackendName()
	if err := iface.LoadBackend(hostAddressBackendName); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := iface.CloseBackend(); err != nil {
			t.Error(err)
		}
		if previous == "" {
			return
		}
		if err := iface.LoadBackend(previous); err != nil {
			t.Error(err)
		}
	})
}

// VALIDATES: spec-vrf-3-linux-instances AC-20 -- the Router ID comes from no address of a
// named instance, although each is higher than the one it takes. A list that cannot be
// read gives no Router ID, as before, and one line in the log with the cause and a fix.
// PREVENTS: a Router ID that changes when an interface joins `red`.
//
// MUTATION: call iface.ListInterfaces in systemRouterIDSource.Interfaces, or take the log
// line out of deriveRouterID.
func TestHostAddressReadersLeaveOutMembers(t *testing.T) {
	loadHostAddressBackend(t)
	holds := func(address string) []iface.AddrInfo {
		return []iface.AddrInfo{{Address: address, PrefixLength: 24, Family: "ipv4"}}
	}
	hostAddressInterfaces = func() ([]iface.InterfaceInfo, error) {
		return []iface.InterfaceInfo{
			{Name: "eth0", Index: 1, Type: "device", Addresses: holds("192.0.2.1")},
			{Name: "eth1", Index: 2, Type: "device", MasterIndex: 10, Addresses: holds("203.0.113.1")},
			{Name: "red", Index: 10, Type: "vrf", Alias: vrfnet.OwnedAliasPrefix + "red", Addresses: holds("203.0.113.2")},
		}, nil
	}
	if id, ok := deriveRouterID(systemRouterIDSource{}); !ok || id.String() != "192.0.2.1" {
		t.Errorf("router-id = %s, found %v, want 192.0.2.1", id, ok)
	}

	previous := loggerPtr.Load()
	t.Cleanup(func() { loggerPtr.Store(previous) })
	var out bytes.Buffer
	loggerPtr.Store(slog.New(slog.NewTextHandler(&out, nil)))
	hostAddressInterfaces = func() ([]iface.InterfaceInfo, error) { return nil, errors.New("no answer") }
	if id, ok := deriveRouterID(systemRouterIDSource{}); ok {
		t.Errorf("a list that cannot be read gives router-id %s", id)
	}
	line := out.String()
	if strings.Count(line, "level=WARN") != 1 || !strings.Contains(line, "no answer") || !strings.Contains(line, "fix=") {
		t.Errorf("the log has %q, want one warning with the cause and a fix", line)
	}
}

// VALIDATES: a router whose interfaces cannot be listed has the doctor finding that its
// router-id is missing, and the log line carries the code of that finding.
// PREVENTS: a log line whose code no check reports.
// MUTATION: take the code out of the log line of deriveRouterID, or the router-id finding out
// of ospfConfigDiagnostics.
func TestUnlistedInterfacesAreReportedAsAMissingRouterID(t *testing.T) {
	loadHostAddressBackend(t)
	hostAddressInterfaces = func() ([]iface.InterfaceInfo, error) { return nil, errors.New("no answer") }
	previous := loggerPtr.Load()
	t.Cleanup(func() { loggerPtr.Store(previous) })
	var out bytes.Buffer
	loggerPtr.Store(slog.New(slog.NewTextHandler(&out, nil)))

	cfg, err := parseOSPFConfig(ospfSec(`{"ospf":{"areas":{"area":{"0":{"area-id":"0"}}}}}`), systemRouterIDSource{})
	if err != nil {
		t.Fatalf("parseOSPFConfig: %v", err)
	}
	if codes := diagCodes(cfg); !slices.Contains(codes, codeOSPFRouterIDMissing) {
		t.Errorf("findings = %v, want %s", codes, codeOSPFRouterIDMissing)
	}
	if !strings.Contains(out.String(), "code="+codeOSPFRouterIDMissing) {
		t.Errorf("the log has %q, want the code %s", out.String(), codeOSPFRouterIDMissing)
	}
}
