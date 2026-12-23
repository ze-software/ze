// Design: docs/architecture/core-design.md -- the sysctl section, how a config reaches the store
// Related: config_apply.go -- configApplier
// Related: operation_test.go -- the same applier behind the config operation

package sysctl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/slogutil"
	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	applyKeyBacklog = "net.core.somaxconn"
	applyKeyCookies = "net.ipv4.tcp_syncookies"
	applyKeyBuffer  = "net.core.rmem_max"
	applyKeyFilter  = "net.ipv4.conf.<iface>.rp_filter"
	applyProfile    = "apply-test-edge"
)

var errTestSysctlWrite = errors.New("the kernel refused the write")

// applyBackend is a kernel that records each write, refuses those in refused
// ("key=value"), and has no key in gone.
type applyBackend struct {
	*fakeBackend
	writes  []string
	refused map[string]bool
	gone    map[string]bool
}

func (b *applyBackend) read(key string) (string, error) {
	if b.gone[key] {
		return "", fmt.Errorf("sysctl read %s: %w", key, fs.ErrNotExist)
	}
	return b.fakeBackend.read(key)
}

func (b *applyBackend) write(key, value string) error {
	if b.refused[key+"="+value] {
		return fmt.Errorf("sysctl write %s=%s: %w", key, value, errTestSysctlWrite)
	}
	b.writes = append(b.writes, key+"="+value)
	return b.fakeBackend.write(key, value)
}

// kernelValues reads the keys the tests configure.
func (b *applyBackend) kernelValues(t *testing.T) map[string]string {
	t.Helper()
	values := make(map[string]string)
	for _, key := range []string{applyKeyBacklog, applyKeyCookies, applyKeyBuffer} {
		value, err := b.fakeBackend.read(key)
		require.NoError(t, err)
		values[key] = value
	}
	return values
}

// newApplyBackend returns a kernel whose values before Ze are 128 for the
// backlog and 0 for every other key.
func newApplyBackend() *applyBackend {
	fake := newFakeBackend()
	fake.values[applyKeyBacklog] = "128"
	return &applyBackend{fakeBackend: fake, refused: map[string]bool{}, gone: map[string]bool{}}
}

// newTestApplier returns an applier that runs the boot config, and its kernel
// with the writes of the boot forgotten.
func newTestApplier(t *testing.T, boot map[string]any) (*configApplier, *applyBackend) {
	t.Helper()
	kernel := newApplyBackend()
	applier := newConfigApplier(newStore(kernel, slogutil.DiscardLogger()), func() {}, func([]string) {})
	t.Cleanup(func() { sysctlreg.DeregisterProfile(applyProfile) })
	require.NoError(t, applier.configure(sectionsOf(t, boot)))
	kernel.writes = nil
	return applier, kernel
}

// settingList is a `setting` list as Tree.ToMap holds it.
func settingList(settings map[string]string) map[string]any {
	list := make(map[string]any, len(settings))
	for key, value := range settings {
		list[key] = map[string]any{"value": value}
	}
	return list
}

// settingsTree is a config tree with settings, and with one profile when filter is not empty.
func settingsTree(settings map[string]string, filter string) map[string]any {
	section := map[string]any{"setting": settingList(settings)}
	if filter != "" {
		section["profile"] = map[string]any{
			applyProfile: map[string]any{"setting": settingList(map[string]string{applyKeyFilter: filter})},
		}
	}
	return map[string]any{configRoot: section}
}

func jsonText(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	return string(raw)
}

// sectionsOf is what the engine delivers to a verify and at startup.
func sectionsOf(t *testing.T, tree map[string]any) []sdk.ConfigSection {
	t.Helper()
	return []sdk.ConfigSection{{Root: configRoot, Data: jsonText(t, tree)}}
}

// diffOf is what the engine delivers to an apply: config.DiffMaps, encoded as
// buildDiffSections (internal/component/plugin/server/reload.go) encodes it.
func diffOf(t *testing.T, before, after map[string]any) sdk.ConfigDiffSection {
	t.Helper()
	diff := config.DiffMaps(before, after)
	section := sdk.ConfigDiffSection{Root: configRoot}
	if len(diff.Added) > 0 {
		section.Added = jsonText(t, diff.Added)
	}
	if len(diff.Removed) > 0 {
		section.Removed = jsonText(t, diff.Removed)
	}
	if len(diff.Changed) > 0 {
		section.Changed = jsonText(t, diff.Changed)
	}
	return section
}

// profileFilter is the value the test profile sets, empty when it is not registered.
func profileFilter() string {
	profile, found := sysctlreg.LookupProfile(applyProfile)
	if !found {
		return ""
	}
	for _, setting := range profile.Settings {
		if setting.Key == applyKeyFilter {
			return setting.Value
		}
	}
	return ""
}

func bootSettings() map[string]string {
	return map[string]string{applyKeyBacklog: "1024", applyKeyCookies: "1"}
}

// VALIDATES: after each kind of edit the kernel, the config layer and the user profiles are
// those of the whole new section, and a rollback gives back those of the old one. The diff is
// the one the engine sends.
// PREVENTS: the reload that read the path keys of the diff as a nested config, found no
// setting there, wrote nothing and took every key out of the config layer.
// MUTATION: in applySections, `a.applyCandidate(*candidate, ...)` with the text of the diff in place
// of the candidate turns every case red but "section added". In settle, removing
// `want = e.original` turns "setting removed" and the rollback of "setting added" red. In
// applyCandidate, removing `a.replaceProfiles(candidate, previous)` turns the rollback of
// "profile changed" red.
func TestReloadAppliesTheWholeSection(t *testing.T) {
	boot := settingsTree(bootSettings(), "1")
	for _, tt := range []struct {
		name          string
		before, after map[string]any
		diffKey       string // one key of the diff, to show its shape
		wantKernel    map[string]string
		wantConfig    map[string]string
		wantFilter    string
	}{
		{
			name:       "setting added",
			before:     boot,
			after:      settingsTree(map[string]string{applyKeyBacklog: "1024", applyKeyCookies: "1", applyKeyBuffer: "4096"}, "1"),
			diffKey:    `"sysctl/setting/net.core.rmem_max":{"value":"4096"}`,
			wantKernel: map[string]string{applyKeyBacklog: "1024", applyKeyCookies: "1", applyKeyBuffer: "4096"},
			wantConfig: map[string]string{applyKeyBacklog: "1024", applyKeyCookies: "1", applyKeyBuffer: "4096"},
			wantFilter: "1",
		},
		{
			name:       "setting changed",
			before:     boot,
			after:      settingsTree(map[string]string{applyKeyBacklog: "4096", applyKeyCookies: "1"}, "1"),
			diffKey:    `"sysctl/setting/net.core.somaxconn/value":{`,
			wantKernel: map[string]string{applyKeyBacklog: "4096", applyKeyCookies: "1", applyKeyBuffer: "0"},
			wantConfig: map[string]string{applyKeyBacklog: "4096", applyKeyCookies: "1"},
			wantFilter: "1",
		},
		{
			name:       "setting removed",
			before:     boot,
			after:      settingsTree(map[string]string{applyKeyCookies: "1"}, "1"),
			diffKey:    `"sysctl/setting/net.core.somaxconn":{"value":"1024"}`,
			wantKernel: map[string]string{applyKeyBacklog: "128", applyKeyCookies: "1", applyKeyBuffer: "0"},
			wantConfig: map[string]string{applyKeyCookies: "1"},
			wantFilter: "1",
		},
		{
			name:       "section added",
			before:     map[string]any{},
			after:      boot,
			diffKey:    `"sysctl":{`,
			wantKernel: map[string]string{applyKeyBacklog: "1024", applyKeyCookies: "1", applyKeyBuffer: "0"},
			wantConfig: bootSettings(),
			wantFilter: "1",
		},
		{
			name:       "section removed",
			before:     boot,
			after:      map[string]any{},
			diffKey:    `"sysctl":{`,
			wantKernel: map[string]string{applyKeyBacklog: "128", applyKeyCookies: "0", applyKeyBuffer: "0"},
			wantConfig: map[string]string{},
		},
		{
			name:       "profile changed",
			before:     boot,
			after:      settingsTree(bootSettings(), "2"),
			diffKey:    `"sysctl/profile/apply-test-edge/setting/net.ipv4.conf.\u003ciface\u003e.rp_filter/value":{`,
			wantKernel: map[string]string{applyKeyBacklog: "1024", applyKeyCookies: "1", applyKeyBuffer: "0"},
			wantConfig: bootSettings(),
			wantFilter: "2",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			applier, kernel := newTestApplier(t, tt.before)
			diff := diffOf(t, tt.before, tt.after)
			require.Contains(t, diff.Added+diff.Removed+diff.Changed, tt.diffKey)
			kernelBefore, configBefore, filterBefore := kernel.kernelValues(t), applier.store.snapshotConfig().values, profileFilter()

			require.NoError(t, applier.verifySections(sectionsOf(t, tt.after)))
			require.NoError(t, applier.applySections([]sdk.ConfigDiffSection{diff}))
			require.Equal(t, tt.wantKernel, kernel.kernelValues(t))
			require.Equal(t, tt.wantConfig, applier.store.snapshotConfig().values)
			require.Equal(t, tt.wantFilter, profileFilter())

			require.NoError(t, applier.rollbackSections("t1"))
			require.Equal(t, kernelBefore, kernel.kernelValues(t), "rolled back")
			require.Equal(t, configBefore, applier.store.snapshotConfig().values, "rolled back")
			require.Equal(t, filterBefore, profileFilter(), "rolled back")
		})
	}
}

// VALIDATES: a reload and its rollback write only the keys whose value changes.
// PREVENTS: a commit of one setting that writes 1 again to a forwarding key, on which Linux
// flushes the default routes of Router Advertisements.
// MUTATION: removing the sameValue check in put, and the `continue` under
// `e.setting() == setting && sameValue(...)` in applyConfigLayer, writes the cookies key again.
func TestReloadLeavesUnchangedKeysUnwritten(t *testing.T) {
	applier, kernel := newTestApplier(t, settingsTree(bootSettings(), ""))
	after := settingsTree(map[string]string{applyKeyBacklog: "4096", applyKeyCookies: "1"}, "")
	require.NoError(t, applier.verifySections(sectionsOf(t, after)))
	require.NoError(t, applier.applySections(nil))
	require.NoError(t, applier.rollbackSections("t1"))
	require.Equal(t, []string{applyKeyBacklog + "=4096", applyKeyBacklog + "=1024"}, kernel.writes)
}

// VALIDATES: a setting that a commit removes gives its key to the value of `set sysctl`, or
// else to the default of a plugin.
// PREVENTS: a removed setting that returns to the value from before Ze while something in Ze
// still asks for another one.
// MUTATION: in settle, `want = e.original` moved out of the `l < 0` branch turns both cases red.
func TestRemovedSettingFallsBackToTheNextLayer(t *testing.T) {
	for _, tt := range []struct {
		name  string
		layer func(s *store) error
	}{
		{name: "transient", layer: func(s *store) error { _, err := s.setTransient(applyKeyBacklog, "512"); return err }},
		{name: "default", layer: func(s *store) error { _, err := s.setDefault(applyKeyBacklog, "512", "test"); return err }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			applier, kernel := newTestApplier(t, map[string]any{})
			require.NoError(t, tt.layer(applier.store))
			require.NoError(t, applier.configure(sectionsOf(t, settingsTree(bootSettings(), ""))))
			require.Equal(t, "1024", kernel.values[applyKeyBacklog])

			require.NoError(t, applier.verifySections(sectionsOf(t, map[string]any{})))
			require.NoError(t, applier.applySections(nil))
			require.Equal(t, "512", kernel.values[applyKeyBacklog])
			require.Equal(t, "0", kernel.values[applyKeyCookies])
		})
	}
}

// VALIDATES: a commit that removes the setting of a device that is gone succeeds.
// PREVENTS: a commit that removes an interface and its settings being refused because the
// kernel already took the keys away.
// MUTATION: removing the `errors.Is(err, fs.ErrNotExist)` branch in settle.
func TestRemovedSettingOfAGoneDevice(t *testing.T) {
	applier, kernel := newTestApplier(t, settingsTree(bootSettings(), ""))
	kernel.gone[applyKeyBacklog] = true
	require.NoError(t, applier.verifySections(sectionsOf(t, settingsTree(map[string]string{applyKeyCookies: "1"}, ""))))
	require.NoError(t, applier.applySections(nil))
	require.Empty(t, kernel.writes)
}

// VALIDATES: an apply runs only the candidate of the verify just before it, once.
// PREVENTS: a commit that applies the settings of an earlier one that stopped after its verify.
// MUTATION: "stopped by a refused verify" and "stopped before one without sysctl" turn red
// without `a.candidate = nil` in verifySections; "applied already" without the same in
// applySections; "applied as an operation" without the same in applyOperation.
func TestApplyRefusesAStaleCandidate(t *testing.T) {
	first := settingsTree(map[string]string{applyKeyBacklog: "4096"}, "")
	for _, tt := range []struct {
		name string
		then func(t *testing.T, applier *configApplier)
	}{
		{name: "stopped by a refused verify", then: func(t *testing.T, applier *configApplier) {
			refused := settingsTree(map[string]string{strings.Repeat("k", maxKeyLen+1): "1"}, "")
			require.Error(t, applier.verifySections(sectionsOf(t, refused)))
		}},
		{name: "stopped before one without sysctl", then: func(t *testing.T, applier *configApplier) {
			require.NoError(t, applier.verifySections([]sdk.ConfigSection{{Root: "bgp", Data: `{"bgp":{}}`}}))
		}},
		{name: "applied already", then: func(t *testing.T, applier *configApplier) {
			require.NoError(t, applier.applySections(nil))
		}},
		{name: "applied as an operation", then: func(t *testing.T, applier *configApplier) {
			_, err := applier.applyOperation(applyInput(t, first))
			require.NoError(t, err)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			applier, kernel := newTestApplier(t, settingsTree(bootSettings(), ""))
			require.NoError(t, applier.verifySections(sectionsOf(t, first)))
			tt.then(t, applier)
			writes := slices.Clone(kernel.writes)
			require.ErrorIs(t, applier.applySections(nil), sdk.ErrConfigApplyUnverified)
			require.Equal(t, writes, kernel.writes)
		})
	}
}

// VALIDATES: of two verifies in a row, the apply runs the second.
// PREVENTS: a commit applied with the settings of the commit before it.
// MUTATION: guarding the assignment `a.candidate = &section.Data` with `a.candidate == nil`
// and removing the reset before it.
func TestSecondVerifyReplacesTheFirst(t *testing.T) {
	applier, kernel := newTestApplier(t, settingsTree(bootSettings(), ""))
	for _, value := range []string{"2048", "4096"} {
		require.NoError(t, applier.verifySections(sectionsOf(t, settingsTree(map[string]string{applyKeyBacklog: value}, ""))))
	}
	require.NoError(t, applier.applySections(nil))
	require.Equal(t, "4096", kernel.values[applyKeyBacklog])
}

// VALIDATES: an apply that the kernel refuses in part puts the settings and the profiles back
// itself, and leaves no undo behind.
// PREVENTS: a refused commit whose other settings stay in the kernel, because the engine rolls
// back no apply that failed.
// MUTATION: in applyCandidate, replacing `undo()` in the failure branch with nil.
func TestFailedApplyUndoesItself(t *testing.T) {
	applier, kernel := newTestApplier(t, settingsTree(bootSettings(), "1"))
	kernelBefore := kernel.kernelValues(t)
	kernel.refused[applyKeyCookies+"=0"] = true
	after := settingsTree(map[string]string{applyKeyBacklog: "4096", applyKeyCookies: "0", applyKeyBuffer: "4096"}, "2")

	require.NoError(t, applier.verifySections(sectionsOf(t, after)))
	err := applier.applySections(nil)
	require.ErrorIs(t, err, errTestSysctlWrite)
	require.NotErrorIs(t, err, sdk.ErrRunningConfigLost)
	require.Equal(t, kernelBefore, kernel.kernelValues(t))
	require.Equal(t, bootSettings(), applier.store.snapshotConfig().values)
	require.Equal(t, "1", profileFilter())

	kernel.writes = nil
	require.NoError(t, applier.rollbackSections("t1"))
	require.Empty(t, kernel.writes)
}

// VALIDATES: an apply that fails and cannot put a setting back says that the running config is
// lost, and the rollback that follows tries that setting again.
// PREVENTS: a failed undo that is reported as a plain refusal, and a second undo that finds
// nothing to do because the store already claims the old value.
// MUTATION: removing `e.setConfig(replaced[e.key])` in rollbackConfig leaves 4096 in the
// kernel; returning `nil` in place of `undo` beside sdk.RunningConfigLost does the same.
func TestFailedUndoIsTriedAgainByTheRollback(t *testing.T) {
	applier, kernel := newTestApplier(t, settingsTree(bootSettings(), ""))
	kernel.refused[applyKeyCookies+"=0"] = true
	kernel.refused[applyKeyBacklog+"=1024"] = true
	after := settingsTree(map[string]string{applyKeyBacklog: "4096", applyKeyCookies: "0"}, "")

	require.NoError(t, applier.verifySections(sectionsOf(t, after)))
	err := applier.applySections(nil)
	require.ErrorIs(t, err, errTestSysctlWrite)
	require.ErrorIs(t, err, sdk.ErrRunningConfigLost)
	require.Equal(t, "4096", kernel.values[applyKeyBacklog])

	clear(kernel.refused)
	require.NoError(t, applier.rollbackSections("t1"))
	require.Equal(t, "1024", kernel.values[applyKeyBacklog])
	require.Equal(t, bootSettings(), applier.store.snapshotConfig().values)
}

// VALIDATES: a rollback that the kernel refuses answers the error.
// PREVENTS: the engine being told that the old settings are back when they are not.
// MUTATION: `return nil` in place of `return errors.Join(errs...)` in rollbackConfig.
func TestRollbackReportsARefusedWrite(t *testing.T) {
	applier, kernel := newTestApplier(t, settingsTree(bootSettings(), ""))
	after := settingsTree(map[string]string{applyKeyBacklog: "4096", applyKeyCookies: "1"}, "")
	require.NoError(t, applier.verifySections(sectionsOf(t, after)))
	require.NoError(t, applier.applySections(nil))
	kernel.refused[applyKeyBacklog+"=1024"] = true
	require.ErrorIs(t, applier.rollbackSections("t1"), errTestSysctlWrite)
}

// VALIDATES: a user profile with the name of a built-in one replaces it, and the built-in one
// comes back when a commit removes the user profile.
// PREVENTS: `sysctl-profile router` naming nothing until the daemon restarts.
// MUTATION: removing `sysctlreg.RegisterProfile(builtin)` in replaceProfiles.
func TestRemovedProfileGivesTheBuiltinBack(t *testing.T) {
	const name = "router"
	builtin, found := sysctlreg.LookupProfile(name)
	require.True(t, found)
	require.True(t, builtin.Builtin)
	t.Cleanup(func() { sysctlreg.RegisterProfile(builtin) })

	applier, _ := newTestApplier(t, map[string]any{configRoot: map[string]any{
		"profile": map[string]any{name: map[string]any{"setting": settingList(map[string]string{applyKeyFilter: "2"})}},
	}})
	user, found := sysctlreg.LookupProfile(name)
	require.True(t, found)
	require.False(t, user.Builtin)

	require.NoError(t, applier.verifySections(sectionsOf(t, map[string]any{})))
	require.NoError(t, applier.applySections(nil))
	restored, found := sysctlreg.LookupProfile(name)
	require.True(t, found)
	require.Equal(t, builtin, restored)
}

// VALIDATES: a section that is not JSON is refused and changes nothing.
// PREVENTS: a section nobody could read being applied as one with no settings.
// MUTATION: removing the json.Valid check in applyCandidate.
func TestUnreadableSectionIsRefused(t *testing.T) {
	applier, kernel := newTestApplier(t, settingsTree(bootSettings(), ""))
	require.ErrorIs(t, applier.configure([]sdk.ConfigSection{{Root: configRoot, Data: "{"}}), errSysctlConfigJSON)
	require.Empty(t, kernel.writes)
	require.Equal(t, bootSettings(), applier.store.snapshotConfig().values)
}

// startApplyPlugin runs the plugin with boot as its startup config, and returns a function that
// sends it one config callback and answers the error text of the plugin, empty when it accepts.
func startApplyPlugin(t *testing.T, kernel backend, boot map[string]any) (send func(callback string, params any) string) {
	t.Helper()
	previous := newSysctlBackend
	newSysctlBackend = func() backend { return kernel }
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	client, host := net.Pipe()
	mux := rpc.NewMuxConn(rpc.NewConn(host, host))
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
		return nil, nil //nolint:nilnil // successful RPC acknowledgement without a payload
	})
	done := make(chan struct{})
	go func() {
		runSysctlPlugin(rpc.NewBridgedConn(client, bridge))
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		bridge.CloseCallbacks()
		_ = mux.Close()
		select {
		case <-done:
			newSysctlBackend = previous
		case <-time.After(5 * time.Second):
			t.Error("sysctl did not stop after its transport closed")
		}
	})
	acknowledge := func(method string, answer any) {
		t.Helper()
		select {
		case req := <-mux.Requests():
			require.NotNil(t, req, "plugin closed before %s", method)
			require.Equal(t, method, req.Method)
			require.NoError(t, mux.SendResult(ctx, req.ID, answer))
		case <-ctx.Done():
			t.Fatalf("waiting for %s: %v", method, ctx.Err())
		}
	}

	acknowledge(rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion, PluginName: configRoot})
	_, err := mux.CallRPC(ctx, inertnessConfigureMethod, rpc.ConfigureInput{Sections: sectionsOf(t, boot)})
	require.NoError(t, err)
	acknowledge(inertnessDeclareCapMethod, nil)
	_, err = mux.CallRPC(ctx, inertnessShareRegMethod, &rpc.ShareRegistryInput{})
	require.NoError(t, err)
	acknowledge(inertnessReadyMethod, nil)
	_, err = bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil)
	require.NoError(t, err)

	return func(callback string, params any) string {
		t.Helper()
		answer, err := bridge.SendCallback(ctx, "ze-plugin-callback:"+callback, json.RawMessage(jsonText(t, params)))
		if err != nil {
			return err.Error()
		}
		var status struct {
			Status string `json:"status"`
			Error  string `json:"error"`
		}
		if len(answer) > 0 {
			require.NoError(t, json.Unmarshal(answer, &status), "%s answered %s", callback, answer)
		}
		if status.Status == "error" {
			return status.Error
		}
		return ""
	}
}

// VALIDATES: the running plugin applies the section of the verify, gives the old settings back
// at a rollback, and refuses an apply that no verify came before.
// PREVENTS: an applier that is right and that no callback of the plugin reaches.
// MUTATION: removing `p.OnConfigVerify(config.verifySections)`, `p.OnConfigApply(...)` or
// `p.OnConfigRollback(...)` in runSysctlPlugin.
func TestPluginAppliesTheVerifiedSection(t *testing.T) {
	before := settingsTree(bootSettings(), "")
	after := settingsTree(map[string]string{applyKeyBacklog: "4096", applyKeyCookies: "1"}, "")
	kernel := newApplyBackend()
	send := startApplyPlugin(t, kernel, before)
	apply := rpc.ConfigApplyInput{Sections: []rpc.ConfigDiffSection{diffOf(t, before, after)}}
	atBoot := maps.Clone(kernel.values)
	require.Equal(t, "1024", atBoot[applyKeyBacklog])

	require.Empty(t, send("config-verify", rpc.ConfigureInput{Sections: sectionsOf(t, after)}))
	require.Empty(t, send("config-apply", apply))
	require.Equal(t, "4096", kernel.values[applyKeyBacklog])
	require.Equal(t, "1", kernel.values[applyKeyCookies])

	require.Empty(t, send("config-rollback", map[string]string{"transaction-id": "t1"}))
	require.Equal(t, atBoot, kernel.values)

	require.Contains(t, send("config-apply", apply), sdk.ErrConfigApplyUnverified.Error())
	require.Equal(t, atBoot, kernel.values)
}
