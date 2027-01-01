// Design: docs/architecture/plugin-manager-wiring.md -- the plugin startup owns its own limits
// Overview: startup_wait.go -- the waits under test

package hub

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	zepki "github.com/ze-software/ze/internal/component/pki"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
)

// slowStartup is as long as a plugin may take that uses a declared
// apply-budget of 210 seconds.
const slowStartup = 210 * time.Second

// TestConfigChangeWaitsAsLongAsTheStartup asks for a configuration change
// while the plugins still start, through each of the three entry points that
// wait for them. The startup never answers, so only the request's own limit
// can end the wait. The time is the bubble's, so the test does not sleep.
//
// VALIDATES: a commit, `request reload` and a live restore wait until their
// caller gives up, and the answer says that the plugins had not started.
// PREVENTS: a fixed limit in the hub that refuses a commit made while a plugin
// uses the time it declared.
func TestConfigChangeWaitsAsLongAsTheStartup(t *testing.T) {
	entries := []struct {
		name   string
		change func(ctx context.Context, s *pluginserver.Server) error
	}{
		{"commit", func(ctx context.Context, s *pluginserver.Server) error {
			return newCommitReloadFunc(s.WaitForStartupComplete, s, nil, nil, nil, "", nil, nil)(ctx)
		}},
		{"request reload", func(ctx context.Context, s *pluginserver.Server) error {
			return newRequestReloadFunc(&reloadGate{}, &sync.Mutex{}, s.WaitForStartupComplete, nil, s, nil, nil, nil, "", nil, nil)(ctx)
		}},
		{"live restore", func(ctx context.Context, s *pluginserver.Server) error {
			_, err := newLiveFilterRestoreFunc(s, nil, "", nil, nil, &configMutationOwner{}, &sync.Mutex{}, zepki.LocalCASource{})(ctx, storage.RestoreSelection{})
			return err
		}},
	}
	for _, entry := range entries {
		t.Run(entry.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, &reloadTestReactor{})
				require.NoError(t, err)
				defer server.Stop()
				ctx, cancel := context.WithTimeout(context.Background(), slowStartup)
				defer cancel()

				begun := time.Now()
				err = entry.change(ctx, server)

				require.ErrorIs(t, err, context.DeadlineExceeded)
				require.Equal(t, slowStartup, time.Since(begun), "only the caller's own limit may end the wait")
				refusal, ok := errors.AsType[*opererr.Error](err)
				require.True(t, ok, "the answer must be an operator error, got %v", err)
				require.Contains(t, refusal.Problem(), "ze had not finished starting its plugins")
			})
		})
	}
}

// TestConfigChangeNamesTheStartupThatFailed asks for a change during a start
// that then fails.
//
// VALIDATES: the change is refused with the cause of the failed start.
// PREVENTS: reading a failed start as a request that ran out of time.
func TestConfigChangeNamesTheStartupThatFailed(t *testing.T) {
	cause := errors.New("plugin vpp failed during startup at stage Config")

	err := waitStartedForChange(t.Context(), func(context.Context) error { return cause })

	require.ErrorIs(t, err, cause)
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok)
	require.Contains(t, refusal.Problem(), "ze could not start its plugins")
}

// TestFailedStartRefusesAWaitingWrite makes a configuration write while the
// plugins start, and then the start fails. A stop hook waits for the answer of
// that write, as the stop of the SSH server waits for its sessions.
//
// VALIDATES: the stop refuses the write before it runs its hooks, and says that
// ze is stopping.
// PREVENTS: a session that waits for the boot record and holds the stop of a ze
// that will never make that record.
func TestFailedStartRefusesAWaitingWrite(t *testing.T) {
	resetAAABundleForTest(t)
	resetServicesNotStarted()
	t.Cleanup(resetServicesNotStarted)
	clearAPIEnv(t)
	withCleanRegistry(t)
	t.Chdir(t.TempDir())
	oldDir := env.Get("ze.config.dir")
	require.NoError(t, env.Set("ze.config.dir", t.TempDir()))
	t.Cleanup(func() { require.NoError(t, env.Set("ze.config.dir", oldDir)) })
	previousServer := registry.GetPluginServer()
	t.Cleanup(func() { registry.SetPluginServer(previousServer) })
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })

	store := pushedTryStore(t)()
	const name = "hub-failed-start-probe"
	// Each channel holds one answer, so nothing here blocks a plugin that ends.
	written := make(chan error, 1)
	early := make(chan error, 1)
	inHook := make(chan error, 1)
	require.NoError(t, registry.Register(registry.Registration{
		Name:        name,
		Description: "ends without declaring itself while a configuration write waits",
		CLIHandler:  func([]string) int { return 0 },
		RunEngine: func(net.Conn) int {
			go func() {
				_, err := storage.WriteCandidateVersion(store, pushedTryName, []byte("set system log level debug\n"), time.Now())
				written <- err
			}()
			select {
			case err := <-written:
				early <- err
				return 1
			case <-time.After(50 * time.Millisecond):
			}
			server, ok := registry.GetPluginServer().(*pluginserver.Server)
			if !ok {
				early <- errors.New("the registry holds no plugin server")
				return 1
			}
			_, err := server.OnStop(func() error {
				select {
				case err := <-written:
					inHook <- err
				case <-time.After(5 * time.Second):
					inHook <- errors.New("the write still waits while ze stops")
				}
				return nil
			})
			if err != nil {
				early <- err
			}
			return 1
		},
	}))

	config := []byte("bus { endpoint probe { internal " + name + "; } }\n")
	exit := runYANGConfig(store, pushedTryName, config, nil, 0, -1,
		false, false, "", false, "", "", false, nil)

	require.Equal(t, 1, exit)
	select {
	case err := <-early:
		t.Fatalf("the write did not wait for the start: %v", err)
	default:
	}
	select {
	case err := <-inHook:
		require.ErrorContains(t, err, "ze is stopping")
	default:
		t.Fatal("the stop ran no hook")
	}
}
