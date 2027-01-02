// Design: docs/architecture/fleet-config.md -- what a device lets its hub run
// Related: data_rpc_relayed.go -- the refusals of a hub
package cli

import (
	"context"
	"encoding/base64"
	"io"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/pkg/zefs"
)

// VALIDATES: AC-19 on the device: `update data key` and `delete data key` sent by
// the hub leave each key of the link to it as it is, with the reason and the command to
// run on the device. A local user still changes that key, and the hub still
// changes another one.
// PREVENTS: a hub that ends the management of a device through the raw key, which
// `request fleet disable` refuses it, and a refusal that also stops a local user.
//
// MUTATION: drop the call of hubLinkFromHubError from handleDataKeyUpdate or
// from handleDataKeyDelete: that command changes the flag. Answer true from
// sentByHub: the local rows are refused. Drop the comparison of the key: the row
// of the other key is refused.
func TestManagedFlagRefusedToAHub(t *testing.T) {
	const flag = "true\n"
	content := base64.StdEncoding.EncodeToString([]byte("false\n"))
	managedKey := zefs.KeyInstanceManaged.Pattern
	commands := map[string]func(t *testing.T, surface, key string) *zePlugin.Response{
		pathUpdateDataKey: func(t *testing.T, surface, key string) *zePlugin.Response {
			t.Helper()
			response, err := handleDataKeyUpdate(&plugindispatch.CommandContext{Surface: surface}, updateArgs(t, key, keywordContent, content))
			require.NoError(t, err)
			return response
		},
		pathDeleteDataKey: func(t *testing.T, surface, key string) *zePlugin.Response {
			t.Helper()
			response, err := handleDataKeyDelete(&plugindispatch.CommandContext{Surface: surface}, keyArgs(t, key))
			require.NoError(t, err)
			return response
		},
	}
	for path, call := range commands {
		for name, tc := range map[string]struct {
			surface string
			key     string
			refused bool
		}{
			"hub, managed flag":     {managedhub.RelaySurface, managedKey, true},
			"hub, device name":      {managedhub.RelaySurface, zefs.KeyInstanceName.Pattern, true},
			"hub, admin disabled":   {managedhub.RelaySurface, zefs.KeyInstanceAdminDisabled.Pattern, true},
			"hub, baseline version": {managedhub.RelaySurface, zefs.KeyManagedBaseVersion.Pattern, true},
			"hub, chain state":      {managedhub.RelaySurface, zefs.KeyManagedChainState.Pattern, true},
			"hub, managed prefix":   {managedhub.RelaySurface, "meta/managed/future-key", true},
			"hub, first DNS":        {managedhub.RelaySurface, zefs.KeyManagedFirstStartDNS.Pattern, true},
			"hub, its address":      {managedhub.RelaySurface, zefs.KeyManagedHubAddress.Pattern, true},
			"hub, its secret":       {managedhub.RelaySurface, zefs.KeyManagedHubToken.Pattern, true},
			"hub, its root":         {managedhub.RelaySurface, zefs.KeyManagedHubCA.Pattern, true},
			"hub, its trust":        {managedhub.RelaySurface, zefs.KeyManagedHubTrust.Pattern, true},
			"local, hub root":       {"ssh", zefs.KeyManagedHubCA.Pattern, false},
			"local, base version":   {"ssh", zefs.KeyManagedBaseVersion.Pattern, false},
			"hub, another key":      {managedhub.RelaySurface, updateTestKey, false},
			"local, managed flag":   {"ssh", managedKey, false},
			"no surface":            {"", managedKey, false},
		} {
			t.Run(path+"/"+name, func(t *testing.T) {
				store, _ := dataRPCStore(t, func(context.Context) error { return nil })
				require.NoError(t, store.WriteKey(tc.key, []byte(flag)))

				response := call(t, tc.surface, tc.key)

				if !tc.refused {
					require.Equal(t, zePlugin.StatusDone, response.Status, response.Error)
					stored, err := store.ReadKey(tc.key)
					if err == nil {
						assert.Equal(t, "false\n", string(stored), "the key was not changed")
					}
					return
				}
				require.Equal(t, zePlugin.StatusError, response.Status)
				assert.Contains(t, response.Error, path+": a hub may not change "+tc.key+" on a device")
				assert.Contains(t, response.Error, "the hub could then not put the device back")
				fix := "fix: log in to the device, then run the same command there"
				if tc.key == managedKey {
					fix = "fix: log in to the device, then run: ze request fleet disable"
				}
				assert.Contains(t, response.Error, fix)
				stored, err := store.ReadKey(tc.key)
				require.NoError(t, err)
				assert.Equal(t, flag, string(stored), "the hub changed the key")
			})
		}
	}

	t.Run("relay identity without relay surface is still refused", func(t *testing.T) {
		store, _ := dataRPCStore(t, func(context.Context) error { return nil })
		require.NoError(t, store.WriteKey(zefs.KeyManagedBaseVersion.Pattern, []byte(flag)))
		response, err := handleDataKeyDelete(&plugindispatch.CommandContext{Username: relayIdentity, Surface: "ssh"}, keyArgs(t, zefs.KeyManagedBaseVersion.Pattern))
		require.NoError(t, err)
		require.Equal(t, zePlugin.StatusError, response.Status)
		assert.Contains(t, response.Error, pathDeleteDataKey+": a hub may not change "+zefs.KeyManagedBaseVersion.Pattern+" on a device")
	})
}

// VALIDATES: `delete data key` sent by the hub leaves each part of the local
// administrator's login as it is, and says what to run on the device. A local user
// still removes it.
// PREVENTS: a hub that takes away the only way into a device that lost its hub.
//
// MUTATION: drop the call of localLoginFromHubError from handleDataKeyDelete: the
// hub removes the key.
func TestLocalLoginRemovalRefusedToAHub(t *testing.T) {
	const login = "kept"
	for _, key := range []string{
		zefs.KeyLocalAdminUsername.Pattern,
		zefs.KeyLocalAdminPassword.Pattern,
		zefs.KeyLocalAdminAuthorizedKeys.Pattern,
	} {
		t.Run(key, func(t *testing.T) {
			store, _ := dataRPCStore(t, func(context.Context) error { return nil })
			require.NoError(t, store.WriteKey(key, []byte(login)))

			response, err := handleDataKeyDelete(&plugindispatch.CommandContext{Surface: managedhub.RelaySurface}, keyArgs(t, key))
			require.NoError(t, err)
			require.Equal(t, zePlugin.StatusError, response.Status)
			assert.Contains(t, response.Error, pathDeleteDataKey+": a hub may not change "+key+" on a device")
			assert.Contains(t, response.Error, "fix: log in to the device, then run the same command there")
			stored, err := store.ReadKey(key)
			require.NoError(t, err)
			assert.Equal(t, login, string(stored), "the hub removed the key")

			response, err = handleDataKeyDelete(&plugindispatch.CommandContext{Surface: "ssh"}, keyArgs(t, key))
			require.NoError(t, err)
			require.Equal(t, zePlugin.StatusDone, response.Status, response.Error)
		})
	}
}

// VALIDATES: `update data key` sent by the hub leaves each part of the local
// administrator's login as it is, and says what to run on the device. A local
// user still writes it.
// PREVENTS: a hub that overwrites the local administrator's login with an
// unreadable value and leaves the device with no local administrator.
//
// MUTATION: drop the call of localLoginFromHubError from handleDataKeyUpdate:
// the hub writes the key.
func TestLocalLoginWriteRefusedToAHub(t *testing.T) {
	const login = "kept"
	encoded := base64.StdEncoding.EncodeToString([]byte("new"))
	for _, key := range []string{
		zefs.KeyLocalAdminUsername.Pattern,
		zefs.KeyLocalAdminPassword.Pattern,
		zefs.KeyLocalAdminAuthorizedKeys.Pattern,
	} {
		t.Run(key, func(t *testing.T) {
			store, _ := dataRPCStore(t, func(context.Context) error { return nil })
			require.NoError(t, store.WriteKey(key, []byte(login)))

			response, err := handleDataKeyUpdate(&plugindispatch.CommandContext{Surface: managedhub.RelaySurface},
				updateArgs(t, key, keywordContent, encoded))
			require.NoError(t, err)
			require.Equal(t, zePlugin.StatusError, response.Status)
			assert.Contains(t, response.Error, pathUpdateDataKey+": a hub may not change "+key+" on a device")
			assert.Contains(t, response.Error, "fix: log in to the device, then run the same command there")
			stored, err := store.ReadKey(key)
			require.NoError(t, err)
			assert.Equal(t, login, string(stored), "the hub changed the key")

			response, err = handleDataKeyUpdate(&plugindispatch.CommandContext{Username: relayIdentity, Surface: "ssh"},
				updateArgs(t, key, keywordContent, encoded))
			require.NoError(t, err)
			require.Equal(t, zePlugin.StatusError, response.Status)

			response, err = handleDataKeyUpdate(&plugindispatch.CommandContext{Surface: "ssh"},
				updateArgs(t, key, keywordContent, encoded))
			require.NoError(t, err)
			require.Equal(t, zePlugin.StatusDone, response.Status, response.Error)
			stored, err = store.ReadKey(key)
			require.NoError(t, err)
			assert.Equal(t, "new", string(stored), "the local user did not change the key")
		})
	}
}

// VALIDATES: AC-19 on the device: a hub restores no whole store, by the path of a
// backup or from an artifact another command writes: nothing is staged, the
// artifact is not read, and the daemon does not restart.
// PREVENTS: a hub that replaces the managed flag, the address of the hub and the
// secret for it with those of a backup.
//
// MUTATION: drop the call of fullRestoreFromHubError from acceptFullRestore: both
// forms are accepted.
func TestFullRestoreRefusedToAHub(t *testing.T) {
	_, dir := fullRestoreOwner(t)
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(server.Stop)
	server.SetRestartFunc(func() { t.Error("the hub restarted the daemon") })
	hub := func() *plugindispatch.CommandContext {
		return &plugindispatch.CommandContext{
			Server: server, Username: "operator", Sender: zePlugin.OperatorSender(), Surface: managedhub.RelaySurface,
		}
	}
	refused := func(t *testing.T, response *zePlugin.Response) {
		t.Helper()
		require.Equal(t, zePlugin.StatusError, response.Status)
		assert.Contains(t, response.Error, "a hub may not restore the whole store of a device")
		assert.Contains(t, response.Error, "fix: log in to the device, then run: ze request data restore path <backup-file> full")
		response.TransportComplete()
		stages, err := filepath.Glob(filepath.Join(dir, "database.recovery-tmp-*"))
		require.NoError(t, err)
		assert.Empty(t, stages, "the refused restore left a stage")
	}

	t.Run("backup file", func(t *testing.T) {
		path := dataArtifact(t, "router.conf", "replacement")
		response, err := fullRestoreDispatcher(t).Dispatch(hub(), "request data restore path "+path+" full")
		require.NoError(t, err)
		refused(t, response)
	})

	t.Run("artifact writer", func(t *testing.T) {
		response, err := AcceptFullRestoreWriter(hub(), func(io.Writer) error {
			t.Error("the artifact was read for a restore the device refuses")
			return assert.AnError
		})
		require.NoError(t, err)
		refused(t, response)
	})
}
