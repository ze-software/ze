// Design: docs/features/interfaces.md -- Sysctl application for interfaces
// Related: config_sysctl.go -- applyDeviceSysctls, applyUnitSysctls, applySysctlProfiles
// Related: config_test.go -- testEventBus, fakeBackend

package iface

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
)

// useSysctlBus gives the component a bus that records what it sends, until the test ends.
func useSysctlBus(t *testing.T) *testEventBus {
	t.Helper()
	previous, bus := GetEventBus(), &testEventBus{}
	SetEventBus(bus)
	t.Cleanup(func() { SetEventBus(previous) })
	return bus
}

// useEdgeProfile registers a profile that turns forwarding on and sets the reverse path filter.
func useEdgeProfile(t *testing.T) {
	t.Helper()
	const name = "test-edge"
	sysctlreg.RegisterProfile(sysctlreg.ProfileDef{Name: name, Settings: []sysctlreg.ProfileSetting{
		{Key: "net.ipv4.conf.<iface>.forwarding", Value: "1"}, {Key: "net.ipv4.conf.<iface>.rp_filter", Value: "2"},
	}})
	t.Cleanup(func() { sysctlreg.DeregisterProfile(name) })
}

// sysctlEvents returns the sysctl events of bus, without the one of the IPv6 forwarding switch
// that comes with each apply of a config where no unit forwards IPv6.
func sysctlEvents(bus *testEventBus) []testEmission {
	switchOff := testEmission{sysctlevents.Namespace, sysctlevents.EventClearSourceDefaults, `{"source":"` + sourceIPv6Forwarding + `"}`}
	var sent []testEmission
	for _, emission := range bus.emissions {
		if emission.namespace == sysctlevents.Namespace && emission != switchOff {
			sent = append(sent, emission)
		}
	}
	return sent
}

func sysctlDefaultEvent(key, value, source string) testEmission {
	return testEmission{sysctlevents.Namespace, sysctlevents.EventDefault, `{"key":"` + key + `","value":"` + value + `","source":"` + source + `"}`}
}

// VALIDATES: a unit that says forwarding false while its profile says 1 sends the 0 alone, at each
// commit. The clear event names the keys of the leaves too.
// PREVENTS: a forwarding key that goes to 0 and back to 1 at each commit.
// MUTATION: removing the delete from settings in applySysctlProfiles sends the 1 of the profile.
// Removing the append of a leaf to next there turns "another key" red.
func TestLeafWinsOverTheProfileOfItsUnit(t *testing.T) {
	useEdgeProfile(t)
	off := false
	for name, tt := range map[string]struct {
		unit unitEntry
		want []testEmission
	}{
		"same key": {
			unit: unitEntry{IPv4: &ipv4Settings{Forwarding: &off}, SysctlProfiles: []string{"test-edge"}},
			want: []testEmission{
				{sysctlevents.Namespace, sysctlevents.EventClearProfileDefaults, `{"interface":"eth0","next":["net.ipv4.conf.eth0.forwarding","net.ipv4.conf.eth0.rp_filter"]}`},
				sysctlDefaultEvent("net.ipv4.conf.eth0.rp_filter", "2", "profile:test-edge"),
				sysctlDefaultEvent("net.ipv4.conf.eth0.forwarding", "0", "interface:eth0"),
			},
		},
		"another key": {
			unit: unitEntry{IPv4: &ipv4Settings{ArpFilter: &off}, SysctlProfiles: []string{"test-edge"}},
			want: []testEmission{
				{sysctlevents.Namespace, sysctlevents.EventClearProfileDefaults, `{"interface":"eth0","next":["net.ipv4.conf.eth0.forwarding","net.ipv4.conf.eth0.rp_filter","net.ipv4.conf.eth0.arp_filter"]}`},
				sysctlDefaultEvent("net.ipv4.conf.eth0.forwarding", "1", "profile:test-edge"),
				sysctlDefaultEvent("net.ipv4.conf.eth0.rp_filter", "2", "profile:test-edge"),
				sysctlDefaultEvent("net.ipv4.conf.eth0.arp_filter", "0", "interface:eth0"),
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			bus := useSysctlBus(t)
			units := []unitEntry{tt.unit}
			applyDeviceSysctls("eth0", units, units)
			require.Equal(t, tt.want, bus.emissions)
		})
	}
}

// VALIDATES: a commit that takes the last profile, a leaf, a unit or an interface out sends the
// clear event for its device, which names only what stays. A commit that changes nothing sends
// each value once and no clear for a leaf.
// PREVENTS: a value in the kernel that the config does not name any more, and a value that two
// units of one device set in turn.
// MUTATION: counting only the new profiles in applyDeviceSysctls turns "last profile" and
// "interface with a profile" red. Removing the call of clearLeafDefaults turns the leaf cases and
// "unit off" red. Starting applyUnitSysctls from units alone turns the interface cases red.
// Sending a leaf for each unit turns "two units" red.
func TestCommitWithdrawsWhatTheConfigNoLongerNames(t *testing.T) {
	useEdgeProfile(t)
	const forwarding = "net.ipv4.conf.lan0.forwarding"
	clearProfiles := testEmission{sysctlevents.Namespace, sysctlevents.EventClearProfileDefaults, `{"interface":"lan0"}`}
	clearLeaves := testEmission{sysctlevents.Namespace, sysctlevents.EventClearSourceDefaults, `{"source":"interface:lan0"}`}
	lan := func(units string) string { return `{"interface":{"dummy":{"lan0":{"unit":{` + units + `}}}}}` }
	const none = `{"interface":{"dummy":{"wan0":{"unit":{"0":{}}}}}}`
	twoUnits := lan(`"a":{"ipv4":{"forwarding":"true"}},"b":{"ipv4":{"forwarding":"false"}}`)

	for name, tt := range map[string]struct {
		before, after string
		want          []testEmission
	}{
		"last profile": {lan(`"0":{"sysctl-profile":["test-edge"]}`), lan(`"0":{}`), []testEmission{clearProfiles}},
		"last leaf":    {lan(`"0":{"ipv4":{"forwarding":"true"}}`), lan(`"0":{}`), []testEmission{clearLeaves}},
		"one leaf of two": {
			lan(`"0":{"ipv4":{"forwarding":"true","arp-filter":"true"}}`), lan(`"0":{"ipv4":{"forwarding":"true"}}`),
			[]testEmission{
				{sysctlevents.Namespace, sysctlevents.EventClearSourceDefaults, `{"source":"interface:lan0","next":["` + forwarding + `"]}`},
				sysctlDefaultEvent(forwarding, "1", "interface:lan0"),
			},
		},
		"unit off": {
			lan(`"0":{"ipv4":{"forwarding":"true"}}`), lan(`"0":{"disable":"true","ipv4":{"forwarding":"true"}}`),
			[]testEmission{clearLeaves},
		},
		"interface with a leaf":    {lan(`"0":{"ipv4":{"forwarding":"true"}}`), none, []testEmission{clearLeaves}},
		"interface with a profile": {lan(`"0":{"sysctl-profile":["test-edge"]}`), none, []testEmission{clearProfiles}},
		"two units":                {twoUnits, twoUnits, []testEmission{sysctlDefaultEvent(forwarding, "0", "interface:lan0")}},
	} {
		t.Run(name, func(t *testing.T) {
			bus, backend := useSysctlBus(t), &fakeBackend{ifaces: map[string]fakeIface{}}
			before := mustParseIfaceJSON(t, tt.before)
			require.Empty(t, applyConfig(before, nil, backend))
			bus.emissions = nil
			require.Empty(t, applyConfig(mustParseIfaceJSON(t, tt.after), before, backend))
			require.Equal(t, tt.want, sysctlEvents(bus))
		})
	}
}

// VALIDATES: a commit that fails after it withdrew a value sends the value of the running config
// again.
// PREVENTS: a refused commit that stops the forwarding of the running config.
// MUTATION: removing applyUnitSysctls from the undo in applyConfigPass.
func TestFailedCommitSendsTheRunningSysctls(t *testing.T) {
	bus, backend := useSysctlBus(t), &fakeBackend{ifaces: map[string]fakeIface{}}
	running := mustParseIfaceJSON(t, `{"interface":{"dummy":{"lan0":{"unit":{"0":{"ipv4":{"forwarding":"true"}}}}}}}`)
	require.Empty(t, applyConfig(running, nil, backend))
	bus.emissions = nil

	backend.addAddressErr = map[string]error{addressErrKey("lan0", "192.0.2.1/24"): errors.New("address failed")}
	refused := mustParseIfaceJSON(t, `{"interface":{"dummy":{"lan0":{"unit":{"0":{"ipv4":{"address":["192.0.2.1/24"]}}}}}}}`)
	require.NotEmpty(t, applyConfig(refused, running, backend))
	require.Equal(t, []testEmission{
		{sysctlevents.Namespace, sysctlevents.EventClearSourceDefaults, `{"source":"interface:lan0"}`},
		sysctlDefaultEvent("net.ipv4.conf.lan0.forwarding", "1", "interface:lan0"),
	}, sysctlEvents(bus))
}
