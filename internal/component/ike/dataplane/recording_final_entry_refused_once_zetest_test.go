//go:build zetest

package dataplane

import (
	"errors"
	"net"
	"testing"
)

// VALIDATES: the recording-final-entry-refused-once backend refuses the first install of
// each inbound node-wide final entry, one for each address family, and records the second.
// Every other final entry goes in at the first install, and so does an interface's own
// inbound one. An operator entry at order 4242 is refused every time.
// METHOD: load the backend by its registered name, as runEngine does, and install each
// entry twice.
// PREVENTS: a .ci whose recovery comes from a backend that refused nothing, or whose one
// refusal is spent by the other address family.
func TestRecordingFinalEntryRefusedOnceBackendAcceptsTheSecondInstall(t *testing.T) {
	if err := Load("recording-final-entry-refused-once"); err != nil {
		t.Fatalf("load the backend by name: %v", err)
	}
	backend := Get()
	t.Cleanup(func() {
		if err := CloseBackend(); err != nil {
			t.Errorf("close the backend: %v", err)
		}
	})
	anyIPv4 := &net.IPNet{IP: net.IPv4zero.To4(), Mask: net.CIDRMask(0, 32)}
	anyIPv6 := &net.IPNet{IP: net.IPv6zero, Mask: net.CIDRMask(0, 128)}
	finalEntry := func(family *net.IPNet, dir SADir) SPParams {
		return SPParams{Src: family, Dst: family, Dir: dir, Action: SPActionDiscard,
			Priority: PriorityUnmatched, Role: PolicyRoleCatchAll}
	}
	interfaceEntry := finalEntry(anyIPv4, SADirIn)
	interfaceEntry.Role = PolicyRoleInterfaceCatchAll
	interfaceEntry.IfID = 77
	operatorEntry := finalEntry(anyIPv4, SADirOut)
	operatorEntry.Role = PolicyRoleOperator
	operatorEntry.Priority = recordingSPDRefusedPriority

	for _, tc := range []struct {
		name          string
		entry         SPParams
		first, second error
	}{
		{"IPv4 inbound", finalEntry(anyIPv4, SADirIn), errRecordingFinalEntryRefusedOnce, nil},
		{"IPv6 inbound", finalEntry(anyIPv6, SADirIn), errRecordingFinalEntryRefusedOnce, nil},
		{"IPv4 outbound", finalEntry(anyIPv4, SADirOut), nil, nil},
		{"IPv4 forward", finalEntry(anyIPv4, SADirFwd), nil, nil},
		{"interface inbound", interfaceEntry, nil, nil},
		{"operator at order 4242", operatorEntry, errRecordingSPDRefused, errRecordingSPDRefused},
	} {
		if err := backend.InstallPolicy(tc.entry); !errors.Is(err, tc.first) {
			t.Fatalf("%s: the first install answered %v, want %v", tc.name, err, tc.first)
		}
		if err := backend.InstallPolicy(tc.entry); !errors.Is(err, tc.second) {
			t.Fatalf("%s: the second install answered %v, want %v", tc.name, err, tc.second)
		}
	}
	listed, err := backend.ListPolicies()
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 5 {
		t.Fatalf("listed %d policies, want the five the backend accepted: %+v", len(listed), listed)
	}
}
