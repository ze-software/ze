// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- no built-in Flowtriq URL and explicit source-address
// Related: client.go -- newClient refuses empty api-base and unstated source-address
// Related: validate.go -- validateFlowtriqAPIBaseTree closed-block and strict validation

package flowtriq

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/certpath/certpathtest"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: spec-no-built-in-servers AC-2(c) and AC-7 -- Flowtriq client
// refuses empty or whitespace api-base without falling back to flowtriq.com,
// refuses unstated/listener source-address without opening a socket, and binds
// outbound HTTP requests to the configured concrete local IP.
// PREVENTS: silent fallback to a hardcoded Flowtriq URL or unbound socket.
func TestEmptyServerIsRefused(t *testing.T) {
	for _, base := range []string{"", "   ", "\t\n"} {
		cl, err := newClient(base, "key", "uuid", network.SourceAddressAuto())
		require.ErrorIs(t, err, ErrEmptyAPIBase, "base %q must be refused", base)
		assert.Nil(t, cl)
	}

	// Unstated source-address must refuse construction without opening a socket.
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cl, err := newClient(srv.URL+"/api/v1", "key", "uuid", network.SourceAddress{})
	require.ErrorIs(t, err, network.ErrUnstatedSource)
	assert.Nil(t, cl)
	assert.Zero(t, hits.Load(), "unstated source-address must open no socket")

	cl, err = newClient(srv.URL+"/api/v1", "key", "uuid", network.SourceAddressListener())
	require.ErrorIs(t, err, network.ErrListenerSourceUnresolved)
	assert.Nil(t, cl)
	assert.Zero(t, hits.Load(), "listener source-address must open no socket")

	// Concrete source-address binds the configured local IP.
	var peerIP string
	boundSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, splitErr := net.SplitHostPort(r.RemoteAddr)
		if splitErr == nil {
			peerIP = host
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"uuid": "inc-bound"})
	}))
	defer boundSrv.Close()

	src, err := network.SourceAddressFromAddr(netip.MustParseAddr("127.0.0.1"))
	require.NoError(t, err)
	boundClient, err := newClient(boundSrv.URL+"/api/v1", "key", "uuid", src)
	require.NoError(t, err)
	require.NoError(t, boundClient.heartbeat(true, 10, 20))
	assert.Equal(t, "127.0.0.1", peerIP)
}

// VALIDATES: spec-no-built-in-servers AC-7 and AC-15 -- tree validation
// refuses enabled Flowtriq with missing api-base and/or source-address with
// exact fix lines, accepts disabled Flowtriq with neither leaf, refuses one
// leaf without the other, and LoadConfigForStart keeps the closed block so
// startup survives and reports the fix lines.
// PREVENTS: Flowtriq failing daemon startup or silently defaulting api-base.
func TestFlowtriqValidationAndClosedStart(t *testing.T) {
	t.Run("enabled missing both returns one combined refusal", func(t *testing.T) {
		raw := "ddos { flowtriq { enabled true; api-key \"k\"; node-uuid \"u\"; } }\n"
		_, err := config.LoadConfig(raw, "test.conf", nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "api-base and source-address are not set")
		assert.Contains(t, err.Error(), "set ddos flowtriq api-base "+knownFlowtriqAPIBase)
		assert.Contains(t, err.Error(), "set ddos flowtriq source-address auto")

		startRes, startErr := config.LoadConfigForStart(raw, "test.conf", nil)
		require.NoError(t, startErr)
		require.Len(t, startRes.ExcludedBlocks, 1)
		assert.Equal(t, "ddos/flowtriq/api-base", startRes.ExcludedBlocks[0].Path)
		assert.NotEmpty(t, startRes.ExcludedBlocks[0].KeptEffect)
		assert.Contains(t, startRes.ExcludedBlocks[0].Cause.Error(), "set ddos flowtriq api-base "+knownFlowtriqAPIBase)
		assert.Contains(t, startRes.ExcludedBlocks[0].Cause.Error(), "set ddos flowtriq source-address auto")
	})

	t.Run("disabled with neither leaf accepted", func(t *testing.T) {
		raw := "ddos { flowtriq { enabled false; } }\n"
		_, err := config.LoadConfig(raw, "test.conf", nil)
		require.NoError(t, err)
	})

	t.Run("api-base without source-address refused even when disabled", func(t *testing.T) {
		raw := "ddos { flowtriq { enabled false; api-base \"https://flowtriq.example.test/api/v1\"; } }\n"
		_, err := config.LoadConfig(raw, "test.conf", nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "set ddos flowtriq source-address auto")
	})

	t.Run("source-address without api-base refused even when disabled", func(t *testing.T) {
		raw := "ddos { flowtriq { enabled false; source-address auto; } }\n"
		_, err := config.LoadConfig(raw, "test.conf", nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "set ddos flowtriq api-base "+knownFlowtriqAPIBase)
	})

	t.Run("enabled with api-base and source-address accepted", func(t *testing.T) {
		raw := "ddos { flowtriq { enabled true; api-key \"k\"; node-uuid \"u\"; api-base \"https://flowtriq.example.test/api/v1\"; source-address auto; } }\n"
		_, err := config.LoadConfig(raw, "test.conf", nil)
		require.NoError(t, err)
	})
}

// VALIDATES: spec-no-built-in-servers AC-15 -- at daemon start with enabled
// Flowtriq and absent api-base/source-address (closed leaf), OnConfigure
// succeeds without error and delivered attacks post nothing to any server.
// PREVENTS: OnConfigure rejecting the closed-leaf startup section or falling
// back to flowtriq.com.
func TestForkedReporterStartsQuietlyWithoutAddress(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var called atomic.Int32
	previous := newReporterClient
	newReporterClient = func(base, apiKey, nodeUUID string, src network.SourceAddress) (*client, error) {
		called.Add(1)
		return nil, errors.New("unexpected client construction when api-base is absent")
	}
	t.Cleanup(func() { newReporterClient = previous })

	e := launchForkedReporter(ctx, t)
	e.waitRequest(ctx, rpc.MethodDeclareRegistration)
	raw := e.callback(ctx, "ze-plugin-callback:configure", rpc.ConfigureInput{
		Sections: []rpc.ConfigSection{{
			Root: configRoot,
			Data: `{"ddos":{"flowtriq":{"enabled":"true","api-key":"k","node-uuid":"u"}}}`,
		}},
	})
	if len(raw) > 0 {
		var out struct {
			Status string `json:"status"`
			Error  string `json:"error"`
		}
		require.NoError(t, json.Unmarshal(raw, &out))
		assert.NotEqual(t, rpc.StatusError, out.Status, "configure must survive absent api-base: %s", out.Error)
	}

	e.waitRequest(ctx, "ze-plugin-engine:declare-capabilities")
	e.callback(ctx, "ze-plugin-callback:share-registry", rpc.ShareRegistryInput{})
	e.waitRequest(ctx, "ze-plugin-engine:ready")
	e.callback(ctx, rpc.MethodRuntimeReady, nil)

	e.deliverDetected(ctx)
	assert.Zero(t, called.Load(), "no Flowtriq client may be built or contacted without api-base and source-address")

	// Strict config-verify must still refuse the same absent-address section.
	status, reason := e.configStatus(ctx, "ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{
		Sections: []rpc.ConfigSection{{
			Root: configRoot,
			Data: `{"ddos":{"flowtriq":{"enabled":"true","api-key":"k","node-uuid":"u"}}}`,
		}},
	})
	assert.Equal(t, rpc.StatusError, status)
	assert.True(t, strings.Contains(reason, "set ddos flowtriq api-base "+knownFlowtriqAPIBase), "reason: %s", reason)
	assert.True(t, strings.Contains(reason, "set ddos flowtriq source-address auto"), "reason: %s", reason)

	e.bye(ctx)
}

// VALIDATES: the Flowtriq HTTP client built by newClient enforces Ze's
// certification path rules (certpath.Enforce) and TLS 1.2 minimum on its
// custom source-bound http.Transport.
// PREVENTS: a custom source-bound transport silently dropping certpath.Enforce
// on the HTTPS connection carrying the Flowtriq API key and incident data.
func TestFlowtriqClientEnforcesCertPath(t *testing.T) {
	certpathtest.RequireClientEnforces(t, func(t *testing.T, chain *certpathtest.Chain) *http.Client {
		cl, err := newClient("https://127.0.0.1/api/v1", "key", "uuid", network.SourceAddressAuto())
		require.NoError(t, err)
		transport, ok := cl.http.Transport.(*http.Transport)
		require.True(t, ok, "flowtriq transport is %T, want *http.Transport", cl.http.Transport)
		require.NotNil(t, transport.TLSClientConfig, "flowtriq transport must carry TLSClientConfig with certpath.Enforce")
		transport.TLSClientConfig.RootCAs = chain.Roots()
		return cl.http
	})
}
