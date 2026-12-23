// Design: docs/architecture/core-design.md -- the sysctl section, a kernel value with two names
// Related: names.go -- oneNameEach, goesBefore, refuseTwoNames
// Related: write.go -- put, clearedDevices, fillDevices
// Related: config_apply_test.go -- the config of these tests

//go:build linux

package sysctl

import (
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/slogutil"
	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
)

// VALIDATES: the two names of the time between two cleanups of the IPv6 route cache are one value
// in two units (net/ipv6/route.c of v7.3), so a commit with both is refused, also with one number.
// PREVENTS: half a second that is read as 0 seconds and given back as 0.
// MUTATION: removing SameAs from net.ipv6.route.gc_min_interval turns both lines red, and removing
// OtherUnit the second one.
func TestRouteCleanupTimeHasTwoNames(t *testing.T) {
	const seconds, milliseconds = "net.ipv6.route.gc_min_interval", "net.ipv6.route.gc_min_interval_ms"
	require.Equal(t, milliseconds, sysctlreg.Canonical(seconds))
	refusal := verifySysctlConfig(sectionsOf(t, settingsTree(map[string]string{seconds: "1", milliseconds: "1"}, "")))
	require.ErrorContains(t, refusal, "set the same kernel value")
}

const (
	ipv4AllForward = "net.ipv4.conf.all.forwarding"
	ipv4Redirects  = "net.ipv4.conf.all.accept_redirects"
	eth0RPFilter   = "net.ipv4.conf.eth0.rp_filter"
	ipv6Eth1       = "net.ipv6.conf.eth1.force_forwarding"
	reachable      = "net.ipv4.neigh.eth0.base_reachable_time"
	reachableMS    = "net.ipv4.neigh.eth0.base_reachable_time_ms"
)

// routerKernel models the forwarding keys of Linux v7.3, and records each write under the name
// that was used:
//   - ip_forward is another name of net.ipv4.conf.all.forwarding. A change of it goes into every
//     device, and the opposite into accept_redirects (net/ipv4/devinet.c devinet_sysctl_forward);
//   - base_reachable_time is base_reachable_time_ms in seconds (neigh_proc_base_reachable_time, under net/core);
//   - the IPv6 switches are those of forceKernel;
//   - a key that is not in values does not exist.
type routerKernel struct {
	forceKernel
	writes  []string
	refused map[string]bool
}

func newRouterKernel(values map[string]string) *routerKernel {
	kernel := &routerKernel{forceKernel: forceKernel{newFakeBackend()}, refused: map[string]bool{}}
	maps.Copy(kernel.values, values)
	return kernel
}

func (k *routerKernel) read(key string) (string, error) {
	name := key
	switch key {
	case forwardKey:
		name = ipv4AllForward
	case reachable:
		name = reachableMS
	}
	value, found := k.values[name]
	if !found {
		return "", fmt.Errorf("sysctl read %s: %w", key, fs.ErrNotExist)
	}
	if key != reachable {
		return value, nil
	}
	milliseconds, err := strconv.Atoi(value)
	return strconv.Itoa(milliseconds / 1000), err
}

func (k *routerKernel) write(key, value string) error {
	before, err := k.read(key)
	if err != nil {
		return err
	}
	if k.refused[key+"="+value] {
		return fmt.Errorf("sysctl write %s=%s: %w", key, value, errTestSysctlWrite)
	}
	k.writes = append(k.writes, key+"="+value)
	switch key {
	case reachable:
		k.values[reachableMS] = value + "000"
	case forwardKey, ipv4AllForward:
		if before == value {
			return nil
		}
		for name := range k.values {
			if strings.HasPrefix(name, "net.ipv4.conf.") && strings.HasSuffix(name, ".forwarding") {
				k.values[name] = value
			}
		}
		if _, found := k.values[ipv4Redirects]; found {
			k.values[ipv4Redirects] = invert(value)
		}
	default:
		return k.forceKernel.write(key, value)
	}
	return nil
}

// stops returns the writes of 0 to a key that forwards packets. After one of them the router
// forwards nothing until the next write, whatever the values are at the end.
func (k *routerKernel) stops() []string {
	var stops []string
	for _, write := range k.writes {
		key, value, _ := strings.Cut(write, "=")
		if value == "0" && strings.Contains(key, "forward") {
			stops = append(stops, write)
		}
	}
	return stops
}

func setTestDefault(t *testing.T, s *store, key, value, source string) {
	t.Helper()
	_, err := s.setDefault(key, value, source)
	require.NoError(t, err)
}

func setTestConfig(t *testing.T, s *store, settings map[string]string) {
	t.Helper()
	_, errs := s.applyConfig(settings)
	require.Empty(t, errs)
}

// VALIDATES: IPv4 forwarding stays on, with no write of 0, when a commit removes ip_forward and
// the forwarding table still asks for conf.all.forwarding, and in the other order. The value from
// before Ze comes back at a clean stop.
// PREVENTS: a router that stops to forward at a commit, because the store gave the original of
// one name back while it held the other name.
// MUTATION: removing SameAs from ip_forward in known_linux.go turns both red at stops.
func TestForwardingStaysWhileOneOfItsNamesIsHeld(t *testing.T) {
	const source = "fib-kernel"
	setting := func(t *testing.T, s *store) {
		_, errs := s.applyConfigAtStart(map[string]string{forwardKey: "1"})
		require.Empty(t, errs)
	}
	plugin := func(t *testing.T, s *store) { setTestDefault(t, s, ipv4AllForward, "1", source) }
	for name, steps := range map[string][]func(t *testing.T, s *store){
		"the setting goes": {setting, plugin, func(t *testing.T, s *store) { setTestConfig(t, s, nil) }},
		"the default goes": {plugin, setting, func(_ *testing.T, s *store) { s.clearSourceDefaults(source) }},
	} {
		t.Run(name, func(t *testing.T) {
			kernel := newRouterKernel(map[string]string{ipv4AllForward: "0", eth0Forward: "0"})
			s := newStore(kernel, slogutil.DiscardLogger())
			for _, step := range steps {
				step(t, s)
			}
			require.Empty(t, kernel.stops())
			require.Equal(t, "1", kernel.values[ipv4AllForward])
			require.Equal(t, "1", kernel.values[eth0Forward])

			s.restoreAll()
			require.Equal(t, "0", kernel.values[ipv4AllForward], "the value from before Ze")
		})
	}
}

// VALIDATES: a default, and a value of `set sysctl`, under one name do not override the setting
// under the other. The default takes effect when the setting goes.
// PREVENTS: `ip_forward 0` in the config of a router that forwards.
// MUTATION: `key := name` in getOrCreate writes 1.
func TestSettingWinsUnderBothNames(t *testing.T) {
	kernel := newRouterKernel(map[string]string{ipv4AllForward: "1"})
	s := newStore(kernel, slogutil.DiscardLogger())
	_, errs := s.applyConfigAtStart(map[string]string{forwardKey: "0"})
	require.Empty(t, errs)
	payload, err := s.setDefault(ipv4AllForward, "1", "fib-kernel")
	require.NoError(t, err)
	require.Empty(t, payload)
	_, err = s.setTransient(ipv4AllForward, "1")
	require.ErrorContains(t, err, forwardKey)
	require.Equal(t, []string{forwardKey + "=0"}, kernel.writes)

	setTestConfig(t, s, nil)
	require.Equal(t, "1", kernel.values[ipv4AllForward])
}

// VALIDATES: a neighbor time that Ze set in seconds gets its value from before Ze back with its
// milliseconds.
// PREVENTS: an original that was read in seconds, and gives 30000 back for 30500.
// MUTATION: removing SameAs in registerNeighborNames.
func TestNeighborTimeKeepsItsMilliseconds(t *testing.T) {
	kernel := newRouterKernel(map[string]string{reachableMS: "30500"})
	s := newStore(kernel, slogutil.DiscardLogger())
	setTestConfig(t, s, map[string]string{reachable: "40"})
	require.Equal(t, "40000", kernel.values[reachableMS])
	setTestConfig(t, s, nil)
	require.Equal(t, "30500", kernel.values[reachableMS])
}

// VALIDATES: a commit with two values for one kernel value is refused with both names and the
// command that solves it, in the settings and in a profile. Two equal values are accepted.
// PREVENTS: a setting that Ze accepts and that never takes effect.
// MUTATION: `return nil` in place of the call of refuseTwoNames in verifySettingList. The equal
// pair is refused without the call of equalSettings in oneNameEach.
func TestCommitRefusesTwoValuesForOneKernelValue(t *testing.T) {
	refusal := verifySysctlConfig(sectionsOf(t, settingsTree(map[string]string{forwardKey: "1", ipv4AllForward: "0"}, "")))
	require.ErrorContains(t, refusal, forwardKey+" 1")
	require.ErrorContains(t, refusal, ipv4AllForward+" 0")
	require.ErrorContains(t, refusal, "fix: "+deleteSettingFix(ipv4AllForward))

	require.NoError(t, verifySysctlConfig(sectionsOf(t, settingsTree(map[string]string{forwardKey: "0x1", ipv4AllForward: "1"}, ""))))

	profile := map[string]any{configRoot: map[string]any{"profile": map[string]any{
		"slow": map[string]any{"setting": settingList(map[string]string{reachable: "40", reachableMS: "30000"})},
	}}}
	require.ErrorContains(t, verifySysctlConfig(sectionsOf(t, profile)), "fix: "+deleteProfileSettingFix("slow", reachable))
}

// VALIDATES: a start with two values for one kernel value takes the one that the page names and
// reports the other. A commit that keeps both is accepted, and one that removes the other ends
// the report.
// PREVENTS: a saved config that stops the boot, or a router that does not forward after it.
// MUTATION: removing the comparison with 0 in goesBefore turns "zero" red, the one of the validity
// "refused", and the last line "canonical". Removing the call of noteUnused refuses the first commit.
func TestStartTakesOneOfTwoValues(t *testing.T) {
	for _, tt := range []struct{ name, short, long, used, unused string }{
		{name: "zero", short: "1", long: "0", used: "1", unused: ipv4AllForward},
		{name: "refused", short: "1", long: refusedValue, used: "1", unused: ipv4AllForward},
		{name: "canonical", short: "2", long: "1", used: "1", unused: forwardKey},
	} {
		t.Run(tt.name, func(t *testing.T) {
			kernel, logs := newRouterKernel(map[string]string{ipv4AllForward: "0", applyKeyBacklog: "128"}), &syncBuffer{}
			log := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
			applier := newConfigApplier(newStore(kernel, log), func() {}, func([]string) {})
			both := map[string]string{forwardKey: tt.short, ipv4AllForward: tt.long}
			require.NoError(t, applier.configure(sectionsOf(t, settingsTree(both, ""))))
			applier.store.allStarted()
			require.Equal(t, tt.used, kernel.values[ipv4AllForward])
			require.Equal(t, 1, warningCount(logs))
			require.Contains(t, logs.String(), deleteSettingFix(tt.unused))

			both[applyKeyBacklog] = "4096"
			require.NoError(t, reloadTo(t, applier, both))
			require.Equal(t, "4096", kernel.values[applyKeyBacklog])
			require.Equal(t, 1, warningCount(logs), "it is told once")

			delete(both, tt.unused)
			require.NoError(t, reloadTo(t, applier, both))
			require.Equal(t, tt.used, kernel.values[ipv4AllForward])
			require.Empty(t, applier.store.told)
			require.Empty(t, kernel.stops())
		})
	}
}

// forcedKernel is a router that a former Ze left: forced forwarding on, and off for eth0.
func forcedKernel() *routerKernel {
	return newRouterKernel(map[string]string{ipv6Forward: "0", ipv6Force: "1", ipv6Eth0: "0", ipv6Eth1: "1"})
}

// VALIDATES: a start, a commit and a clean stop write nothing when the kernel has the values.
// PREVENTS: a restart of Ze that stops forced IPv6 forwarding for a moment: Linux clears the
// force_forwarding of every device at each write of 0 to all.forwarding, also when it was 0.
// MUTATION: removing the sameValue check in put turns all three red.
func TestNothingIsWrittenWhenTheKernelHasTheValue(t *testing.T) {
	settings := map[string]string{ipv6Forward: "0", ipv6Force: "1", ipv6Eth0: "0"}
	kernel := forcedKernel()
	s := newStore(kernel, slogutil.DiscardLogger())
	_, errs := s.applyConfigAtStart(settings)
	require.Empty(t, errs)
	require.Empty(t, kernel.writes, "start")
	s.restoreAll()
	require.Empty(t, kernel.writes, "stop")

	s = newStore(kernel, slogutil.DiscardLogger())
	setTestConfig(t, s, map[string]string{ipv6Force: "1", ipv6Eth0: "0"})
	setTestConfig(t, s, settings)
	require.Empty(t, kernel.writes, "commit")
	require.Equal(t, forcedKernel().values, kernel.values)
}

// VALIDATES: a start repairs a device that has 0 beside `all.force_forwarding 1`, through the key
// of that device alone. The device that the config holds at 0 keeps it.
// PREVENTS: a device that never forwards again, and a repair that stops the other devices.
// MUTATION: removing the fillDevices loop of applyConfigLayer writes nothing; removing the
// held check in fillDevices writes eth0 too.
func TestStartRepairsADeviceThatLostForcedForwarding(t *testing.T) {
	kernel := forcedKernel()
	kernel.values[ipv6Eth1] = "0"
	s := newStore(kernel, slogutil.DiscardLogger())
	_, errs := s.applyConfigAtStart(map[string]string{ipv6Forward: "0", ipv6Force: "1", ipv6Eth0: "0"})
	require.Empty(t, errs)
	require.Equal(t, []string{ipv6Eth1 + "=1"}, kernel.writes)
}

// VALIDATES: a commit that goes from forced forwarding to the switch turns the switch on first.
// PREVENTS: a moment between the two writes in which neither is on.
// MUTATION: removing the rank 0 of sortForSettle turns the order round.
func TestSwitchComesOnBeforeTheForceGoes(t *testing.T) {
	kernel := forcedKernel()
	s := newStore(kernel, slogutil.DiscardLogger())
	setTestConfig(t, s, map[string]string{ipv6Forward: "0", ipv6Force: "1"})
	kernel.writes = nil // The device that had 0 was repaired.
	setTestConfig(t, s, map[string]string{ipv6Forward: "1", ipv6Force: "0"})
	require.Equal(t, []string{ipv6Forward + "=1", ipv6Force + "=0"}, kernel.writes)
}

// VALIDATES: when Ze gives the switch back at 0, a device that somebody forced by hand stays
// forced, with no write to the `all` key.
// PREVENTS: a device that stops to forward because Ze no longer needs the switch.
// MUTATION: `false` for givenBack in giveBack.
func TestGivingTheSwitchBackKeepsAForcedDevice(t *testing.T) {
	kernel := newRouterKernel(map[string]string{ipv6Forward: "0", ipv6Force: "0", ipv6Eth0: "0", ipv6Eth1: "1"})
	s := newStore(kernel, slogutil.DiscardLogger())
	setTestDefault(t, s, ipv6Forward, "1", "interface-ipv6-forwarding")
	s.clearSourceDefaults("interface-ipv6-forwarding")
	require.Equal(t, "0", kernel.values[ipv6Forward])
	require.Equal(t, "1", kernel.values[ipv6Eth1])
	require.Equal(t, "0", kernel.values[ipv6Eth0])
	require.Zero(t, writesTo(kernel, ipv6Force))
}

func writesTo(kernel *routerKernel, key string) int {
	return writesOf(&applyBackend{writes: kernel.writes}, key)
}

// VALIDATES: a commit fails, and the switch is on again, when a device does not take its
// force_forwarding back after the switch went to 0.
// PREVENTS: a router with the switch off and no forced device, after a commit that Ze accepted.
// MUTATION: dropping the error of writeAgain in put accepts the commit; removing the call of
// takeBack leaves the switch at 0.
func TestSwitchComesBackWhenADeviceRefusesTheForce(t *testing.T) {
	kernel := newRouterKernel(map[string]string{ipv6Forward: "1", ipv6Force: "1", ipv6Eth1: "1"})
	kernel.refused[ipv6Eth1+"=1"] = true
	s := newStore(kernel, slogutil.DiscardLogger())
	_, errs := s.applyConfig(map[string]string{ipv6Forward: "0", ipv6Force: "1"})
	require.Len(t, errs, 1)
	require.ErrorIs(t, errs[0], errTestSysctlWrite)
	require.Equal(t, "1", kernel.values[ipv6Forward])
}

// VALIDATES: conf.all.accept_redirects has its value from before Ze after a stop, when its
// setting came while Ze held the IPv4 switch. While the switch is held, a removed setting gives
// the value that Linux has for it.
// PREVENTS: a host that ignores ICMP redirects after Ze stopped, because the store saved the 0
// that its own switch wrote.
// MUTATION: removing `opposite` from copySource leaves 0 at the stop.
func TestRedirectsReturnToTheValueFromBeforeZe(t *testing.T) {
	for _, removed := range []bool{true, false} {
		kernel := newRouterKernel(map[string]string{ipv4AllForward: "0", ipv4Redirects: "1"})
		s := newStore(kernel, slogutil.DiscardLogger())
		setTestDefault(t, s, ipv4AllForward, "1", "fib-kernel")
		require.Equal(t, "0", kernel.values[ipv4Redirects], "Linux wrote it")
		setTestConfig(t, s, map[string]string{ipv4Redirects: "1"})
		require.Equal(t, "1", kernel.values[ipv4Redirects])
		if removed {
			setTestConfig(t, s, nil)
			require.Equal(t, "0", kernel.values[ipv4Redirects])
		} else {
			setTestConfig(t, s, map[string]string{ipv4Redirects: "0"})
		}
		s.restoreAll()
		require.Equal(t, "0", kernel.values[ipv4AllForward])
		require.Equal(t, "1", kernel.values[ipv4Redirects], "removed before the stop: %v", removed)
	}
}

// VALIDATES: the refusal of a value names the key that the operator wrote and the command that
// removes it, for a setting and for a profile.
// PREVENTS: a refusal that names `<iface>`, or no way out.
// MUTATION: `k.Name` in place of key in validateValue; returning err as it is in verifySettingList.
func TestRefusedValueNamesItsKeyAndItsFix(t *testing.T) {
	refusal := verifySysctlConfig(sectionsOf(t, settingsTree(map[string]string{eth0RPFilter: "9"}, "")))
	require.ErrorContains(t, refusal, eth0RPFilter)
	require.NotContains(t, refusal.Error(), "<iface>")
	require.ErrorContains(t, refusal, "fix: "+deleteSettingFix(eth0RPFilter))

	refusal = verifySysctlConfig(sectionsOf(t, settingsTree(nil, "9")))
	require.ErrorContains(t, refusal, "fix: "+deleteProfileSettingFix(applyProfile, applyKeyFilter))
}
