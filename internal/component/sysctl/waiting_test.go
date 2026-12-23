// Design: docs/architecture/core-design.md -- the sysctl section, a setting whose key the kernel does not have
// Related: waiting.go -- startWaiting, writeHeld, allStarted, deviceCreated, deviceChanged
// Related: devices.go -- the worker that hears of a device
// Related: config_apply_test.go -- the applier and the kernel of these tests

package sysctl

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// The device name has a dot, as that of a VLAN unit has.
const (
	waitDevice = "eth0.100"
	waitKey    = "net.ipv4.conf." + waitDevice + ".rp_filter"
)

// newWaitingApplier boots a config whose waitKey has no device yet. logs holds its warnings.
func newWaitingApplier(t *testing.T) (applier *configApplier, kernel *applyBackend, logs *syncBuffer) {
	t.Helper()
	kernel, logs = newApplyBackend(), &syncBuffer{}
	kernel.gone[waitKey] = true
	log := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
	applier = newConfigApplier(newStore(kernel, log), func() {}, func([]string) {})
	require.NoError(t, applier.configure(sectionsOf(t, settingsTree(waitSettings(), ""))))
	return applier, kernel, logs
}

func waitSettings() map[string]string {
	settings := bootSettings()
	settings[waitKey] = "1"
	return settings
}

// warningCount counts the warnings about a setting that waits. Their fix is its removal.
func warningCount(logs *syncBuffer) int {
	return strings.Count(logs.String(), `fix="delete sysctl setting `)
}

// VALIDATES: a boot with a setting for an interface that Ze makes later applies the others, says
// nothing, and writes the setting once every plugin has started. A removal then gives the value
// the interface came with.
// PREVENTS: a router that does not boot with a config that a commit accepted.
// MUTATION: `a.store.applyConfig` in place of applyConfigAtStart in configure still passes here,
// because the key comes with a device; removing the comesWithDevice condition as well turns the
// boot red. Removing the writeEach call in allStarted leaves 0 in the kernel. Removing the
// `!s.ready` branch of startWaiting makes the boot warn.
func TestBootWritesTheSettingOfAnInterfaceThatComesLater(t *testing.T) {
	applier, kernel, logs := newWaitingApplier(t)
	require.Equal(t, "1024", kernel.values[applyKeyBacklog])
	require.NotContains(t, kernel.values, waitKey)
	require.Equal(t, waitSettings(), applier.store.snapshotConfig().values)

	delete(kernel.gone, waitKey)
	kernel.values[waitKey] = "2"
	require.Equal(t, []string{appliedJSON(waitKey, "1", "config")}, applier.store.allStarted())
	require.Equal(t, "1", kernel.values[waitKey])
	require.Zero(t, warningCount(logs))

	require.NoError(t, reloadTo(t, applier, bootSettings()))
	require.Equal(t, "2", kernel.values[waitKey])
}

// VALIDATES: a card that is not there gives one warning that names the key and says that Ze
// writes it when the interface comes. The value is written when the card comes, and again when
// it goes and comes back with another value, which is then the one to give back.
// PREVENTS: a setting that is lost with its card, a warning for each look, and the value of the
// first card given to the second.
// MUTATION: removing the `e.warned` return in startWaiting warns twice; removing the forgetOriginal
// in startWaiting and the one before saveOriginal in writeHeld ends at 0 in place of 2; removing
// the read in deviceChanged loses the second warning.
func TestSettingFollowsItsCard(t *testing.T) {
	applier, kernel, logs := newWaitingApplier(t)
	s := applier.store
	require.Empty(t, s.allStarted())
	require.Empty(t, s.deviceChanged(waitDevice))
	require.Equal(t, 1, warningCount(logs))
	require.Contains(t, logs.String(), waitKey)
	require.Contains(t, logs.String(), "Ze writes the setting when the interface comes")

	delete(kernel.gone, waitKey)
	kernel.values[waitKey] = "0"
	require.Empty(t, s.deviceCreated("eth0"), "another device")
	require.Len(t, s.deviceCreated(waitDevice), 1)
	require.Equal(t, "1", kernel.values[waitKey])
	require.Empty(t, s.deviceCreated(waitDevice), "it has its value")

	kernel.gone[waitKey] = true
	require.Empty(t, s.deviceChanged(waitDevice))
	require.Equal(t, 2, warningCount(logs))

	delete(kernel.gone, waitKey)
	kernel.values[waitKey] = "2"
	require.Len(t, s.deviceCreated(waitDevice), 1)
	require.Equal(t, "1", kernel.values[waitKey])
	require.NoError(t, reloadTo(t, applier, bootSettings()))
	require.Equal(t, "2", kernel.values[waitKey])
}

// VALIDATES: a commit accepts a setting for an interface that is not there, as a section and as
// the operation that runs before the interfaces, and a rollback takes it out again.
// PREVENTS: a commit that makes dum5 and is refused for a setting of dum5, and a refused commit
// whose setting is written when the card comes.
// MUTATION: `!s.comesWithDevice(key)` replaced by true in applyConfigLayer turns both red.
func TestCommitAcceptsTheSettingOfAnAbsentInterface(t *testing.T) {
	for _, tt := range []struct {
		name            string
		apply, rollback func(t *testing.T, applier *configApplier) error
	}{
		{
			name:     "section",
			apply:    func(t *testing.T, applier *configApplier) error { return reloadTo(t, applier, waitSettings()) },
			rollback: func(_ *testing.T, applier *configApplier) error { return applier.rollbackSections("t1") },
		},
		{
			name: "operation",
			apply: func(t *testing.T, applier *configApplier) error {
				_, err := applier.applyOperation(applyInput(t, settingsTree(waitSettings(), "")))
				return err
			},
			rollback: func(_ *testing.T, applier *configApplier) error {
				return applier.rollbackOperation(sdk.ConfigOperationRollbackInput{TransactionID: "t1"})
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			applier, kernel := newTestApplier(t, settingsTree(bootSettings(), ""))
			kernel.gone[waitKey] = true
			require.NoError(t, tt.apply(t, applier))
			require.Equal(t, waitSettings(), applier.store.snapshotConfig().values)

			require.NoError(t, tt.rollback(t, applier))
			require.Equal(t, bootSettings(), applier.store.snapshotConfig().values)
			delete(kernel.gone, waitKey)
			require.Empty(t, applier.store.deviceCreated(waitDevice))
			require.Empty(t, kernel.writes)
		})
	}
}

// VALIDATES: a typing error in the last part of a device key is refused at a commit, and so is a
// key that only the `default` directory of a neighbor table has.
// PREVENTS: a setting that waits for ever for a key that no interface has.
// MUTATION: comesWithDevice answering true for every key of a device turns both red; removing the
// tableKeys check turns the second red.
func TestCommitRefusesAKeyThatNoInterfaceHas(t *testing.T) {
	for _, tt := range []struct{ key, inDefault string }{
		{key: "net.ipv4.conf.dum5.rp_fitler", inDefault: "net.ipv4.conf.default.rp_fitler"},
		{key: "net.ipv4.neigh.dum5.gc_thresh3"},
	} {
		t.Run(tt.key, func(t *testing.T) {
			applier, kernel := newTestApplier(t, settingsTree(bootSettings(), ""))
			kernel.gone[tt.key], kernel.gone[tt.inDefault] = true, true
			after := bootSettings()
			after[tt.key] = "1"
			require.ErrorContains(t, reloadTo(t, applier, after), "delete sysctl setting "+tt.key)
			require.Equal(t, bootSettings(), applier.store.snapshotConfig().values)
		})
	}
}

// VALIDATES: a key that belongs to no interface and is not there, and a value the kernel refuses,
// do not stop the boot. Each gives one warning once every plugin has started, and a later commit
// that leaves them alone is accepted.
// PREVENTS: a kernel with one module less that keeps the operator from reaching the router, and
// every later commit refused for it.
// MUTATION: applyConfig in place of applyConfigAtStart in configure turns the boot red; removing
// `s.waits(key, value)` from mayWait turns the later commit red.
func TestBootWarnsOfASettingTheKernelDoesNotTake(t *testing.T) {
	kernel, logs := newApplyBackend(), &syncBuffer{}
	kernel.gone[applyKeyBuffer] = true
	kernel.refused[applyKeyCookies+"=1"] = true
	applier := newConfigApplier(newStore(kernel, slog.New(slog.NewTextHandler(logs, nil))), func() {}, func([]string) {})
	settings := bootSettings()
	settings[applyKeyBuffer] = "4096"
	require.NoError(t, applier.configure(sectionsOf(t, settingsTree(settings, ""))))
	require.Equal(t, "1024", kernel.values[applyKeyBacklog])
	require.Zero(t, warningCount(logs))
	applier.store.allStarted()
	require.Equal(t, 2, warningCount(logs))

	settings[applyKeyBacklog] = "2048"
	require.NoError(t, reloadTo(t, applier, settings))
	require.Equal(t, "2048", kernel.values[applyKeyBacklog])
}

// VALIDATES: a commit that removes an interface with its setting, and that is rolled back while
// the interface is not there, leaves later commits possible. The value is written when it comes.
// PREVENTS: one rejected reload that blocks all later ones.
// MUTATION: settle returning the error of the missing key in place of startWaiting turns the
// rollback red. In applyConfigLayer, refusing every missing key turns the next commit red.
func TestRejectedReloadDoesNotBlockTheNextOne(t *testing.T) {
	applier, kernel := newTestApplier(t, settingsTree(waitSettings(), ""))
	require.NoError(t, reloadTo(t, applier, bootSettings()))
	kernel.gone[waitKey] = true
	require.NoError(t, applier.rollbackSections("t1"))

	next := waitSettings()
	next[applyKeyBacklog] = "4096"
	require.NoError(t, reloadTo(t, applier, next))
	require.Equal(t, "4096", kernel.values[applyKeyBacklog])

	delete(kernel.gone, waitKey)
	kernel.values[waitKey] = "0"
	require.Len(t, applier.store.deviceChanged(waitDevice), 1)
	require.Equal(t, "1", kernel.values[waitKey])
}

// VALIDATES: the worker writes the held value when the interface component says that the device
// was created.
// PREVENTS: a store that can do it and that no event reaches.
// MUTATION: removing the EventCreated line of watchDevices, or the wake in note, ends in the
// timeout.
func TestWorkerHearsOfANewDevice(t *testing.T) {
	kernel := newApplyBackend()
	kernel.gone[waitKey] = true
	s := newStore(kernel, slogutil.DiscardLogger())
	_, errs := s.applyConfig(map[string]string{waitKey: "1"})
	require.Empty(t, errs)
	delete(kernel.gone, waitKey)

	bus := newFailingEmitBus("", nil)
	written := make(chan []string, 1)
	stop := watchDevices(bus, s, func(applied []string) { written <- applied })
	bus.deliver(ifaceevents.Namespace, ifaceevents.EventCreated, `{"name":"`+waitDevice+`","type":"vlan","index":7}`)
	select {
	case applied := <-written:
		require.Equal(t, []string{appliedJSON(waitKey, "1", "config")}, applied)
	case <-time.After(5 * time.Second):
		t.Error("the worker wrote nothing")
	}
	stop()
	require.Equal(t, "1", kernel.values[waitKey])
}

// VALIDATES: the running plugin boots with the setting of an absent interface and writes it at
// the callback that follows the start of every plugin.
// PREVENTS: a value that is missing until the next reload, because the interfaces that Ze makes
// at boot are announced by no event.
// MUTATION: removing p.OnAllPluginsReady in runSysctlPlugin.
func TestPluginWritesTheWaitingSettingsOnceAllStarted(t *testing.T) {
	kernel := newApplyBackend()
	kernel.gone[waitKey] = true
	send := startApplyPlugin(t, kernel, settingsTree(waitSettings(), ""))
	require.Equal(t, "1024", kernel.values[applyKeyBacklog])
	delete(kernel.gone, waitKey)
	require.Empty(t, send("post-startup", nil))
	require.Equal(t, "1", kernel.values[waitKey])
}
