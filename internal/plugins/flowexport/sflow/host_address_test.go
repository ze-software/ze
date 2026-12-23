// Design: docs/architecture/flowexport/flow-export-1-counter-export.md -- sFlow agent address advice

package sflow

import (
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/internal/plugins/flowexport"
)

const hostAddressBackendName = "sflow-host-address-test"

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

// VALIDATES: spec-vrf-3-linux-instances AC-20 -- an agent address that only a member of a
// named instance holds is reported as absent from the default one. The member is no
// second routed interface either, so an address on the only one of the default instance
// draws no advice.
// PREVENTS: silence about an agent address no collector of the default instance reaches.
//
// MUTATION: call iface.ListInterfaces in adviseSFlowCollectors.
func TestHostAddressReadersLeaveOutMembers(t *testing.T) {
	loadHostAddressBackend(t)
	outside := agentTestInterface("eth0", "device", "192.0.2.1")
	outside.Index = 1
	member := agentTestInterface("eth1", "device", "203.0.113.1")
	member.Index, member.MasterIndex = 2, 10
	red := iface.InterfaceInfo{Name: "red", Index: 10, Type: "vrf", Alias: vrfnet.OwnedAliasPrefix + "red"}
	hostAddressInterfaces = func() ([]iface.InterfaceInfo, error) {
		return []iface.InterfaceInfo{outside, member, red}, nil
	}

	advise := func(agent string) []string {
		return adviseSFlowCollectors([]flowexport.CollectorConfig{{Name: "c", AgentAddress: agent}})
	}
	const absent = "is not configured on any interface of the default network instance"
	if got := advise("203.0.113.1"); len(got) != 1 || !strings.Contains(got[0], absent) {
		t.Errorf("advice for the address of a member = %q, want one that says it %s", got, absent)
	}
	if got := advise("192.0.2.1"); len(got) != 0 {
		t.Errorf("advice for the only routed address = %q, want none", got)
	}
}
