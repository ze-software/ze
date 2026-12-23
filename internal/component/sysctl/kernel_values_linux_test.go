// Design: docs/architecture/core-design.md -- the sysctl section, the values that Linux takes
// Related: sysctl.go -- applyConfigLayer, sortForSettle
// Related: write.go -- put, clearedDevices
// Related: config_apply_test.go -- startApplyPlugin, and the kernel of the first tests

//go:build linux

package sysctl

import (
	"log/slog"
	"maps"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/slogutil"
)

const (
	forwardKey   = "net.ipv4.ip_forward"
	ipv6Forward  = "net.ipv6.conf.all.forwarding"
	ipv6Force    = "net.ipv6.conf.all.force_forwarding"
	ipv6Eth0     = "net.ipv6.conf.eth0.force_forwarding"
	allRPFilter  = "net.ipv4.conf.all.rp_filter"
	eth0Forward  = "net.ipv4.conf.eth0.forwarding"
	refusedValue = "many"
)

// writesOf counts the writes of key.
func writesOf(kernel *applyBackend, key string) int {
	count := 0
	for _, write := range kernel.writes {
		if strings.HasPrefix(write, key+"=") {
			count++
		}
	}
	return count
}

// VALIDATES: the running plugin accepts at its start each value that a saved config can hold,
// applies every other setting, writes what Linux takes, and never writes what the registry refuses.
// It reports each value that it does not write, with the command that removes it.
// PREVENTS: a router that ends before SSH after an update, because the new Ze knows the key.
// MUTATION: `Type: TypeBool` for ip_forward leaves the first two unwritten. In applyConfigLayer,
// removing the mayWait case of the validation loop refuses the last two at configure. Removing the
// Validate check in writeHeld writes them at the end of the start. Removing the call of tellUnused
// in allStarted turns "no value" red at the count of the warnings.
func TestBootTakesEverySavedValue(t *testing.T) {
	for _, tt := range []struct {
		name, key, value string
		writes           int
	}{
		{name: "another integer", key: forwardKey, value: "2", writes: 1},
		{name: "hexadecimal", key: forwardKey, value: "0x1", writes: 1},
		{name: "no number", key: forwardKey, value: refusedValue},
		{name: "out of range", key: allRPFilter, value: "9"},
		{name: "no value", key: forwardKey, value: ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			kernel := newApplyBackend()
			settings := bootSettings()
			settings[tt.key] = tt.value
			logs, previous := &syncBuffer{}, logger()
			setLogger(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
			t.Cleanup(func() { setLogger(previous) })
			send := startApplyPlugin(t, kernel, settingsTree(settings, ""))
			require.Empty(t, send("post-startup", nil))
			require.Equal(t, "1024", kernel.values[applyKeyBacklog])
			require.Equal(t, "1", kernel.values[applyKeyCookies])
			require.Equal(t, tt.writes, writesOf(kernel, tt.key))
			if tt.writes > 0 {
				require.Equal(t, tt.value, kernel.values[tt.key])
				require.Zero(t, warningCount(logs))
				return
			}
			require.Equal(t, 1, warningCount(logs))
			require.Contains(t, logs.String(), deleteSettingFix(tt.key))
		})
	}
}

// VALIDATES: a commit that keeps `ip_forward 2` is accepted, and does not write it again.
// The check that runs before the plugin sees the commit accepts it too.
// PREVENTS: a config that Ze ran for months and that no commit can change any more.
// MUTATION: `Type: TypeBool` for ip_forward turns the last two checks red.
func TestCommitKeepsAnotherInteger(t *testing.T) {
	boot := bootSettings()
	boot[forwardKey] = "2"
	applier, kernel := newTestApplier(t, settingsTree(boot, ""))
	boot[applyKeyBacklog] = "4096"
	require.NoError(t, reloadTo(t, applier, boot))
	require.Equal(t, []string{applyKeyBacklog + "=4096"}, kernel.writes)
	require.Equal(t, "2", kernel.values[forwardKey])
	require.NoError(t, verifySysctlConfig(sectionsOf(t, settingsTree(boot, ""))))
}

// VALIDATES: 0x1 is accepted at a commit for each key that Ze did not know before, and the 1 that
// Linux prints for it is the same value.
// PREVENTS: a spelling that Linux takes and Ze refuses, or writes again at each commit.
// MUTATION: strconv.Atoi in place of ParseInteger in validateInteger turns all red at the verify;
// comparing only the text in sameValue turns all red at the last line.
func TestCommitTakesHexadecimal(t *testing.T) {
	for _, key := range []string{
		forwardKey, "net.ipv6.conf.all.disable_ipv6", "net.ipv6.conf.all.ignore_routes_with_linkdown",
		"net.ipv6.conf.all.addr_gen_mode", ipv6Force,
	} {
		t.Run(key, func(t *testing.T) {
			applier, kernel := newTestApplier(t, settingsTree(bootSettings(), ""))
			next := bootSettings()
			next[key] = "0x1"
			require.NoError(t, reloadTo(t, applier, next))
			require.Equal(t, "0x1", kernel.values[key])

			kernel.values[key], kernel.writes = "1", nil
			next[applyKeyBacklog] = "4096"
			require.NoError(t, reloadTo(t, applier, next))
			require.Equal(t, []string{applyKeyBacklog + "=4096"}, kernel.writes)
		})
	}
}

// VALIDATES: a value that the registry refuses, and that the boot let wait, is written neither
// when its interface comes, nor after a write of a key that Linux copies into it, nor by a
// rollback. The transaction that brings it back after a rejected commit is accepted.
// PREVENTS: text in the kernel that no commit would accept, and a rejection that cannot end.
// MUTATION: removing the Validate check in writeHeld turns "device" red, the e.waiting check in
// reapplyManaged "copy". verifySysctlConfig in place of verifySettings in verifySections turns the
// last reload red.
func TestRefusedValueIsNeverWritten(t *testing.T) {
	boot := bootSettings()
	boot[eth0Forward] = refusedValue
	for name, touch := range map[string]func(t *testing.T, applier *configApplier){
		"device": func(_ *testing.T, applier *configApplier) { applier.store.deviceCreated("eth0") },
		"copy": func(t *testing.T, applier *configApplier) {
			_, err := applier.store.setTransient(forwardKey, "1")
			require.NoError(t, err)
		},
		"rollback": func(t *testing.T, applier *configApplier) {
			require.NoError(t, reloadTo(t, applier, bootSettings()))
			require.NoError(t, applier.rollbackSections("t1"))
		},
		"rejection": func(t *testing.T, applier *configApplier) {
			require.NoError(t, reloadTo(t, applier, bootSettings()))
			require.NoError(t, reloadTo(t, applier, boot))
		},
	} {
		t.Run(name, func(t *testing.T) {
			applier, kernel := newTestApplier(t, settingsTree(boot, ""))
			applier.store.allStarted()
			touch(t, applier)
			require.Zero(t, writesOf(kernel, eth0Forward))
			require.Equal(t, boot, applier.store.snapshotConfig().values)
		})
	}
}

// VALIDATES: a commit refuses a value that is no number, also for a key with a value that waits.
// PREVENTS: the leniency of the start reaching a new value.
// MUTATION: `return found` in place of the comparison with the value of s.started in waits.
func TestCommitRefusesANewTextValue(t *testing.T) {
	boot := bootSettings()
	boot[forwardKey] = refusedValue
	applier, _ := newTestApplier(t, settingsTree(boot, ""))
	boot[forwardKey] = "none"
	require.ErrorContains(t, applier.verifySections(sectionsOf(t, settingsTree(boot, ""))), "is not a valid integer")
}

// forceKernel models the two IPv6 switches of Linux v7.3 (net/ipv6/addrconf.c):
//   - each write of all.forwarding goes into every device and into `default`, also when the value
//     does not change, and a write of 0 sets the force_forwarding of every device to 0, but not
//     that of `all` (addrconf_fixup_forwarding, addrconf_forward_change);
//   - a write of all.force_forwarding goes into every device, and not into `default`, and only
//     when the value of `all` changes (addrconf_sysctl_force_forwarding).
type forceKernel struct{ *fakeBackend }

func (k forceKernel) write(key, value string) error {
	changed := k.values[key] != value
	k.values[key] = value
	for name := range k.values {
		if !strings.HasPrefix(name, "net.ipv6.conf.") || strings.HasPrefix(name, "net.ipv6.conf.all.") {
			continue
		}
		device := !strings.HasPrefix(name, "net.ipv6.conf.default.")
		switch {
		case key == ipv6Forward && strings.HasSuffix(name, ".forwarding"):
			k.values[name] = value
		case key == ipv6Forward && value == "0" && device && strings.HasSuffix(name, ".force_forwarding"):
			k.values[name] = "0"
		case key == ipv6Force && changed && device && strings.HasSuffix(name, ".force_forwarding"):
			k.values[name] = value
		}
	}
	return nil
}

// VALIDATES: a device has the force_forwarding of the `all` setting after each commit that also
// writes 0 to all.forwarding, and the value from before Ze when both settings are gone.
// PREVENTS: `force_forwarding 1` beside `forwarding 0` with no forwarding at all.
// MUTATION: removing the call of writeAgain in put turns "already forced" and "switch released" red.
// "both added" needs it or the rank 0 of sortForSettle, and is red without the two.
// TestSwitchComesOnBeforeTheForceGoes holds that rank.
func TestForceForwardingOutlivesTheSwitch(t *testing.T) {
	both := func(forward, force string) map[string]string {
		return map[string]string{ipv6Forward: forward, ipv6Force: force}
	}
	for _, tt := range []struct {
		name           string
		forward, force string // the kernel before Ze
		commits        []map[string]string
		want           string // the force_forwarding of the device, and of all
	}{
		{name: "both added", forward: "1", force: "0", commits: []map[string]string{both("0", "1")}, want: "1"},
		{name: "already forced", forward: "1", force: "1", commits: []map[string]string{both("0", "1")}, want: "1"},
		{name: "switch released", forward: "0", force: "0", commits: []map[string]string{both("1", "1"), {ipv6Force: "1"}}, want: "1"},
		{name: "both removed", forward: "0", force: "1", commits: []map[string]string{both("1", "0"), nil}, want: "1"},
		{name: "never forced", forward: "0", force: "0", commits: []map[string]string{both("1", "1"), nil}, want: "0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			kernel := forceKernel{newFakeBackend()}
			maps.Copy(kernel.values, map[string]string{ipv6Forward: tt.forward, ipv6Force: tt.force, ipv6Eth0: tt.force})
			s := newStore(kernel, slogutil.DiscardLogger())
			for _, settings := range tt.commits {
				_, errs := s.applyConfig(settings)
				require.Empty(t, errs)
			}
			require.Equal(t, tt.want, kernel.values[ipv6Eth0])
			require.Equal(t, tt.want, kernel.values[ipv6Force])
		})
	}
}
