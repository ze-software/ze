package radius

import (
	"context"
	"log/slog"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/eap"
)

func buildParamsWithTree(tree *config.Tree, logger *slog.Logger) aaa.BuildParams {
	return aaa.BuildParams{
		Ctx:        context.Background(),
		ConfigTree: tree,
		Logger:     logger,
	}
}

// VALIDATES: AC-2 Build returns an empty Contribution with no radius config.
// PREVENTS: the backend contributing an authenticator that always fails when
// RADIUS admin auth is not configured.
func TestRadiusBuildEmptyWhenUnconfigured(t *testing.T) {
	contrib, err := radiusBackend{}.Build(buildParamsWithTree(config.NewTree(), nil))
	require.NoError(t, err)
	assert.Nil(t, contrib.Authenticator)
	assert.Nil(t, contrib.Authorizer)
	assert.Nil(t, contrib.Accountant)
	assert.Nil(t, contrib.Close)
}

// VALIDATES: AC-1 Build returns a non-nil Authenticator + Close when at least
// one server is configured.
// PREVENTS: a configured RADIUS backend contributing nothing to the chain.
func TestRadiusBuildReturnsAuthenticatorWhenConfigured(t *testing.T) {
	inner := config.NewTree()
	srv := config.NewTree()
	srv.Set("key", "secret")
	srv.Set("source-address", "auto")
	inner.AddListEntry("server", "127.0.0.1", srv)

	contrib, err := radiusBackend{}.Build(buildParamsWithTree(radiusTree(inner), nil))
	require.NoError(t, err)
	require.NotNil(t, contrib.Authenticator, "configured backend must contribute an authenticator")
	require.NotNil(t, contrib.Close, "client-owning backend must contribute a Close hook")
	assert.NoError(t, contrib.Close())
}

// VALIDATES: the backend keeps its reserved name/priority slot (A-2: 50).
// PREVENTS: an accidental priority change reshuffling the auth chain order.
func TestRadiusBackendNameAndPriority(t *testing.T) {
	assert.Equal(t, "radius", radiusBackend{}.Name())
	assert.Equal(t, 50, radiusBackend{}.Priority())
}

// VALIDATES: a RADIUS client-init failure (unbindable source-address) degrades
// to an empty Contribution instead of erroring, so the AAA bundle build does
// not abort and local auth still works (R-4: never lock the operator out).
// PREVENTS: a bad source-address failing the whole bundle -> SSH never built.
func TestRadiusBuildDegradesOnClientInitFailure(t *testing.T) {
	inner := config.NewTree()
	srv := config.NewTree()
	srv.Set("key", "secret")
	// 198.51.100.1 (TEST-NET-2) is not assigned to the host, so binding the
	// outbound socket to it fails inside NewClient.
	srv.Set("source-address", "198.51.100.1")
	inner.AddListEntry("server", "10.0.0.1", srv)

	contrib, err := radiusBackend{}.Build(buildParamsWithTree(radiusTree(inner), nil))
	require.NoError(t, err, "client-init failure must NOT fail the bundle build")
	assert.Nil(t, contrib.Authenticator, "degraded backend contributes no authenticator")
	assert.Nil(t, contrib.Close)
}

// TestRadiusAdminChapReachesTheWire is the wiring test: it drives the CONFIG
// TREE, not the credential builder, so a leaf that parses correctly and never
// reaches the authenticator fails here.
//
// VALIDATES: `auth-method chap` under system/authentication/radius produces an
// Access-Request carrying CHAP-Password, through ExtractConfig, radiusBackend
// .Build and the real UDP client.
// PREVENTS: the leaf being read into ExtractedConfig and dropped on the way to
// newRadiusAuthenticator, which every unit test that constructs the
// authenticator directly would still pass.
func TestRadiusAdminChapReachesTheWire(t *testing.T) {
	key := []byte("testing123")
	srv := newRequestCaptureServer(t, key, []Attr{{Type: AttrFilterID, Value: []byte("admin")}})
	defer srv.close()
	host, port, err := net.SplitHostPort(srv.addr)
	require.NoError(t, err)

	inner := config.NewTree()
	server := config.NewTree()
	server.Set("key", string(key))
	server.Set("port", port)
	server.Set("source-address", "auto")
	inner.AddListEntry("server", host, server)
	inner.Set("auth-method", "chap")

	contrib, err := radiusBackend{}.Build(buildParamsWithTree(radiusTree(inner), nil))
	require.NoError(t, err)
	require.NotNil(t, contrib.Authenticator)
	t.Cleanup(func() { _ = contrib.Close() })

	res, err := contrib.Authenticator.Authenticate(aaa.AuthRequest{Username: "alice", Password: "Hello"})
	require.NoError(t, err)
	assert.True(t, res.Authenticated)

	req := srv.captured(t)
	assert.Nil(t, req.FindAttr(AttrUserPassword))
	verifyCHAPAsServer(t, req, "Hello")
}

// TestRadiusAdminEapReachesTheWire is the EAP wiring test: it drives the CONFIG
// TREE, not the authenticator, so an auth-method value that parses and never
// reaches the challenge loop fails here.
//
// VALIDATES: spec-radius-admin-eap wiring and AC-2 -- `auth-method
// eap-mschapv2` under system/authentication/radius produces an Access-Request
// carrying EAP-Message and Message-Authenticator, through ExtractConfig,
// radiusBackend.Build and the real UDP client, and the login completes against
// a server that runs the EAP authenticator half.
// PREVENTS: the leaf being read into ExtractedConfig and dropped on the way to
// newRadiusAuthenticator, which every unit test that constructs the
// authenticator directly would still pass.
func TestRadiusAdminEapReachesTheWire(t *testing.T) {
	key := []byte("testing123")
	srv := newEAPMockServer(t, key, eap.TypeMSCHAPv2, "Hello",
		[]Attr{{Type: AttrFilterID, Value: []byte("admin")}})
	host, port, err := net.SplitHostPort(srv.addr)
	require.NoError(t, err)

	inner := config.NewTree()
	server := config.NewTree()
	server.Set("key", string(key))
	server.Set("port", port)
	server.Set("source-address", "auto")
	inner.AddListEntry("server", host, server)
	inner.Set("auth-method", "eap-mschapv2")

	contrib, err := radiusBackend{}.Build(buildParamsWithTree(radiusTree(inner), nil))
	require.NoError(t, err)
	require.NotNil(t, contrib.Authenticator)
	t.Cleanup(func() { _ = contrib.Close() })

	res, err := contrib.Authenticator.Authenticate(aaa.AuthRequest{Username: "alice", Password: "Hello"})
	require.NoError(t, err)
	assert.True(t, res.Authenticated)
	assert.Equal(t, []string{"admin"}, res.Profiles)

	requests := srv.captured(t)
	require.GreaterOrEqual(t, len(requests), 3, "MS-CHAPv2 runs several challenge rounds")
	assert.NotNil(t, requests[0].FindAttr(AttrEAPMessage), "the first request carries an EAP-Message")
	assert.Len(t, requests[0].FindAttr(AttrMessageAuthenticator), AuthenticatorLen)
	assert.Nil(t, requests[0].FindAttr(AttrUserPassword))
}
