// Design: docs/architecture/hub-architecture.md -- hub-owned Stage 2 management plane independent of BGP lifecycle
// Related: infra_setup.go -- setupHubManagement, startHubManagement, infraSetup
// Related: main_reload.go -- runReloadContext Zone 2 -> 3 ManagementApplyHook

package hub

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// sshTestConfigTree builds a minimal *zeconfig.Tree with an environment/ssh
// block suitable for unit tests without requiring a YANG parse or ze_ssh tag.
func sshTestConfigTree(listenIP, listenPort, hostKeyPath string) *zeconfig.Tree {
	tree := zeconfig.NewTree()
	sshNode := tree.GetOrCreateContainer("environment").GetOrCreateContainer("ssh")
	entry := zeconfig.NewTree()
	if listenIP == "" {
		listenIP = "127.0.0.1"
	}
	entry.Set("ip", listenIP)
	if listenPort != "" {
		entry.Set("port", listenPort)
	}
	sshNode.AddListEntry("server", "main", entry)
	if hostKeyPath != "" {
		sshNode.Set("host-key", hostKeyPath)
	}
	return tree
}

type fakeHubManagedSSH struct {
	mu               sync.Mutex
	addrs            []string
	reconfigureCalls int
	stops            atomic.Int64
	sourceAccess     *sourceaccess.Policy
}

func (f *fakeHubManagedSSH) Address() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.addrs) == 0 {
		return "127.0.0.1:2222"
	}
	return f.addrs[0]
}

func (f *fakeHubManagedSSH) Stop(context.Context) error {
	f.stops.Add(1)
	return nil
}

func (f *fakeHubManagedSSH) Addresses() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.addrs))
	copy(out, f.addrs)
	return out
}

func (f *fakeHubManagedSSH) Reconfigure(_ context.Context, newAddrs []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reconfigureCalls++
	f.addrs = append([]string(nil), newAddrs...)
	return nil
}

func (f *fakeHubManagedSSH) SetSourceAccess(p *sourceaccess.Policy) {
	f.mu.Lock()
	f.sourceAccess = p
	f.mu.Unlock()
}

// TestHubSSHIndependentOfBGPLifecycle verifies that SSH and AAA are owned by
// the hub at Stage 2, start identically without BGP, survive BGP reactor
// attach/reload/stop with zero SSH rebuild or teardown, wire lazy login
// warnings dynamically, and only stop when the hub's plugin server stops.
func TestHubSSHIndependentOfBGPLifecycle(t *testing.T) {
	resetAAABundleForTest(t)

	originalBuild := sshBuild
	t.Cleanup(func() {
		sshBuild = originalBuild
		infra.SetHook(nil)
	})

	var buildCount atomic.Int64
	var capturedInputs *sshBuildInputs
	fakeSSH := &fakeHubManagedSSH{addrs: []string{"127.0.0.1:2222"}}
	sshBuild = func(in *sshBuildInputs) sshServer {
		buildCount.Add(1)
		capturedInputs = in
		return fakeSSH
	}

	operator := authWiringBcryptUser(t, "hub-secret", "admin")
	coord := plugin.NewCoordinator(map[string]any{})
	apiServer, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, coord)
	require.NoError(t, err)
	t.Cleanup(apiServer.Stop)

	lm := newListenerMigrator()
	tree := sshTestConfigTree("127.0.0.1", "2222", "")
	mgmt := setupHubManagement(apiServer, hubManagementConfig{
		ConfigTree: tree,
		Mutations:  &configMutationOwner{},
		LiveUsers: func() ([]aaa.UserCredential, error) {
			return []aaa.UserCredential{operator}, nil
		},
		LM: lm,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, apiServer.StartWithContext(ctx))
	require.NoError(t, apiServer.WaitForStartupComplete(ctx))

	// Stage 2 built SSH exactly once without any BGP reactor, installed AAA
	// bundle and dispatcher authorizer, and attached SSH to listenerMigrator.
	assert.Equal(t, int64(1), buildCount.Load(), "Stage 2 must start SSH once without waiting for BGP")
	require.Same(t, fakeSSH, mgmt.SSH())
	require.Same(t, fakeSSH, lm.sshHandle())
	bootBundle := aaaBundle.Load()
	require.NotNil(t, bootBundle, "Stage 2 must install the hub AAA bundle")
	require.NotNil(t, capturedInputs)
	assert.Same(t, apiServer, capturedInputs.APIServer)
	assert.Empty(t, mgmt.callbacks.CollectLoginWarnings(nil), "no reactor warnings before BGP attaches")

	// Simulate BGP starting later in Stage 3 and invoking infra.Run: must attach
	// reactor lifecycle + lazy login warnings WITHOUT rebuilding AAA or SSH.
	r := &daemonRestartReactor{dispatcher: apiServer.Dispatcher()}
	wantWarning := infra.LoginWarning{Message: "prefix threshold reached", Command: "show bgp"}
	infra.Run(infra.HookParams{
		Reactor:   r,
		APIServer: func() *pluginserver.Server { return apiServer },
		CollectLoginWarnings: func(plugin.ReactorIntrospector) []infra.LoginWarning {
			return []infra.LoginWarning{wantWarning}
		},
		FormatResponseData: func(any) string { return "bgp-formatted" },
	})
	require.NotNil(t, r.postStart)
	r.postStart()

	assert.Equal(t, int64(1), buildCount.Load(), "BGP attaching must never create a second SSH server")
	assert.Same(t, bootBundle, aaaBundle.Load(), "BGP attaching must never rebuild or replace the AAA bundle")
	assert.Zero(t, fakeSSH.stops.Load(), "BGP attaching must never stop SSH")
	assert.Equal(t, []infra.LoginWarning{wantWarning}, mgmt.callbacks.CollectLoginWarnings(nil),
		"lazy login warnings must activate once BGP attaches")
	assert.Equal(t, "bgp-formatted", mgmt.callbacks.FormatResponseData("ignored"))

	// Simulate BGP reload (re-entering infra.Run) and BGP stop: SSH still untouched.
	infra.Run(infra.HookParams{
		Reactor:   r,
		APIServer: func() *pluginserver.Server { return apiServer },
	})
	r.StopForRestart()
	assert.Equal(t, int64(1), buildCount.Load(), "BGP reload must not rebuild SSH")
	assert.Zero(t, fakeSSH.stops.Load(), "BGP stopping must not stop hub-owned SSH")

	// Live reload with unchanged SSH does not touch the SSH listener.
	cp := zeconfig.NewProvider()
	unchangedTree := sshTestConfigTree("127.0.0.1", "2222", "")
	unchangedMap := unchangedTree.ToRunningMap()
	applyLoadedTreeToProvider(cp, unchangedMap)
	coord.SetConfigTree(unchangedMap)
	require.NoError(t, runReload(apiServer, cp, func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
		return unchangedMap, unchangedTree, nil, nil
	}, lm))
	assert.Zero(t, fakeSSH.reconfigureCalls, "live reload without SSH change must not reconfigure SSH")

	// Live reload changing SSH listener migrates SSH once at Zone 2 -> 3 and
	// rolls back cleanly if a later step (such as web TLS update) fails.
	changedTree := sshTestConfigTree("127.0.0.1", "2223", "")
	changedMap := changedTree.ToRunningMap()
	lm.setWebTLS(&fakeTLSUpdatable{err: errors.New("injected late reload failure")})
	err = runReload(apiServer, cp, func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
		return changedMap, changedTree, nil, nil
	}, lm)
	require.Error(t, err)
	assert.Equal(t, []string{"127.0.0.1:2222"}, fakeSSH.Addresses(),
		"failed reload after Zone 2 -> 3 SSH migration must restore prior SSH listen address")

	// Succeeding reload migrates SSH exactly once (not duplicated by reloadListenersExcludingSSH).
	fakeSSH.mu.Lock()
	fakeSSH.reconfigureCalls = 0
	fakeSSH.mu.Unlock()
	lm.setWebTLS(nil)
	require.NoError(t, runReload(apiServer, cp, func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
		return changedMap, changedTree, nil, nil
	}, lm))
	assert.Equal(t, []string{"127.0.0.1:2223"}, fakeSSH.Addresses())
	assert.Equal(t, 1, fakeSSH.reconfigureCalls, "SSH must migrate once at Zone 2 -> 3, never twice")

	// Only stopping the hub plugin server tears down SSH.
	apiServer.Stop()
	assert.Equal(t, int64(1), fakeSSH.stops.Load(), "hub shutdown must stop SSH cleanly via apiServer.OnStop")

	// Verify local authz type usage stays valid even without SSH tag.
	_ = authz.NewStore()
}

// TestStageAPIAuthRestorePreservesCredentialsAfterLocalIdentityRollback guards
// against the interaction between stageAPIAuthentication and Zone 2 -> 3
// restoreManagementLocalIdentity: if a reload stages local SSH/AAA identity at
// Zone 2 -> 3, then stages fail-closed API authentication for listener
// migration, and then rolls back (restoring local identity first, then
// restoring listeners and calling restoreIdentity), the prior API
// authentication state MUST be restored rather than left stuck at
// {Required: true}.
func TestStageAPIAuthRestorePreservesCredentialsAfterLocalIdentityRollback(t *testing.T) {
	resetAAABundleForTest(t)

	// Exercise non-default listenIP and hostKeyPath on sshTestConfigTree so
	// compile-out flavors without ze_ssh also exercise all parameters.
	altTree := sshTestConfigTree("127.0.0.2", "2225", "/tmp/test-host-key")
	require.NotNil(t, altTree)

	origUser := authWiringBcryptUser(t, "orig-secret", "admin")
	candUser := authWiringBcryptUser(t, "cand-secret", "admin")
	origAuthHeader := "Bearer " + origUser.Name + ":orig-secret"
	origIdentity := newAcceptedLocalIdentity([]aaa.UserCredential{origUser}, nil, nil, "")
	publishAcceptedLocalIdentity(origIdentity)
	origAuth := liveAcceptedAPIAuthentication()
	require.NotNil(t, origAuth.Authenticate)
	_, ok := origAuth.Authenticate(origAuthHeader, "rest")
	require.True(t, ok, "initial accepted API user must authenticate")

	// 1. Zone 2 -> 3 stages candidate local identity.
	candIdentity := newAcceptedLocalIdentity([]aaa.UserCredential{candUser}, nil, nil, "")
	prior := stageManagementLocalIdentity(candIdentity)
	require.Same(t, origIdentity, prior)
	stagedLocalAuth := liveAcceptedAPIAuthentication()
	require.NotNil(t, stagedLocalAuth.Authenticate,
		"staging local identity must preserve accepted API auth until listener migration")
	_, ok = stagedLocalAuth.Authenticate(origAuthHeader, "rest")
	require.True(t, ok)

	// 2. Listener migration stages fail-closed API authentication.
	restoreAPI := stageAPIAuthentication()
	assert.True(t, apiAuthStaged.Load())
	assert.True(t, liveAcceptedAPIAuthentication().Required)
	assert.Nil(t, liveAcceptedAPIAuthentication().Authenticate)

	// 3. Listener migration fails -> rollback calls restoreManagementLocalIdentity
	// while apiAuthStaged is still true (preserving fail-closed API gate until
	// listeners roll back).
	restoreManagementLocalIdentity(prior)
	assert.True(t, apiAuthStaged.Load())
	assert.Nil(t, liveAcceptedAPIAuthentication().Authenticate,
		"API auth must remain fail-closed until listener rollback completes")

	// 4. Listener rollback succeeds -> deferred restoreAPI runs and MUST restore
	// the prior accepted API authentication onto the restored local identity.
	restoreAPI()
	assert.False(t, apiAuthStaged.Load())
	restoredAuth := liveAcceptedAPIAuthentication()
	require.NotNil(t, restoredAuth.Authenticate,
		"restoring API auth after local identity rollback must restore prior API authenticator")
	_, ok = restoredAuth.Authenticate(origAuthHeader, "rest")
	assert.True(t, ok, "restored API authenticator must accept the prior API user")
	users, err := liveAcceptedLocalUsers()
	require.NoError(t, err)
	require.Len(t, users, 1)
	assert.Equal(t, origUser.Name, users[0].Name)
}
