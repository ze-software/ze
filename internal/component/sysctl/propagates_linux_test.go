// Design: docs/architecture/core-design.md -- the sysctl section, a key whose write the kernel copies
// Related: sysctl.go -- copySource, valueFromBefore, reapplyManaged
// Related: sysctl_propagate_linux_test.go -- the kernel of the first test

//go:build linux

package sysctl

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/slogutil"
)

// VALIDATES: a device key that is set while Ze holds the global switch, and removed after Ze let
// go of the switch, ends at the value the switch has then.
// PREVENTS: a router that goes on forwarding on one device, because the original of that device
// was the copy of Ze's own switch.
// MUTATION: valueFromBefore answering e.original leaves 1 in the device, in both cases.
func TestCopiedValueIsNotGivenBackAsTheOriginal(t *testing.T) {
	const global, device = "net.ipv6.conf.all.forwarding", "net.ipv6.conf.eth0.forwarding"
	for _, atStop := range []bool{false, true} {
		s, kernel := newPropagatingStore(map[string]string{global: "0", device: "0"})
		_, err := s.setDefault(global, "1", "test")
		require.NoError(t, err)
		_, errs := s.applyConfig(map[string]string{device: "1"})
		require.Empty(t, errs)
		if atStop {
			s.restoreAll()
		} else {
			s.clearSourceDefaults("test")
			require.Equal(t, "1", kernel.values[device], "the setting holds it")
			_, errs = s.applyConfig(nil)
			require.Empty(t, errs)
		}
		require.Equal(t, "0", kernel.values[global])
		require.Equal(t, "0", kernel.values[device], "at a stop: %v", atStop)
	}
}

// copyBackend is a kernel that copies a write of source into every key that ends with suffix.
type copyBackend struct {
	*fakeBackend
	source, suffix string
}

func (b copyBackend) write(key, value string) error {
	b.values[key] = value
	if key != b.source {
		return nil
	}
	for name := range b.values {
		if strings.HasSuffix(name, b.suffix) {
			b.values[name] = value
		}
	}
	return nil
}

// VALIDATES: a device keeps the value of its own setting after a write of each global key that
// Linux copies into every device (net/ipv4/devinet.c, net/ipv6/addrconf.c).
// PREVENTS: `ip_forward 1` that turns a device with `forwarding 0` into a router port.
// MUTATION: removing the Propagates of one key in known_linux.go turns its case red, and the one of
// net.ipv4.conf.all.forwarding that of ip_forward too.
func TestDeviceSettingOutlivesEachGlobalWrite(t *testing.T) {
	for global, leaf := range map[string]string{
		"net.ipv4.ip_forward":                           "forwarding",
		"net.ipv4.conf.all.forwarding":                  "forwarding",
		"net.ipv6.conf.all.forwarding":                  "forwarding",
		"net.ipv6.conf.all.disable_ipv6":                "disable_ipv6",
		"net.ipv6.conf.all.ignore_routes_with_linkdown": "ignore_routes_with_linkdown",
		"net.ipv6.conf.all.addr_gen_mode":               "addr_gen_mode",
		"net.ipv6.conf.all.force_forwarding":            "force_forwarding",
	} {
		t.Run(global, func(t *testing.T) {
			device := global[:len("net.ipv4.")] + "conf.eth1." + leaf
			kernel := copyBackend{fakeBackend: newFakeBackend(), source: global, suffix: "." + leaf}
			s := newStore(kernel, slogutil.DiscardLogger())
			_, errs := s.applyConfig(map[string]string{device: "0"})
			require.Empty(t, errs)
			kernel.values[device] = "0"
			_, err := s.setTransient(global, "1")
			require.NoError(t, err)
			require.Equal(t, "0", kernel.values[device])
			require.Equal(t, "1", kernel.values[global])
		})
	}
}

// VALIDATES: a held conf.all.accept_redirects keeps its value after a write of the IPv4 switch,
// which Linux makes set the opposite value there (net/ipv4/devinet.c inet_forward_change).
// PREVENTS: `forwarding 0` that turns ICMP redirects on against the config.
// MUTATION: removing Inverts from the switch in known_linux.go, or from the loop in put.
func TestForwardingSwitchLeavesTheRedirectSetting(t *testing.T) {
	const global, redirects = "net.ipv4.ip_forward", "net.ipv4.conf.all.accept_redirects"
	kernel := copyBackend{fakeBackend: newFakeBackend(), source: global, suffix: ".accept_redirects"}
	kernel.values[redirects] = "1"
	s := newStore(kernel, slogutil.DiscardLogger())
	_, errs := s.applyConfig(map[string]string{redirects: "0"})
	require.Empty(t, errs)
	_, err := s.setTransient(global, "1")
	require.NoError(t, err)
	require.Equal(t, "0", kernel.values[redirects])
}
