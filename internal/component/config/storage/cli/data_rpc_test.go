package cli

import (
	"context"
	"encoding/base64"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/config/storage"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/zefs"
)

// dataRPCStore installs a live tree store as the RPC target with reload, and
// removes it when the test ends.
func dataRPCStore(t *testing.T, reload func(context.Context) error) (storage.Storage, string) {
	t.Helper()
	dir := t.TempDir()
	store, err := storage.Create(dir)
	require.NoError(t, err)
	configPath := filepath.Join(dir, "ze.conf")
	_, _, err = storage.EnsureActiveVersion(store, configPath, []byte("current"), time.Now().Add(-time.Second))
	require.NoError(t, err)
	InstallDataRPC(&DataRPCTarget{Store: store, ConfigPath: configPath, Reload: reload})
	t.Cleanup(func() {
		InstallDataRPC(nil)
		require.NoError(t, store.Close())
	})
	return store, configPath
}

// dataArtifact writes a blob artifact holding one config.
func dataArtifact(t *testing.T, name, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "backup.zefs")
	artifact, err := storage.CreateBlob(path, zefs.Spare(0))
	require.NoError(t, err)
	_, err = storage.RestoreConfig(artifact, name, []byte(text))
	require.NoError(t, err)
	require.NoError(t, artifact.Close())
	return path
}

func dataCall(t *testing.T, handler plugindispatch.Handler, args ...string) *zePlugin.Response {
	t.Helper()
	response, err := handler(&plugindispatch.CommandContext{
		RequestContext: sourceaccess.WithCommitOrigin(t.Context(), sourceaccess.LocalCommitOrigin()),
	}, commandtest.Args(args...))
	require.NoError(t, err)
	return response
}

// keyArgs answers tokens judged against the leaf ze-data-cmd.yang declares for
// `delete data key`, as the dispatcher judges them.
func keyArgs(t *testing.T, tokens ...string) command.ValidatedArgs {
	t.Helper()
	defs := []command.ArgDef{commandtest.Must(command.NewStringArg(keywordKey,
		[]command.UintRange{{Min: 1, Max: 512}}, nil, command.ArgOptions{Mandatory: true}))}
	validated, err := command.ValidateArgs(tokens, defs, nil)
	require.NoError(t, err)
	return validated
}

// keyCall runs the key removal handler on tokens judged by keyArgs.
func keyCall(t *testing.T, tokens ...string) *zePlugin.Response {
	t.Helper()
	response, err := handleDataKeyDelete(&plugindispatch.CommandContext{}, keyArgs(t, tokens...))
	require.NoError(t, err)
	return response
}

// TestDeleteKeyRemovesRuntimeKey verifies the daemon removal through its
// handler: a runtime-state key written to the live store is gone after
// `delete data key`, typed with and without the key keyword, and the answer
// names the key it removed.
// VALIDATES: AC-3 (daemon half).
// PREVENTS: a removal that answers success and leaves the key, or opens a second writer.
func TestDeleteKeyRemovesRuntimeKey(t *testing.T) {
	store, _ := dataRPCStore(t, func(context.Context) error { return nil })
	for _, tokens := range [][]string{{"meta/test/state"}, {keywordKey, "meta/test/state"}} {
		require.NoError(t, store.WriteKey("meta/test/state", []byte("stale")))

		response := keyCall(t, tokens...)
		require.Equal(t, zePlugin.StatusDone, response.Status, response.Error)
		data, ok := response.Data.(zePlugin.Map)
		require.True(t, ok)
		assert.Equal(t, "meta/test/state", data[keywordKey], tokens)
		_, err := store.ReadKey("meta/test/state")
		assert.ErrorIs(t, err, fs.ErrNotExist, "the key is gone from the live store")
	}
}

// TestDeleteKeyAbsentIsAnError verifies a key the store does not hold is
// refused, as the local ze data rm reports it, and the refusal names the key
// and the command that lists the keys.
// VALIDATES: AC-3 (survivor: an absent key is an error), R-4.
// PREVENTS: the daemon answering success for a key it never removed.
func TestDeleteKeyAbsentIsAnError(t *testing.T) {
	dataRPCStore(t, func(context.Context) error { return nil })

	response := keyCall(t, "meta/test/never-written")
	assert.Equal(t, zePlugin.StatusError, response.Status)
	assert.Contains(t, response.Error, "holds no key meta/test/never-written")
	assert.Contains(t, response.Error, "fix: show data list")
}

// TestKeyCommandsRefuseConfigurationKey verifies a key that is not runtime
// state (under file/, under meta/config/, or outside both namespaces) is
// refused before the store is touched: every key the store held is still
// there. The refusal says the key is configuration, what the command reaches,
// and names the command that manages a config.
// VALIDATES: AC-4 (delete).
// PREVENTS: a raw removal of a config file or pointer that bypasses versions and history.
func TestKeyCommandsRefuseConfigurationKey(t *testing.T) {
	store, _ := dataRPCStore(t, func(context.Context) error { return nil })
	before, err := store.ListKeys("")
	require.NoError(t, err)
	require.NotEmpty(t, before, "the store holds the daemon's config")

	for _, key := range []string{"file/active/ze.conf", "meta/config/ze.conf", "ze.conf"} {
		response := keyCall(t, key)
		assert.Equal(t, zePlugin.StatusError, response.Status, key)
		assert.Contains(t, response.Error, "delete data key: "+key+" is configuration", key)
		assert.Contains(t, response.Error, "a key under meta/ outside meta/config/", key)
		assert.Contains(t, response.Error, "fix: update data config name <name> content <base64>", key)
	}

	after, err := store.ListKeys("")
	require.NoError(t, err)
	assert.Equal(t, before, after, "no key was removed")
}

// TestDeleteKeyRefusesFleetAuditProtectedKeys verifies that `delete data key`
// refuses live deletion of the fleet audit manifest, existing and newly
// invented journal pages, arbitrary keys under the audit namespace, device
// receipt outbox, and device receipt intent keys without touching the store.
// VALIDATES: spec-fleet-3 live-store audit integrity protection (delete path).
// PREVENTS: an operator deleting fleet audit history or device receipt state
// while the daemon runs.
func TestDeleteKeyRefusesFleetAuditProtectedKeys(t *testing.T) {
	store, _ := dataRPCStore(t, func(context.Context) error { return nil })

	existing := map[string][]byte{
		zefs.KeyFleetAuditManifest.Pattern:             []byte(`{"version":1}`),
		zefs.KeyFleetAuditPage.Key("0000000000000001"): []byte(`{"version":1,"page-id":1}`),
		zefs.KeyManagedAuditReceipts.Pattern:           []byte(`{"epoch":"e1"}`),
		zefs.KeyManagedAuditIntent.Pattern:             []byte(`{"mode":"disabled"}`),
	}
	for k, v := range existing {
		require.NoError(t, store.WriteKey(k, v))
	}

	protected := []string{
		zefs.KeyFleetAuditManifest.Pattern,
		zefs.KeyFleetAuditPage.Key("0000000000000001"),
		zefs.KeyFleetAuditPage.Key("9999999999999999"),
		"meta/fleet/audit/custom-cursor",
		zefs.KeyManagedAuditReceipts.Pattern,
		zefs.KeyManagedAuditIntent.Pattern,
	}
	for _, key := range protected {
		response := keyCall(t, key)
		assert.Equal(t, zePlugin.StatusError, response.Status, key)
		assert.Contains(t, response.Error, "delete data key: "+key+" is protected fleet audit state", key)
		assert.Contains(t, response.Error, "show fleet audit", key)
		assert.Contains(t, response.Error, "ze doctor", key)
	}

	for k, want := range existing {
		got, err := store.ReadKey(k)
		require.NoError(t, err, k)
		assert.Equal(t, want, got, "protected key %s must remain untouched", k)
	}
}

// standInPluginState replaces the two readers the running-owner guard reads,
// the key grants and the plugin snapshot, with fixed answers, and restores the
// real readers when the test ends. owners maps a key to the plugin process
// names granted it; a key it does not name has no owner.
func standInPluginState(t *testing.T, owners map[string][]string, snapshot pluginserver.DoctorSnapshot, snapshotErr error) {
	t.Helper()
	savedOwners, savedStates := keyOwners, pluginStates
	keyOwners = func(key string) []string { return owners[key] }
	pluginStates = func() (pluginserver.DoctorSnapshot, error) { return snapshot, snapshotErr }
	t.Cleanup(func() { keyOwners, pluginStates = savedOwners, savedStates })
}

// TestKeyCommandsRefuseKeyOfRunningPlugin verifies the running-owner guard of
// `delete data key`. The grants and the plugin snapshot are stood in, so each
// case fixes who owns the key and whether that owner runs, and the live store
// is read back after the command. A key whose granted plugin runs is refused
// and kept, and the refusal names the plugin and its restart. A key whose
// owner does not run, or that no plugin is granted, is removed; a key with no
// owner is removed even while the snapshot is unavailable, because the guard
// never asks for it. A key with an owner is refused while the snapshot is
// unavailable, saying it cannot tell yet whether the owner runs.
// VALIDATES: AC-5 (delete).
// PREVENTS: a removal that takes runtime state from under a running plugin.
func TestKeyCommandsRefuseKeyOfRunningPlugin(t *testing.T) {
	const key = "meta/test/owned"
	granted := map[string][]string{key: {"test-owner"}}
	ownerRuns := pluginserver.DoctorSnapshot{Plugins: []pluginserver.PluginDoctorState{
		{Name: "test-other", RegistrationName: "test-other", Configured: true, HasProcess: true, Running: true},
		{Name: "test-owner", RegistrationName: "test-owner", Configured: true, HasProcess: true, Running: true},
	}}
	ownerStopped := pluginserver.DoctorSnapshot{Plugins: []pluginserver.PluginDoctorState{
		{Name: "test-other", RegistrationName: "test-other", Configured: true, HasProcess: true, Running: true},
		{Name: "test-owner", RegistrationName: "test-owner", Configured: true, HasProcess: true, Running: false, Down: true},
	}}
	ownerAbsent := pluginserver.DoctorSnapshot{Plugins: []pluginserver.PluginDoctorState{
		{Name: "test-other", RegistrationName: "test-other", Configured: true, HasProcess: true, Running: true},
	}}

	refused := []struct {
		name        string
		owners      map[string][]string
		snapshot    pluginserver.DoctorSnapshot
		snapshotErr error
		want        []string
	}{
		{"owner runs", granted, ownerRuns, nil, []string{
			"delete data key: plugin test-owner manages " + key + " while it runs",
			"so the key is unchanged",
			"fix: ze request plugin restart test-owner",
		}},
		{"snapshot not available", granted, pluginserver.DoctorSnapshot{}, pluginserver.ErrDoctorSnapshotNotStarted, []string{
			"delete data key: cannot tell yet whether the plugin that owns " + key + " runs",
			"the key is granted to test-owner",
			pluginserver.ErrDoctorSnapshotNotStarted.Error(),
			"fix: ze show health",
		}},
	}
	for i := range refused {
		tc := &refused[i]
		t.Run(tc.name, func(t *testing.T) {
			store, _ := dataRPCStore(t, func(context.Context) error { return nil })
			standInPluginState(t, tc.owners, tc.snapshot, tc.snapshotErr)
			require.NoError(t, store.WriteKey(key, []byte("live state")))

			response := keyCall(t, key)
			assert.Equal(t, zePlugin.StatusError, response.Status)
			for _, want := range tc.want {
				assert.Contains(t, response.Error, want)
			}
			assert.NotContains(t, response.Error, "test-other", "a running plugin that holds no grant is not named")
			data, err := store.ReadKey(key)
			require.NoError(t, err, "the key is still in the live store")
			assert.Equal(t, "live state", string(data), "the key is unchanged")
		})
	}

	removed := []struct {
		name        string
		owners      map[string][]string
		snapshot    pluginserver.DoctorSnapshot
		snapshotErr error
	}{
		{"owner stopped", granted, ownerStopped, nil},
		{"owner not in the snapshot", granted, ownerAbsent, nil},
		{"no plugin holds a grant", nil, ownerRuns, nil},
		{"no grant and no snapshot", nil, pluginserver.DoctorSnapshot{}, pluginserver.ErrDoctorSnapshotNotPublished},
	}
	for i := range removed {
		tc := &removed[i]
		t.Run(tc.name, func(t *testing.T) {
			store, _ := dataRPCStore(t, func(context.Context) error { return nil })
			standInPluginState(t, tc.owners, tc.snapshot, tc.snapshotErr)
			require.NoError(t, store.WriteKey(key, []byte("stale state")))

			response := keyCall(t, key)
			require.Equal(t, zePlugin.StatusDone, response.Status, response.Error)
			_, err := store.ReadKey(key)
			assert.ErrorIs(t, err, fs.ErrNotExist, "the key is gone from the live store")
		})
	}
}

// TestRunningOwnerGuardMatchesCompiledRegistrationIdentity verifies that
// runningOwnerError checks compiled registration identity
// (PluginDoctorState.RegistrationName) while naming the operator's endpoint
// alias (PluginDoctorState.Name) in the refusal and restart fix.
// VALIDATES: owned journal row 2026-11-14 (data_rpc.go) — aliased compiled
// owner blocks removal naming the alias; foreign external with matching name
// does not block removal.
// PREVENTS: an aliased plugin's runtime key being deleted under it, or a
// foreign external program blocking key cleanup by borrowing a compiled name.
func TestRunningOwnerGuardMatchesCompiledRegistrationIdentity(t *testing.T) {
	const (
		key   = "meta/test/aliased-owned"
		owner = "test-owner"
		alias = "my-owner-alias"
	)
	granted := map[string][]string{key: {owner}}

	t.Run("aliased running owner blocks delete and names alias", func(t *testing.T) {
		store, _ := dataRPCStore(t, func(context.Context) error { return nil })
		snapshot := pluginserver.DoctorSnapshot{Plugins: []pluginserver.PluginDoctorState{
			{Name: alias, RegistrationName: owner, Configured: true, HasProcess: true, Running: true},
		}}
		standInPluginState(t, granted, snapshot, nil)
		require.NoError(t, store.WriteKey(key, []byte("live state")))

		response := keyCall(t, key)
		assert.Equal(t, zePlugin.StatusError, response.Status)
		assert.Contains(t, response.Error, "delete data key: plugin "+alias+" manages "+key+" while it runs")
		assert.Contains(t, response.Error, "fix: ze request plugin restart "+alias)
		data, err := store.ReadKey(key)
		require.NoError(t, err, "the key must stay in the live store")
		assert.Equal(t, "live state", string(data))
	})

	t.Run("foreign external with matching name does not match compiled owner", func(t *testing.T) {
		store, _ := dataRPCStore(t, func(context.Context) error { return nil })
		snapshot := pluginserver.DoctorSnapshot{Plugins: []pluginserver.PluginDoctorState{
			{Name: owner, RegistrationName: "", Configured: true, HasProcess: true, Running: true},
		}}
		standInPluginState(t, granted, snapshot, nil)
		require.NoError(t, store.WriteKey(key, []byte("stale state")))

		response := keyCall(t, key)
		require.Equal(t, zePlugin.StatusDone, response.Status, response.Error)
		_, err := store.ReadKey(key)
		assert.ErrorIs(t, err, fs.ErrNotExist, "foreign external must not block removal of compiled owner key")
	})
}

// TestDataCommandsRefuseWithNoStore verifies every data RPC refuses while the
// daemon publishes no store (starting, stopping, or running with none),
// instead of reaching a nil or closed store.
// VALIDATES: R-10.
// PREVENTS: a nil dereference for a command that arrives during shutdown.
func TestDataCommandsRefuseWithNoStore(t *testing.T) {
	InstallDataRPC(nil)

	response := keyCall(t, "meta/test/state")
	assert.Equal(t, zePlugin.StatusError, response.Status)
	assert.Contains(t, response.Error, "delete data key: this daemon serves no store")
	assert.Contains(t, response.Error, "fix: ze data rm <key>")

	for _, handler := range []struct {
		name    string
		handler plugindispatch.Handler
	}{
		{"request data backup", handleDataBackup},
		{"request data restore", handleDataRestore},
	} {
		response := dataCall(t, handler.handler, "path", "/tmp/backup.zefs", "config")
		assert.Equal(t, zePlugin.StatusError, response.Status, handler.name)
		assert.Contains(t, response.Error, handler.name+": this daemon serves no store", handler.name)
	}

	repair, err := handleDataRepair(&plugindispatch.CommandContext{}, repairArgs(t, "path", "/tmp/salvage"))
	require.NoError(t, err)
	assert.Equal(t, zePlugin.StatusError, repair.Status)
	assert.Contains(t, repair.Error, "request data repair: this daemon serves no store")
	assert.Contains(t, repair.Error, "fix: ze data repair --output <path>")
}

// TestBackupRPCPath verifies AC-4's refusals through the RPC entry point:
// relative, "..", symlink, existing without force, and a store-owned name
// with or without force, each naming its rule; an absolute path is written
// and answered with path, key count and size.
// VALIDATES: AC-4, R-10.
// PREVENTS: the RPC writing a file the operator did not mean, or one the store owns.
func TestBackupRPCPath(t *testing.T) {
	store, configPath := dataRPCStore(t, func(context.Context) error { return nil })
	dir := t.TempDir()
	existing := filepath.Join(dir, "existing.zefs")
	require.NoError(t, os.WriteFile(existing, []byte("old"), 0o600))
	link := filepath.Join(dir, "link.zefs")
	require.NoError(t, os.Symlink(existing, link))
	owned := filepath.Join(filepath.Dir(configPath), "database.zefs")
	for _, refused := range []struct {
		args []string
		rule string
	}{
		{[]string{"path", "out.zefs"}, "absolute"},
		{[]string{"path", dir + "/a/../out.zefs"}, `".."`},
		{[]string{"path", link}, "symlink"},
		{[]string{"path", existing}, "exists"},
		{[]string{"path", owned}, "canonical blob"},
		{[]string{"path", owned, "force"}, "canonical blob"},
		{[]string{"path", filepath.Join(dir, "x.zefs"), "spare", "101"}, "0 to 100"},
		{[]string{"spare", "0"}, "path <absolute-file> is required"},
	} {
		response := dataCall(t, handleDataBackup, refused.args...)
		assert.Equal(t, zePlugin.StatusError, response.Status, refused.args)
		assert.Contains(t, response.Error, refused.rule, refused.args)
	}

	response := dataCall(t, handleDataBackup, "path", existing, "force")
	require.Equal(t, zePlugin.StatusDone, response.Status, response.Error)
	data, ok := response.Data.(zePlugin.Map)
	require.True(t, ok)
	assert.Equal(t, existing, data[keywordPath])
	keys, err := store.ListKeys("")
	require.NoError(t, err)
	assert.Equal(t, len(keys), data["keys"])
	info, err := os.Stat(existing)
	require.NoError(t, err)
	assert.Equal(t, info.Size(), data["bytes"])
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

// TestRestoreConfigLive verifies AC-8's order through the RPC: the artifact's
// config is staged as the candidate, the reload runs with it staged, and the
// answer names the source and the device's config.
// VALIDATES: AC-8, A-5.
// PREVENTS: a live restore writing the active config before the reload accepts it.
func TestRestoreConfigLive(t *testing.T) {
	const restored = "firewall {}\n"
	var store storage.Storage
	var configPath string
	reloaded := false
	store, configPath = dataRPCStore(t, func(context.Context) error {
		candidate, _, ok, err := storage.ReadCandidateConfig(store, configPath)
		require.NoError(t, err)
		require.True(t, ok, "the reload runs with the candidate staged")
		assert.Equal(t, restored, string(candidate))
		active, err := storage.ReadActiveConfig(store, configPath)
		require.NoError(t, err)
		assert.Equal(t, "current", string(active), "nothing is active before the reload accepts")
		reloaded = true
		return storage.PromoteCandidate(store, configPath)
	})
	source := dataArtifact(t, "other.conf", restored)

	response := dataCall(t, handleDataRestore, "path", source, "config")
	require.Equal(t, zePlugin.StatusDone, response.Status, response.Error)
	assert.True(t, reloaded)
	data, ok := response.Data.(zePlugin.Map)
	require.True(t, ok)
	assert.Equal(t, "other.conf", data["source-name"])
	assert.Equal(t, "ze.conf", data["config-name"])
	active, err := storage.ReadActiveConfig(store, configPath)
	require.NoError(t, err)
	assert.Equal(t, restored, string(active))
}

// TestRestoreConfigRejectedLeavesPointers verifies a refused reload leaves the
// active config as it was and the answer says so; a staged change, a missing
// config keyword and a name the artifact lacks are refused before staging.
// VALIDATES: AC-8.
// PREVENTS: a rejected restore reported as success, or staged over another edit.
func TestRestoreConfigRejectedLeavesPointers(t *testing.T) {
	var store storage.Storage
	var configPath string
	store, configPath = dataRPCStore(t, func(context.Context) error {
		require.NoError(t, storage.ClearCandidate(store, configPath))
		return errors.New("verify refused")
	})
	source := dataArtifact(t, "ze.conf", "firewall {}\n")

	response := dataCall(t, handleDataRestore, "path", source, "config")
	assert.Equal(t, zePlugin.StatusError, response.Status)
	assert.Contains(t, response.Error, "active config is unchanged")
	active, err := storage.ReadActiveConfig(store, configPath)
	require.NoError(t, err)
	assert.Equal(t, "current", string(active))

	for _, refused := range []struct {
		args []string
		rule string
	}{
		{[]string{"path", source}, "config keyword is required"},
		{[]string{"path", source, "config", "name", "missing.conf"}, "holds: ze.conf"},
		{[]string{"path", source, "full"}, "full-store recovery lifecycle is not installed"},
	} {
		response := dataCall(t, handleDataRestore, refused.args...)
		assert.Equal(t, zePlugin.StatusError, response.Status, refused.args)
		assert.Contains(t, response.Error, refused.rule, refused.args)
	}

	_, err = storage.WriteCandidateVersion(store, configPath, []byte("staged"), time.Now())
	require.NoError(t, err)
	response = dataCall(t, handleDataRestore, "path", source, "config")
	assert.Contains(t, response.Error, "already staged")
}

// TestRestoreClientConfigLive verifies AC-8's client target through the RPC
// entry point: a hub that serves the client writes the artifact's config as
// the client's served config, a new active version, without
// running its own reload; the write reaches the observer that pushes
// config-changed under the client's name. A daemon serving no client, and a
// hub without that client entry, refuse naming why and write nothing.
// VALIDATES: AC-8 (client target), R-4 (selection unchanged).
// PREVENTS: a client restore that reloads the hub, or writes a key no client is served from.
func TestRestoreClientConfigLive(t *testing.T) {
	const restored = "firewall {}\n"
	reloads := 0
	store, configPath := dataRPCStore(t, func(context.Context) error {
		reloads++
		return nil
	})
	clientKey := zefs.KeyFileActive.Key(managedhub.ClientConfigKey("edge"))
	_, _, err := storage.EnsureActiveVersion(store, managedhub.ClientConfigKey("edge"), []byte("served before"), time.Now().Add(-time.Second))
	require.NoError(t, err)
	artifact := dataArtifact(t, "yesterday.conf", restored)

	response := dataCall(t, handleDataRestore, "path", artifact, "config", "client", "edge")
	require.Equal(t, zePlugin.StatusError, response.Status)
	assert.Contains(t, response.Error, "client edge: this daemon serves no managed client; only a hub with a client entry under bus hub server serves one")
	requireActive(t, store, "client-edge.conf", "served before")

	var pushed []string
	store.SetWriteObserver(func(key string) {
		if name, ok := managedhub.ClientNameFromConfigKey(key); ok {
			pushed = append(pushed, name)
		}
	})
	InstallDataRPC(&DataRPCTarget{Store: store, ConfigPath: configPath, Reload: func(context.Context) error {
		reloads++
		return nil
	}, ServesClient: func(name string) bool { return name == "edge" }})

	response = dataCall(t, handleDataRestore, "path", artifact, "config", "client", "core")
	require.Equal(t, zePlugin.StatusError, response.Status)
	assert.Contains(t, response.Error, "client core: this hub has no client entry named core under bus hub server")
	assert.Empty(t, pushed)

	response = dataCall(t, handleDataRestore, "path", artifact, "config", "client", "edge")
	require.Equal(t, zePlugin.StatusDone, response.Status, response.Error)
	data, ok := response.Data.(zePlugin.Map)
	require.True(t, ok)
	assert.Equal(t, "client-edge.conf", data["config-name"])
	assert.Equal(t, "yesterday.conf", data["source-name"])
	served, err := store.ReadKey(clientKey)
	require.NoError(t, err)
	assert.Equal(t, restored, string(served))
	active, err := storage.ReadActiveConfig(store, "client-edge.conf")
	require.NoError(t, err)
	assert.Equal(t, restored, string(active), "the served config is a promoted version")
	own, err := storage.ReadActiveConfig(store, configPath)
	require.NoError(t, err)
	assert.Equal(t, "current", string(own), "the hub's own config is untouched")
	assert.Zero(t, reloads, "a client restore MUST NOT reload the hub")
	assert.Contains(t, pushed, "edge")
}

// TestManagedRestoreRequiresFilterInputDelivery exercises managed admission
// with the real restore handler and a retained sourced policy address-group dataset.
// VALIDATES: spec-config-restore-filter-inputs AC-6.
// PREVENTS: publishing a client config whose filter inputs cannot be delivered.
func TestManagedRestoreRequiresFilterInputDelivery(t *testing.T) {
	const inputConfig = `policy {
    address-group cdn {
        dns [ api.example.com ];
    }
}
firewall {
    backend kernel;
    table wan {
        family inet;
        chain inbound {
            type filter;
            hook input;
            priority 0;
            policy accept;
            term from-cdn {
                when { source-address "@cdn"; }
                then { accept; }
            }
        }
    }
}
`
	when := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC)
	ptrKey, sourcePtr, sourceDSKey, sourceDS := filterRestoreAddressGroupEntry(t, "cdn", "api.example.com", "192.0.2.8/32", "2001:db8::8/128", 9, when)
	_, priorPtr, priorDSKey, priorDS := filterRestoreAddressGroupEntry(t, "cdn", "api.example.com", "192.0.2.9/32", "2001:db8::9/128", 4, when)
	a := policygroup.DNSAnswerKey("cdn", restoreDNSName, "ipv4")
	aaaa := policygroup.DNSAnswerKey("cdn", restoreDNSName, "ipv6")
	path := filepath.Join(t.TempDir(), "backup.zefs")
	artifact, err := storage.CreateBlobPopulated(path, func(source storage.Storage) error {
		if _, err := storage.RestoreConfig(source, "router.conf", []byte(inputConfig)); err != nil {
			return err
		}
		if err := source.WriteKey(sourceDSKey, sourceDS); err != nil {
			return err
		}
		if err := source.WriteKey(a, []byte(restoreDNSA)); err != nil {
			return err
		}
		if err := source.WriteKey(aaaa, []byte(restoreDNSAAAA)); err != nil {
			return err
		}
		if err := source.WriteKey(policygroup.GenerationKey(), []byte{0, 0, 0, 9}); err != nil {
			return err
		}
		return source.WriteKey(ptrKey, sourcePtr)
	}, false, zefs.Spare(0))
	require.NoError(t, err)
	require.NoError(t, artifact.Close())

	store, configPath := dataRPCStore(t, nil)
	edge := managedhub.ClientConfigKey("edge")
	sibling := managedhub.ClientConfigKey("sibling")
	_, err = storage.RestoreConfig(store, edge, []byte("edge before"))
	require.NoError(t, err)
	_, err = storage.RestoreConfig(store, sibling, []byte("sibling before"))
	require.NoError(t, err)
	require.NoError(t, store.WriteKey(priorDSKey, priorDS))
	require.NoError(t, store.WriteKey(ptrKey, priorPtr))
	versionsBefore, err := store.ListVersions(edge)
	require.NoError(t, err)
	var published []string
	store.SetWriteObserver(func(key string) {
		if client, ok := managedhub.ClientNameFromConfigKey(key); ok {
			published = append(published, client)
		}
	})
	InstallDataRPC(&DataRPCTarget{Store: store, ConfigPath: configPath, ServesClient: func(client string) bool {
		return client == "edge" || client == "sibling"
	}})

	response := dataCall(t, handleDataRestore, "path", path, "config", "client", "edge")
	assert.Equal(t, zePlugin.StatusError, response.Status, "managed delivery lacks filtering inputs")
	assert.Contains(t, response.Error, "Cannot restore configuration router.conf to managed client edge.")
	assert.Contains(t, response.Error, "Managed delivery carries only configuration text.")
	assert.Empty(t, published)
	for _, key := range []string{a, aaaa} {
		_, err := store.ReadKey(key)
		assert.ErrorIs(t, err, fs.ErrNotExist, key)
	}
	requireActive(t, store, edge, "edge before")
	versionsAfter, err := store.ListVersions(edge)
	require.NoError(t, err)
	assert.Equal(t, versionsBefore, versionsAfter, "refusal precedes staging")
	_, _, staged, err := storage.ReadCandidateConfig(store, edge)
	require.NoError(t, err)
	assert.False(t, staged)

	const inputFree = "firewall {}\n"
	control := dataArtifact(t, "router.conf", inputFree)
	response = dataCall(t, handleDataRestore, "path", control, "config", "client", "edge")
	require.Equal(t, zePlugin.StatusDone, response.Status, response.Error)
	assert.Contains(t, published, "edge")
	assert.NotContains(t, published, "sibling")
	requireActive(t, store, edge, inputFree)
	requireActive(t, store, sibling, "sibling before")
	requireActive(t, store, configPath, "current")
	for key, want := range map[string][]byte{priorDSKey: priorDS, ptrKey: priorPtr} {
		got, err := store.ReadKey(key)
		require.NoError(t, err, key)
		assert.Equal(t, want, got, key)
	}
}

type dataClientScopeAuth struct {
	allowedDevice string
}

func (a dataClientScopeAuth) Authorize(string, string, string, bool) bool {
	return true
}

func (a dataClientScopeAuth) AuthorizeLocalScope(_, cmd string, args []string, _ bool) bool {
	wantCmd, wantShape := aaa.FleetDeviceReadTokens(a.allowedDevice)
	if cmd != wantCmd {
		return false
	}
	return slices.Equal(args, wantShape)
}

// VALIDATES: update data config, request data config rollback, and request data
// restore enforce FleetDeviceScope on managed client targets before consulting
// ServesClient.
// PREVENTS: out-of-scope operators mutating client configs or probing declared
// managed client names via unserved-client error messages.
func TestDataRPCManagedClientScopeBeforeServesClient(t *testing.T) {
	store, configPath := dataRPCStore(t, func(context.Context) error { return nil })
	var servesCalls []string
	InstallDataRPC(&DataRPCTarget{
		Store:      store,
		ConfigPath: configPath,
		ServesClient: func(name string) bool {
			servesCalls = append(servesCalls, name)
			return name == "edge" || name == "core"
		},
	})

	const cfgText = "firewall {}\n"
	b64 := base64.StdEncoding.EncodeToString([]byte(cfgText))
	artifact := dataArtifact(t, "edge.conf", cfgText)

	edgeOnlyCtx := &plugindispatch.CommandContext{
		Username:       "edge-op",
		Authorizer:     dataClientScopeAuth{allowedDevice: "edge"},
		RequestContext: sourceaccess.WithCommitOrigin(t.Context(), sourceaccess.LocalCommitOrigin()),
	}

	// Unauthorized existing ("core") and non-existent ("missing") clients MUST
	// both be refused before ServesClient is consulted.
	rollbackDefs := []command.ArgDef{
		commandtest.Must(command.NewStringArg(keywordName, nil, nil, command.ArgOptions{})),
		commandtest.Must(command.NewStringArg("revision", nil, nil, command.ArgOptions{})),
	}
	for _, client := range []string{"core", "missing"} {
		clientKey := managedhub.ClientConfigKey(client)

		upResp, err := handleDataConfigUpdate(edgeOnlyCtx, looseConfigArgs(t, clientKey, b64))
		require.NoError(t, err)
		require.Equal(t, zePlugin.StatusError, upResp.Status)
		assert.Contains(t, upResp.Error, "may not manage configuration for client "+client)

		rbArgs, vErr := command.ValidateArgs([]string{keywordName, clientKey, "revision", "1"}, rollbackDefs, nil)
		require.NoError(t, vErr)
		rbResp, err := handleDataConfigRollback(edgeOnlyCtx, rbArgs)
		require.NoError(t, err)
		require.Equal(t, zePlugin.StatusError, rbResp.Status)
		assert.Contains(t, rbResp.Error, "may not roll back configuration for managed client "+client)

		rsResp, err := handleDataRestore(edgeOnlyCtx, commandtest.Args("path", artifact, "config", "client", client))
		require.NoError(t, err)
		require.Equal(t, zePlugin.StatusError, rsResp.Status)
		assert.Contains(t, rsResp.Error, "may not restore configuration for client "+client)
	}
	assert.Empty(t, servesCalls, "unauthorized client operations must fail before consulting ServesClient")

	// Authorized client ("edge") reaches ServesClient and succeeds on restore/update.
	rsResp, err := handleDataRestore(edgeOnlyCtx, commandtest.Args("path", artifact, "config", "client", "edge"))
	require.NoError(t, err)
	require.Equal(t, zePlugin.StatusDone, rsResp.Status, rsResp.Error)
	assert.Contains(t, servesCalls, "edge")
}
