// Design: docs/features/interfaces.md -- Sysctl application for interfaces
// Related: config_sysctl.go -- applySysctlProfiles
// Related: config_test.go -- testEventBus

package iface

import (
	"testing"

	"github.com/stretchr/testify/require"

	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
)

// VALIDATES: the clear event names every key that comes after it, and each key comes once, with
// the value and the name of the last profile that has it.
// PREVENTS: an interface whose forwarding stops at each commit, between the clear and the values,
// or between two profiles that differ.
// MUTATION: removing Next from the clear payload, or emitting inside the loop over the profiles.
func TestProfilesNameTheKeysThatComeNext(t *testing.T) {
	for name, settings := range map[string][]sysctlreg.ProfileSetting{
		"test-next-first":  {{Key: "net.ipv4.conf.<iface>.forwarding", Value: "1"}, {Key: "net.ipv4.conf.<iface>.rp_filter", Value: "0"}},
		"test-next-second": {{Key: "net.ipv4.conf.<iface>.rp_filter", Value: "2"}},
	} {
		sysctlreg.RegisterProfile(sysctlreg.ProfileDef{Name: name, Settings: settings})
		t.Cleanup(func() { sysctlreg.DeregisterProfile(name) })
	}
	previous, bus := GetEventBus(), &testEventBus{}
	SetEventBus(bus)
	t.Cleanup(func() { SetEventBus(previous) })

	applySysctlProfiles("eth0", []string{"test-next-first", "test-next-second"})
	require.Equal(t, []testEmission{
		{sysctlevents.Namespace, sysctlevents.EventClearProfileDefaults, `{"interface":"eth0","next":["net.ipv4.conf.eth0.forwarding","net.ipv4.conf.eth0.rp_filter"]}`},
		{sysctlevents.Namespace, sysctlevents.EventDefault, `{"key":"net.ipv4.conf.eth0.forwarding","value":"1","source":"profile:test-next-first"}`},
		{sysctlevents.Namespace, sysctlevents.EventDefault, `{"key":"net.ipv4.conf.eth0.rp_filter","value":"2","source":"profile:test-next-second"}`},
	}, bus.emissions)
}
