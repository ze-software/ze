// Design: docs/architecture/core-design.md -- the sysctl section, a write of `default` that Linux copies
// Related: device_key.go -- copyTemplates
// Related: sysctl.go -- copySource, valueFromBefore, reapplyManaged, follow

package sysctl

import (
	"fmt"
	"io/fs"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/slogutil"
)

// defaultsKernel models how Linux v7.3 treats the keys of `default` under net.ipv4.conf and
// net.ipv4.neigh, for the keys of these tests:
//   - a write of `default` goes into each device whose own key was never written, also when the
//     value does not change (devinet_copy_dflt_conf, neigh_copy_dflt_parms);
//   - each write of a device key marks it as written, for the life of the device
//     (devinet_conf_proc, neigh_proc_update);
//   - a new device has the values of `default`. Under conf it has the marks of `default` too
//     (inetdev_init copies the whole struct), under neigh it has none (neigh_parms_alloc);
//   - a key of a device that is not there does not exist.
type defaultsKernel struct {
	values  map[string]string
	written map[string]bool
}

func newDefaultsKernel(values map[string]string) *defaultsKernel {
	return &defaultsKernel{values: values, written: map[string]bool{}}
}

func (k *defaultsKernel) read(key string) (string, error) {
	value, found := k.values[key]
	if !found {
		return "", fmt.Errorf("sysctl read %s: %w", key, fs.ErrNotExist)
	}
	return value, nil
}

func (k *defaultsKernel) write(key, value string) error {
	if _, err := k.read(key); err != nil {
		return err
	}
	k.values[key], k.written[key] = value, true
	tree, leaf, isDefault := strings.Cut(key, ".default.")
	if !isDefault {
		return nil
	}
	for name := range k.values {
		if !strings.HasPrefix(name, tree+".") || !strings.HasSuffix(name, "."+leaf) {
			continue
		}
		if !k.written[name] {
			k.values[name] = value
		}
	}
	return nil
}

func (k *defaultsKernel) instances(template string) ([]string, error) {
	return instancesIn(k.values, template), nil
}

// create makes a device with every key that `default` has.
func (k *defaultsKernel) create(device string) {
	for key, value := range k.values {
		tree, leaf, isDefault := strings.Cut(key, ".default.")
		if !isDefault {
			continue
		}
		name := tree + "." + device + "." + leaf
		k.values[name] = value
		k.written[name] = k.written[key] && strings.HasSuffix(tree, ".conf")
	}
}

func newDefaultsApplier(t *testing.T, kernel backend, boot map[string]string) *configApplier {
	t.Helper()
	applier := newConfigApplier(newStore(kernel, slogutil.DiscardLogger()), func() {}, func([]string) {})
	require.NoError(t, applier.configure(sectionsOf(t, settingsTree(boot, ""))))
	return applier
}

// VALIDATES: a device that came with the value of its setting keeps it when a commit changes
// `default` after that, and gets the value of `default` when its own setting goes.
// PREVENTS: a device that has another value than its setting, because Ze never wrote that key and
// Linux therefore copies `default` into it.
// MUTATION: copyTemplates answering nil for the neigh trees turns "neighbor" red, and for
// net.ipv4.conf the other two. "removed default" is then red only at its last line: with conf the
// new device has the mark of `default`, so Linux copies nothing into it at the first reload.
func TestDeviceKeepsItsSettingWhenDefaultChanges(t *testing.T) {
	for _, tt := range []struct {
		name, tree, leaf string
		before           string // the value of default before Ze
		boot, next       string // the setting of default, empty for none
		device           string // the setting of the device
	}{
		{name: "removed default", tree: "net.ipv4.conf.", leaf: ".rp_filter", before: "0", boot: "1", device: "1"},
		{name: "neighbor", tree: "net.ipv4.neigh.", leaf: ".gc_stale_time", before: "60", boot: "120", device: "120"},
		{name: "changed default", tree: "net.ipv4.conf.", leaf: ".send_redirects", before: "1", next: "0", device: "1"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			inherited, device := tt.tree+"default"+tt.leaf, tt.tree+"dum5"+tt.leaf
			settings := func(value string) map[string]string {
				if value == "" {
					return map[string]string{device: tt.device}
				}
				return map[string]string{device: tt.device, inherited: value}
			}
			kernel := newDefaultsKernel(map[string]string{inherited: tt.before})
			applier := newDefaultsApplier(t, kernel, settings(tt.boot))
			kernel.create("dum5")
			require.Equal(t, tt.device, kernel.values[device], "the device came with it")
			applier.store.allStarted()

			require.NoError(t, reloadTo(t, applier, settings(tt.next)))
			require.Equal(t, tt.device, kernel.values[device])

			require.NoError(t, reloadTo(t, applier, nil))
			require.Equal(t, tt.before, kernel.values[inherited])
			require.Equal(t, tt.before, kernel.values[device])
		})
	}
}

// VALIDATES: a device whose setting came while Ze held `default` ends at the value from before
// Ze, when both settings go in one commit and when they go one after the other.
// PREVENTS: a device that keeps Ze's own `default`, saved as its original, or given to it when
// its setting went and then never changed again, because Linux stops the copies after a write.
// MUTATION: copyTemplates answering nil turns "both" and "device first" red. Removing the
// assignment in release, or the call of follow, turns "device first" red.
func TestDeviceLosesTheDefaultOfZe(t *testing.T) {
	const inherited, device = "net.ipv4.conf.default.rp_filter", "net.ipv4.conf.eth0.rp_filter"
	onlyDefault, onlyDevice := map[string]string{inherited: "1"}, map[string]string{device: "2"}
	for _, tt := range []struct {
		name   string
		middle map[string]string // the commit before the last one, nil for none
		want   string            // the value of the device after it
	}{
		{name: "both"},
		{name: "device first", middle: onlyDefault, want: "1"},
		{name: "default first", middle: onlyDevice, want: "2"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			kernel := newDefaultsKernel(map[string]string{inherited: "0"})
			kernel.create("eth0")
			applier := newDefaultsApplier(t, kernel, onlyDefault)
			require.Equal(t, "1", kernel.values[device], "Linux copied it")
			require.NoError(t, reloadTo(t, applier, map[string]string{inherited: "1", device: "2"}))
			require.Equal(t, "2", kernel.values[device])
			if tt.middle != nil {
				require.NoError(t, reloadTo(t, applier, tt.middle))
				require.Equal(t, tt.want, kernel.values[device])
			}
			require.NoError(t, reloadTo(t, applier, nil))
			require.Equal(t, "0", kernel.values[inherited])
			require.Equal(t, "0", kernel.values[device])
		})
	}
}

// VALIDATES: a value set by hand on a device that Ze let go of stays when `default` changes.
// PREVENTS: Ze that writes a key it does not manage any more over the operator.
// MUTATION: removing the comparison with e.given in follow ends at 0.
func TestHandValueOutlivesTheDefault(t *testing.T) {
	const inherited, device = "net.ipv4.conf.default.rp_filter", "net.ipv4.conf.eth0.rp_filter"
	kernel := newDefaultsKernel(map[string]string{inherited: "0"})
	kernel.create("eth0")
	applier := newDefaultsApplier(t, kernel, map[string]string{inherited: "1"})
	require.NoError(t, reloadTo(t, applier, map[string]string{inherited: "1", device: "0"}))
	require.NoError(t, reloadTo(t, applier, map[string]string{inherited: "1"}))
	require.Equal(t, "1", kernel.values[device])

	require.NoError(t, kernel.write(device, "2"))
	require.NoError(t, reloadTo(t, applier, nil))
	require.Equal(t, "2", kernel.values[device])
}

// VALIDATES: the keys of `default` that Linux copies, and those that it does not (v7.3,
// devinet_conf_proc, devinet_sysctl_forward, neigh_proc_update; addrconf.c copies none).
// PREVENTS: an original read as Linux's copy where Linux copies nothing.
// MUTATION: removing one name of uncopiedLeaves, or adding the net.ipv6.conf tree to the switch.
func TestDefaultKeysThatLinuxCopies(t *testing.T) {
	for key, want := range map[string][]string{
		"net.ipv4.conf.default.rp_filter":                    {"net.ipv4.conf.<iface>.rp_filter"},
		"net.ipv4.neigh.default.gc_stale_time":               {"net.ipv4.neigh.<iface>.gc_stale_time"},
		"net.ipv6.neigh.default.retrans_time_ms":             {"net.ipv6.neigh.<iface>.retrans_time_ms"},
		"net.ipv4.conf.default.forwarding":                   nil,
		"net.ipv4.conf.default.disable_xfrm":                 nil,
		"net.ipv4.conf.default.disable_policy":               nil,
		"net.ipv4.conf.default.promote_secondaries":          nil,
		"net.ipv4.conf.default.drop_unicast_in_l2_multicast": nil,
		"net.ipv6.conf.default.accept_ra":                    nil,
		"net.ipv4.conf.eth0.rp_filter":                       nil,
		"net.ipv4.conf.all.arp_notify":                       nil,
		"net.test.default.key":                               nil,
	} {
		require.Equal(t, want, copyTemplates(key), key)
	}
}
