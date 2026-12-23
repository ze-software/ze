package hub

import (
	"errors"
	"io"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/env"
)

// captureHubStderr reads what a boot writes to stderr while fn runs.
//
// crashlog.Init runs FIRST, and the daemon is why. It replaces os.Stderr with a
// pipe of its own and relays every line to the descriptor it saved, and it does
// that work inside a sync.Once. The daemon arms it as the first statement of
// main (cmd/ze/dispatch.go), so by the time a boot reaches
// the crashes boot effect (registry.RunBootEffects -> crashes.HarvestAtBoot ->
// crashlog.HarvestKernelCrashes -> Init) the Once is
// spent and nothing moves. A test binary has no such main, so that lazy Init
// fires mid-boot instead: it took os.Stderr off this pipe part-way through and
// sent the rest of the boot to the terminal, where the assertion could not see
// it. Arming it here gives the test the daemon's own ordering.
func captureHubStderr(t *testing.T, fn func()) string {
	t.Helper()
	crashlog.Init()
	originalStderr := os.Stderr
	r, w, err := os.Pipe()
	require.NoError(t, err, "stderr pipe")
	os.Stderr = w
	defer func() { os.Stderr = originalStderr }()

	type captureResult struct {
		data []byte
		err  error
	}
	captured := make(chan captureResult, 1)
	go func() {
		data, readErr := io.ReadAll(r)
		captured <- captureResult{data: data, err: readErr}
	}()

	fn()

	require.NoError(t, w.Close())
	os.Stderr = originalStderr
	result := <-captured
	require.NoError(t, result.err)
	require.NoError(t, r.Close())
	return string(result.data)
}

// systemRootWith builds the `system` root exactly as the daemon holds it: the
// map form config.Tree.ToMap() produces and applyLoadedTreeToProvider writes
// into the shared ConfigProvider on every applied reload.
func systemRootWith(names ...string) map[string]any {
	users := make(map[string]any, len(names))
	for _, name := range names {
		users[name] = map[string]any{"password": "$2a$10$" + name, "profile": "admin"}
	}
	return map[string]any{"authentication": map[string]any{"user": users}}
}

func userNames(t *testing.T, cp *zeconfig.Provider) []string {
	t.Helper()
	users, err := liveConfigUsers(cp)
	require.NoError(t, err)
	names := make([]string, 0, len(users))
	for _, u := range users {
		names = append(names, u.Name)
	}
	return names
}

// VALIDATES: liveConfigUsers answers from the provider as it stands at the
// moment of each boot or reload staging read.
// PREVENTS: a candidate identity generation being assembled from stale provider
// roots.
func TestLiveConfigUsersFollowsTheProvider(t *testing.T) {
	cp := zeconfig.NewProvider()
	cp.SetRoot("system", systemRootWith("alice", "bob"))
	assert.Equal(t, []string{"alice", "bob"}, userNames(t, cp))

	// A reload that deletes bob.
	cp.SetRoot("system", systemRootWith("alice"))
	assert.Equal(t, []string{"alice"}, userNames(t, cp),
		"a user the reload removed must be gone from the next answer")

	// A reload that adds carol back alongside alice.
	cp.SetRoot("system", systemRootWith("alice", "carol"))
	assert.Equal(t, []string{"alice", "carol"}, userNames(t, cp))
}

// VALIDATES: an absent system root is REPORTED as such, and is distinguishable
// from a system root that declares no users. Both answer with no users; only
// one of them is a configuration somebody wrote.
// PREVENTS: the fault this reader actually has arriving silently. Provider.Get
// answers a missing root with an empty map and a nil error, so a root the
// daemon lost and a config with no users were one indistinguishable answer, and
// the guard reading users out of it could not say which it had.
func TestLiveConfigUsersReportsAnAbsentSystemRoot(t *testing.T) {
	cp := zeconfig.NewProvider()

	users, err := liveConfigUsers(cp)
	require.ErrorIs(t, err, errNoSystemConfigRoot, "no system root at all must say so")
	assert.Empty(t, users)

	// A system root that exists and declares no users is the other fact, and it
	// is not an error.
	cp.SetRoot("system", map[string]any{"authentication": map[string]any{}})
	users, err = liveConfigUsers(cp)
	require.NoError(t, err, "a system root that declares no users is a configuration, not a fault")
	assert.Empty(t, users)

	cp.SetRoot("system", systemRootWith("alice"))
	require.Len(t, userNames(t, cp), 1)

	cp.DeleteRoot("system")
	_, err = liveConfigUsers(cp)
	require.ErrorIs(t, err, errNoSystemConfigRoot,
		"a reload that drops the whole system root must report the root, not an empty list")
}

// VALIDATES: AC-7 through the sentinel. A configuration with no system block is
// legal, and the zefs power user keeps authenticating through it.
// PREVENTS: the absent-root report being treated as a read failure, which would
// deny every local login on a config that simply declares no users.
func TestLiveLocalUsersKeepsPowerUsersWithNoSystemRoot(t *testing.T) {
	cp := zeconfig.NewProvider()
	zefs := []authz.UserConfig{{Name: "zeadmin", Hash: "$2a$10$zeadmin"}}

	live := liveLocalUsers(zefs, func() ([]authz.UserConfig, error) { return liveConfigUsers(cp) }, nil)

	users, err := live()
	require.NoError(t, err, "a config with no system root must not refuse local authentication")
	require.Len(t, users, 1)
	assert.Equal(t, "zeadmin", users[0].Name)
}

// VALIDATES: no provider is an error, never an empty user list.
// PREVENTS: an unwired provider looking exactly like a configuration that
// declares nobody, which is the difference between a fault and a valid answer.
func TestLiveConfigUsersNilProviderIsAnError(t *testing.T) {
	users, err := liveConfigUsers(nil)
	require.ErrorIs(t, err, errNoLiveConfigProvider)
	assert.Nil(t, users, "a failed read returns no users to fall back on")
}

type bootAAABuildProbe struct {
	builds *int
}

func (p bootAAABuildProbe) Name() string  { return "boot-build-probe" }
func (p bootAAABuildProbe) Priority() int { return 1 }
func (p bootAAABuildProbe) Build(aaa.BuildParams) (aaa.Contribution, error) {
	(*p.builds)++
	return aaa.Contribution{}, nil
}

// VALIDATES: AC-5 through runYANGConfig's boot resolver. A source error aborts
// startup even when a shared token and REST listener are configured.
// PREVENTS: boot classifying a failed read as token-only or NONE and reaching
// management listener construction without the users it failed to resolve.
func TestAPIBootUsersFailClosed(t *testing.T) {
	resetAAABundleForTest(t)
	sourceErr := errors.New("running config user source unreadable")
	originalResolver := resolveBootUsers
	originalRESTBuild := restBuild
	originalRegistry := aaa.Default
	buildCalls := 0
	testRegistry := aaa.NewBackendRegistryForTest()
	require.NoError(t, testRegistry.Register(bootAAABuildProbe{builds: &buildCalls}))
	aaa.Default = testRegistry
	t.Cleanup(func() {
		resolveBootUsers = originalResolver
		restBuild = originalRESTBuild
		aaa.Default = originalRegistry
	})

	resolverCalls := 0
	resolveBootUsers = func(usersLive func() ([]authz.UserConfig, error)) ([]authz.UserConfig, error) {
		resolverCalls++
		require.NotNil(t, usersLive, "runYANGConfig must hand the resolver its assembled live source")
		assert.Zero(t, buildCalls, "AAA build must not start before the user source succeeds")
		assert.Nil(t, aaaBundle.Load(), "AAA install must not occur before the user source succeeds")
		assert.Nil(t, acceptedLocalIdentity.Load(), "boot must not publish policy without resolved users")
		failingLive := liveLocalUsers(nil, func() ([]authz.UserConfig, error) {
			return nil, sourceErr
		}, nil)
		users, err := failingLive()
		require.ErrorIs(t, err, sourceErr)
		require.Nil(t, users)
		return users, err
	}
	listenerSetupCalls := 0
	restBuild = func(*apiBuildInputs, *apiShared) (apiServerHandle, error) {
		listenerSetupCalls++
		return apiServerHandle{}, nil
	}

	require.NoError(t, env.Set("ze.config.dir", t.TempDir()))
	require.NoError(t, env.Set("ze.api-server.rest.enabled", "1"))
	require.NoError(t, env.Set("ze.api-server.rest.listen", "127.0.0.1:0"))
	require.NoError(t, env.Set("ze.api-server.token", "shared-token"))
	t.Cleanup(func() {
		require.NoError(t, env.Set("ze.config.dir", ""))
		require.NoError(t, env.Set("ze.api-server.rest.enabled", ""))
		require.NoError(t, env.Set("ze.api-server.rest.listen", ""))
		require.NoError(t, env.Set("ze.api-server.token", ""))
	})

	originalStderr := os.Stderr
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stderr = w
	t.Cleanup(func() { os.Stderr = originalStderr })
	exit := runYANGConfig(newTestStore(t), "-", nil, nil, 0, -1, false, false, "", false, "", "", false, nil)
	require.NoError(t, w.Close())
	os.Stderr = originalStderr
	stderr, readErr := io.ReadAll(r)
	require.NoError(t, readErr)
	require.NoError(t, r.Close())

	assert.Equal(t, 1, exit)
	assert.Equal(t, 1, resolverCalls, "boot must resolve the merged snapshot exactly once")
	assert.Zero(t, buildCalls, "AC-5 requires zero AAA builds after the user-source failure")
	assert.Nil(t, aaaBundle.Load(), "AC-5 requires zero installed AAA bundles after the user-source failure")
	assert.Zero(t, listenerSetupCalls, "a source error must refuse boot before listener construction")
	assert.Contains(t, string(stderr), sourceErr.Error(), "startup must preserve the source error")
}

// VALIDATES: a boot with no users and no shared token refuses the REST listener
// on loopback, with the fix that adds a credential and the restart that applies
// it, never calls the REST builder, and starts the rest of the daemon.
// PREVENTS: REST opening for callers who did not log in, and a missing API
// credential ending the daemon. A registered service ends the daemon through
// `request shutdown`, so the clean exit proves that boot went on.
func TestAPIBootRefusesRESTWithNoUserAndNoToken(t *testing.T) {
	t.Chdir(t.TempDir())
	resetAAABundleForTest(t)
	resetServicesNotStarted()
	clearAPIEnv(t)
	withCleanRegistry(t)
	stopRestartCause.Store(nil)
	rebootRequested.Store(false)
	t.Cleanup(func() {
		resetServicesNotStarted()
		stopRestartCause.Store(nil)
		rebootRequested.Store(false)
	})

	originalResolver := resolveBootUsers
	originalRESTBuild := restBuild
	resolveBootUsers = func(func() ([]authz.UserConfig, error)) ([]authz.UserConfig, error) {
		return nil, nil
	}
	restBuilds := 0
	restBuild = func(*apiBuildInputs, *apiShared) (apiServerHandle, error) {
		restBuilds++
		return apiServerHandle{}, nil
	}
	t.Cleanup(func() {
		resolveBootUsers = originalResolver
		restBuild = originalRESTBuild
	})
	// A service built after the API transports, so reaching it proves boot went
	// on past the refused REST listener; it then ends the daemon as an operator does.
	reachedBuildServices := false
	registerService("shutdown-trigger", func(deps *serviceDeps) (Service, error) {
		reachedBuildServices = true
		response, err := deps.Dispatch(t.Context(),
			plugin.CallerIdentity{Username: "admin", Authorizer: authz.StoreAuthorizer{
				Store: daemonRestartSurfacePolicy(),
			}}, "request shutdown")
		require.NoError(t, err)
		require.NotNil(t, response)
		require.Equal(t, plugin.StatusDone, response.Status)
		response.TransportComplete()
		return &cleanupResultService{name: "shutdown-trigger", calls: new([]string)}, nil
	}, nil)

	originalConfigDir := env.Get("ze.config.dir")
	originalToken := env.Get("ze.api-server.token")
	require.NoError(t, env.Set("ze.config.dir", t.TempDir()))
	require.NoError(t, env.Set("ze.api-server.rest.enabled", "1"))
	require.NoError(t, env.Set("ze.api-server.rest.listen", "127.0.0.1:0"))
	require.NoError(t, env.Set("ze.api-server.token", ""))
	t.Cleanup(func() {
		require.NoError(t, env.Set("ze.config.dir", originalConfigDir))
		require.NoError(t, env.Set("ze.api-server.token", originalToken))
	})

	var exit int
	stderr := captureHubStderr(t, func() {
		exit = runYANGConfig(newTestStore(t), "-", nil, nil, 0, -1, false, false, "", false, "", "", false, nil)
	})

	require.True(t, reachedBuildServices, "a refused REST listener must not abort daemon boot")
	assert.Equal(t, 0, exit, "the daemon must stop cleanly on the shutdown the trigger service requested")
	assert.Zero(t, restBuilds, "REST must not be built without a credential to check")
	down := servicesNotStartedSnapshot()
	require.Len(t, down, 1, "only the REST listener is down")
	assert.Equal(t, codeDoctorServiceNotStarted, down[0].doctorCode())
	const problem = `refusing to start API on listener "127.0.0.1:0" without authentication`
	assert.Equal(t, problem, down[0].problem.Problem())
	assert.Contains(t, down[0].problem.Fix(), zeconfig.APICredentialFix+", then restart ze: ")
	assert.Contains(t, stderr, problem, "boot must print the refusal")
	assert.Contains(t, stderr, "fix: "+down[0].problem.Fix(), "boot must print the fix")
	assert.NotContains(t, stderr, "API auth mode:", "no auth mode serves, so boot must announce none")
	assert.NoFileExists(t, "meta/ca/cert", "the daemon must keep the CA certificate in its owned store")
	assert.NoFileExists(t, "meta/ca/key", "the daemon must keep the CA key in its owned store")
}

// VALIDATES: a boot whose REST server cannot be built records it once, with its
// cause, prints the cause, and starts the rest of the daemon.
// PREVENTS: one API transport that cannot be built ending the daemon, or staying
// down with no record for `ze doctor`.
func TestAPIBootRecordsAFailedRESTBuildAndGoesOn(t *testing.T) {
	t.Chdir(t.TempDir())
	resetAAABundleForTest(t)
	resetServicesNotStarted()
	clearAPIEnv(t)
	withCleanRegistry(t)
	stopRestartCause.Store(nil)
	rebootRequested.Store(false)
	t.Cleanup(func() {
		resetServicesNotStarted()
		stopRestartCause.Store(nil)
		rebootRequested.Store(false)
	})

	errBuild := errors.New("the REST server cannot be built")
	originalResolver := resolveBootUsers
	originalRESTBuild := restBuild
	resolveBootUsers = func(func() ([]authz.UserConfig, error)) ([]authz.UserConfig, error) {
		return nil, nil
	}
	restBuild = func(*apiBuildInputs, *apiShared) (apiServerHandle, error) {
		return apiServerHandle{}, errBuild
	}
	t.Cleanup(func() {
		resolveBootUsers = originalResolver
		restBuild = originalRESTBuild
	})
	// A service built after the API transports, so reaching it proves boot went
	// on past the failed build; it then ends the daemon as an operator does.
	reachedBuildServices := false
	registerService("shutdown-trigger", func(deps *serviceDeps) (Service, error) {
		reachedBuildServices = true
		response, err := deps.Dispatch(t.Context(),
			plugin.CallerIdentity{Username: "admin", Authorizer: authz.StoreAuthorizer{
				Store: daemonRestartSurfacePolicy(),
			}}, "request shutdown")
		require.NoError(t, err)
		require.NotNil(t, response)
		require.Equal(t, plugin.StatusDone, response.Status)
		response.TransportComplete()
		return &cleanupResultService{name: "shutdown-trigger", calls: new([]string)}, nil
	}, nil)

	originalConfigDir := env.Get("ze.config.dir")
	originalToken := env.Get("ze.api-server.token")
	require.NoError(t, env.Set("ze.config.dir", t.TempDir()))
	require.NoError(t, env.Set("ze.api-server.rest.enabled", "1"))
	require.NoError(t, env.Set("ze.api-server.rest.listen", "127.0.0.1:0"))
	require.NoError(t, env.Set("ze.api-server.token", "shared-token"))
	t.Cleanup(func() {
		require.NoError(t, env.Set("ze.config.dir", originalConfigDir))
		require.NoError(t, env.Set("ze.api-server.token", originalToken))
	})

	var exit int
	stderr := captureHubStderr(t, func() {
		exit = runYANGConfig(newTestStore(t), "-", nil, nil, 0, -1, false, false, "", false, "", "", false, nil)
	})

	require.True(t, reachedBuildServices, "a REST server that cannot be built must not abort daemon boot")
	assert.Equal(t, 0, exit, "the daemon must stop cleanly on the shutdown the trigger service requested")
	down := servicesNotStartedSnapshot()
	require.Len(t, down, 1, "only the REST server is down")
	assert.Equal(t, serviceNameREST, down[0].service)
	assert.Equal(t, codeDoctorServiceNotStarted, down[0].doctorCode())
	assert.ErrorIs(t, down[0].problem, errBuild)
	assert.Contains(t, stderr, errBuild.Error(), "boot must print the cause")
}

func TestAPIAcceptedAuthenticationFollowsIdentityPublication(t *testing.T) {
	resetAAABundleForTest(t)
	hash, err := bcrypt.GenerateFromPassword([]byte("testpass"), bcrypt.MinCost)
	require.NoError(t, err)
	boot := []authz.UserConfig{{Name: "alice", Hash: string(hash)}}
	publishAcceptedLocalIdentity(newAcceptedLocalIdentity(boot, nil, nil, ""))

	caller, ok := liveAcceptedAPIAuthentication().Authenticate("Bearer alice:testpass", "rest")
	require.True(t, ok)
	assert.Equal(t, "alice", caller.Username)

	publishAcceptedLocalIdentity(newAcceptedLocalIdentity(nil, nil, nil, "next-token"))
	_, ok = liveAcceptedAPIAuthentication().Authenticate("Bearer alice:testpass", "rest")
	assert.False(t, ok, "a user absent from the next accepted generation must lose API access")
	caller, ok = liveAcceptedAPIAuthentication().Authenticate("Bearer next-token", "rest")
	require.True(t, ok)
	assert.Equal(t, aaa.ReservedSharedAPIUsername, caller.Username)
}

func TestBuildAPIAuthenticationUsesImmutableUserList(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("testpass"), bcrypt.MinCost)
	require.NoError(t, err)
	authentication := buildAPIAuthentication(
		[]authz.UserConfig{{Name: "alice", Hash: string(hash)}},
		"",
		nil,
	)
	caller, ok := authentication.Authenticate("Bearer alice:testpass", "rest")
	require.True(t, ok)
	assert.Equal(t, "alice", caller.Username)
}
