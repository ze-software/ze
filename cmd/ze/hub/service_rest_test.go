// Design: ai/rules/plugins.md -- ze_rest-gated REST seam test
//
//go:build ze_rest

package hub

// VALIDATES: restBuildImpl treats a config with REST disabled as a clean skip
// (zero handle, no error) without touching the shared engine/sessions. The full
// REST bind path is covered by the test/parse api-rest-*.ci functional tests
// under the ze_rest build.
// PREVENTS: a regression where the REST seam errors or builds a server when REST
// is not enabled in config.
//
// this file replaces the combined-ze_api TestAPISeamBuildsBoth (the
// combined ze_api seam was reworked into per-transport ze_rest/ze_grpc seams at
// user request). The combined test's coverage is replaced and broadened by
// TestRESTBuildNotEnabled (here) + TestGRPCBuildNotEnabled (service_grpc_test.go)
// + the REST/gRPC present/absent build-tag tests + the api-rest/api-grpc .ci
// functional tests, not removed.

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/component/api/rest"
	zeconfig "github.com/ze-software/ze/internal/component/config"
)

func TestRESTBuildNotEnabled(t *testing.T) {
	// RESTOn defaults false: the builder returns a zero handle before using the
	// shared state, so an empty apiShared is sufficient.
	h, err := restBuildImpl(&apiBuildInputs{Config: zeconfig.APIConfig{}}, &apiShared{})
	require.NoError(t, err)
	assert.Nil(t, h.Server, "REST disabled must yield a zero handle (nil Server)")
	assert.Nil(t, h.Shutdown, "REST disabled must yield no shutdown")
}

// VALIDATES: a config that says no more about REST than `enabled true` and a
// token resolves to an address the management guard admits and the REST server
// serves, and without the token the guard refuses that address.
// PREVENTS: a default address the server itself refuses, which left REST down
// for an operator who only enabled it.
func TestRESTStartsWithDefaultsAlone(t *testing.T) {
	clearAPIEnv(t)
	tree := zeconfig.NewTree()
	tree.GetOrCreateContainer("environment").GetOrCreateContainer("api-server").
		GetOrCreateContainer("rest").Set("enabled", "true")

	cfg, ok, err := resolveAPIListeners(tree)
	require.NoError(t, err)
	require.True(t, ok)
	allowed, down := filterMgmtListener(mgmtListener{service: serviceNameREST, addrs: apiGuardAddrs(cfg)})
	require.Empty(t, allowed, "with no token and no user REST must not open")
	require.Len(t, down, 1)

	authentication := func() api.Authentication { return buildAPIAuthentication(nil, "fixture-token", nil) }
	allowed, down = filterMgmtListener(mgmtListener{service: serviceNameREST, addrs: apiGuardAddrs(cfg), authenticated: true})
	require.Empty(t, down, "the guard must not refuse the default address")
	require.Equal(t, []string{zeconfig.APIDefaultRESTListen}, allowed)

	engine := api.NewAPIEngine(nil, nil, nil, nil)
	_, err = rest.NewRESTServer(rest.RESTConfig{ListenAddrs: allowed, Authentication: authentication}, engine, nil, nil)
	require.NoError(t, err, "the server must accept the default address")

	// Bound on a free port of the default host: another process of this machine
	// may hold the default port.
	cfg.REST[0].Port = "0"
	srv, err := rest.NewRESTServer(rest.RESTConfig{ListenAddrs: apiGuardAddrs(cfg), Authentication: authentication}, engine, nil, nil)
	require.NoError(t, err)
	_, err = srv.Start(t.Context())
	require.NoError(t, err)
	assert.NotEmpty(t, srv.Address())
	stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, srv.Shutdown(stopCtx))
}
