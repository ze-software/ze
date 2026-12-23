// Design: docs/architecture/core-design.md -- the sysctl section, a write that fails or repeats
// Related: write.go -- put, takeBack
// Related: sysctl.go -- clearProfileDefaults, clearSourceDefaults
// Related: register_test.go -- failingEmitBus, which delivers the events
// Related: config_apply_test.go -- the kernel of these tests

package sysctl

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// VALIDATES: a source that clears its defaults keeps each value that it names as next, with no
// write. The other one gets its value from before Ze.
// PREVENTS: a firewall option that is off for a moment at each commit.
// MUTATION: dropping ev.Next in the handler of the event, or the `kept` check in
// clearSourceDefaults, writes 0 to the cookies.
func TestNextDefaultsOfASourceKeepTheirValue(t *testing.T) {
	const cookies, martians, source = "net.ipv4.tcp_syncookies", "net.ipv4.conf.all.log_martians", "firewall:global-options"
	kernel, bus := newApplyBackend(), newFailingEmitBus("", nil)
	s := newStore(kernel, slogutil.DiscardLogger())
	for _, unsubscribe := range subscribeSysctlEvents(bus, s, nil, slogutil.DiscardLogger()) {
		t.Cleanup(unsubscribe)
	}
	send := func(event, payload string) { bus.deliver(sysctlevents.Namespace, event, payload) }
	send(sysctlevents.EventDefault, `{"key":"`+cookies+`","value":"1","source":"`+source+`"}`)
	send(sysctlevents.EventDefault, `{"key":"`+martians+`","value":"1","source":"`+source+`"}`)
	require.Equal(t, []string{cookies + "=1", martians + "=1"}, kernel.writes)
	kernel.writes = nil

	send(sysctlevents.EventClearSourceDefaults, `{"source":"`+source+`","next":["`+cookies+`"]}`)
	send(sysctlevents.EventDefault, `{"key":"`+cookies+`","value":"1","source":"`+source+`"}`)
	require.Equal(t, []string{martians + "=0"}, kernel.writes)

	send(sysctlevents.EventClearSourceDefaults, `{"source":"`+source+`"}`)
	require.Equal(t, []string{martians + "=0", cookies + "=0"}, kernel.writes)
}

// VALIDATES: the clear event of eth0 leaves the profile of its VLAN eth0.100 alone.
// PREVENTS: a VLAN that loses its values at the commit of its parent.
// MUTATION: a test of the key for ".conf."+ifaceName+"." in clearProfileDefaults writes both.
func TestClearedProfilesOfAParentLeaveItsVLAN(t *testing.T) {
	const parent, vlan = "net.ipv4.conf.eth0.forwarding", "net.ipv4.conf.eth0.100.forwarding"
	kernel := newApplyBackend()
	s := newStore(kernel, slogutil.DiscardLogger())
	for _, key := range []string{parent, vlan} {
		_, err := s.setDefault(key, "1", "profile:router")
		require.NoError(t, err)
	}
	kernel.writes = nil

	s.clearProfileDefaults("eth0")
	require.Equal(t, []string{parent + "=0"}, kernel.writes)
}

// halfKernel stores a refused value before it says no, as do_proc_vec of Linux v7.3 stores the
// numbers that come before the refused one.
type halfKernel struct{ *applyBackend }

func (k halfKernel) write(key, value string) error {
	if k.refused[key+"="+value] {
		k.values[key] = value
		return fmt.Errorf("sysctl write %s=%s: %w", key, value, errTestSysctlWrite)
	}
	return k.applyBackend.write(key, value)
}

// VALIDATES: a commit whose value the kernel refuses half way leaves the value from before in the
// kernel, and says how to remove the setting.
// PREVENTS: TCP buffers that no config asks for, after a commit that was refused.
// MUTATION: removing the call of takeBack in put leaves the refused value.
func TestRefusedNumbersAreTakenBack(t *testing.T) {
	const key, before, refused = "net.ipv4.tcp_rmem", "4096 131072 6291456", "8192 87380 0"
	kernel := halfKernel{newApplyBackend()}
	kernel.values[key] = before
	kernel.refused[key+"="+refused] = true
	s := newStore(kernel, slogutil.DiscardLogger())
	_, errs := s.applyConfig(map[string]string{key: refused})
	require.Len(t, errs, 1)
	require.ErrorIs(t, errs[0], errTestSysctlWrite)
	require.ErrorContains(t, errs[0], "fix: "+deleteSettingFix(key))
	require.Equal(t, before, kernel.values[key])
	s.restoreAll()
	require.Equal(t, before, kernel.values[key])
}

// VALIDATES: an interface keeps each profile value that the next set has too, with no write. A
// key that the next set does not have gets its value from before Ze at once. The other one gets
// it at a clean stop.
// PREVENTS: an interface that does not forward for a moment at each commit.
// MUTATION: removing the `kept` check in clearProfileDefaults writes 0 to the forwarding key.
func TestNextProfileSetKeepsWhatItSetsAgain(t *testing.T) {
	const forwarding, filter = "net.ipv4.conf.eth0.forwarding", "net.ipv4.conf.eth0.rp_filter"
	kernel := newApplyBackend()
	s := newStore(kernel, slogutil.DiscardLogger())
	for _, key := range []string{forwarding, filter} {
		_, err := s.setDefault(key, "1", "profile:router")
		require.NoError(t, err)
	}
	kernel.writes = nil

	s.clearProfileDefaults("eth0", forwarding)
	_, err := s.setDefault(forwarding, "1", "profile:edge")
	require.NoError(t, err)
	require.Equal(t, []string{filter + "=0"}, kernel.writes)

	s.restoreAll()
	require.Equal(t, "0", kernel.values[forwarding])
}
