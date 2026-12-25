package hub

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/api"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/network"
)

func TestListenAddrIsNonLoopback(t *testing.T) {
	// VALIDATES: the shared boot-guard classifier is fail-closed -- loopback
	// (v4 full 127.0.0.0/8 + ::1) reads as loopback; every wildcard, routable,
	// hostname, or unparseable host reads as NON-loopback so no name or 0.0.0.0
	// bind can smuggle remote reachability past the guard.
	// PREVENTS: an unauthenticated management surface reachable off-box because
	// its listen host did not parse to a literal loopback IP.
	loopback := []string{
		"127.0.0.1:8080",
		"127.0.0.1",
		"127.255.255.254:1",
		"[::1]:9339",
		"::1",
	}
	nonLoopback := []string{
		"0.0.0.0:9339",
		"[::]:9339",
		"::",
		"128.0.0.1:80",
		"10.0.0.1:443",
		"192.168.1.1:8443",
		"localhost:8080", // hostname does not parse as an IP -> non-loopback
		"example.com:443",
		"",        // empty host -> fail closed
		":9339",   // wildcard bind -> fail closed
		"garbage", // unparseable -> fail closed
	}
	for _, addr := range loopback {
		assert.Falsef(t, !network.ListenAddrIsLoopback(addr), "%q should classify as loopback", addr)
	}
	for _, addr := range nonLoopback {
		assert.Truef(t, !network.ListenAddrIsLoopback(addr), "%q should classify as non-loopback", addr)
	}
}

func TestCheckMgmtListeners(t *testing.T) {
	tests := []struct {
		name        string
		listeners   []mgmtListener
		wantRefused bool
		wantAllowed [][]string
	}{
		{
			name:        "no listeners",
			listeners:   nil,
			wantRefused: false,
			wantAllowed: nil,
		},
		{
			// Loopback needs a login too.
			name: "unauth loopback refused",
			listeners: []mgmtListener{
				{service: "gNMI", addrs: []string{"127.0.0.1:9339"}, authenticated: false},
				{service: "MCP", addrs: []string{"127.0.0.1:8080"}, authenticated: false},
				{service: "API", addrs: []string{"127.0.0.1:8081", "[::1]:50051"}, authenticated: false},
			},
			wantRefused: true,
			wantAllowed: [][]string{nil, nil, nil},
		},
		{
			// AC-4: the insecure web server alone may bind loopback without a login.
			name: "web insecure loopback allowed",
			listeners: []mgmtListener{
				{service: "web (insecure)", addrs: []string{"127.0.0.1:3443"}, authenticated: false, openOnLoopback: true},
			},
			wantRefused: false,
			wantAllowed: [][]string{{"127.0.0.1:3443"}},
		},
		{
			// AC-1: gNMI non-loopback without token is refused.
			name: "unauth non-loopback refused",
			listeners: []mgmtListener{
				{service: "gNMI", addrs: []string{"0.0.0.0:9339"}, authenticated: false},
			},
			wantRefused: true,
			wantAllowed: [][]string{nil},
		},
		{
			// Authenticated non-loopback is allowed regardless of address.
			name: "authenticated non-loopback allowed",
			listeners: []mgmtListener{
				{service: "gNMI", addrs: []string{"0.0.0.0:9339"}, authenticated: true},
			},
			wantRefused: false,
			wantAllowed: [][]string{{"0.0.0.0:9339"}},
		},
		{
			// AC-3: web-insecure with a non-loopback listen refuses the
			// non-loopback address while keeping the loopback one.
			name: "web insecure non-loopback refused",
			listeners: []mgmtListener{
				{service: "web (insecure)", addrs: []string{"127.0.0.1:3443", "0.0.0.0:3443"}, authenticated: false, openOnLoopback: true},
			},
			wantRefused: true,
			wantAllowed: [][]string{{"127.0.0.1:3443"}},
		},
		{
			// AC-3 fail-closed backstop: an unauthenticated surface with no
			// resolved address is refused, not skipped. Skipping it is how an
			// insecure web server reached 0.0.0.0:3443 past this guard.
			name: "unauth with no resolved address refused",
			listeners: []mgmtListener{
				{service: "web (insecure)", addrs: nil, authenticated: false},
			},
			wantRefused: true,
			wantAllowed: [][]string{nil},
		},
		{
			// An authenticated surface with no address is still fine: the
			// backstop is about what an UNauthenticated bind would expose.
			name: "authenticated with no resolved address allowed",
			listeners: []mgmtListener{
				{service: "API", addrs: nil, authenticated: true},
			},
			wantRefused: false,
			wantAllowed: [][]string{nil},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			refused := false
			for i, l := range tt.listeners {
				allowed, down := filterMgmtListener(l)
				if len(down) > 0 {
					refused = true
				}
				assert.Equal(t, tt.wantAllowed[i], allowed)
			}
			assert.Equal(t, tt.wantRefused, refused)
		})
	}
}

func TestMcpListenerAuthenticated(t *testing.T) {
	// VALIDATES: the guard's MCP auth predicate matches the server's effective
	// mode. An auth-mode the server does not know, such as the removed "none",
	// reads as unauthenticated even WITH a token. A token with no/blank auth-mode
	// infers the single shared secret.
	// PREVENTS: fail-open where `auth-mode none; token x` slips past the guard
	// because a token was present.
	tests := []struct {
		name     string
		cfgOK    bool
		authMode string
		token    string
		want     bool
	}{
		{"removed none + secret is NOT authenticated", true, "none", "x", false},
		{"removed none no secret", true, "none", "", false},
		{"explicit secret authenticates", true, "secret", "", true},
		{"explicit oauth authenticates", true, "oauth", "", true},
		{"blank auth-mode + secret infers secret", true, "", "x", true},
		{"blank auth-mode no secret", true, "", "", false},
		{"no config block + env secret infers secret", false, "", "x", true},
		{"no config block no secret", false, "", "", false},
		// cfgOK=false must ignore any stray authMode string (only YANG sets it).
		{"no config block ignores authMode arg", false, "secret", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, mcpListenerAuthenticated(tt.cfgOK, tt.authMode, tt.token))
		})
	}
}

func TestMcpAuthModeAuthenticates(t *testing.T) {
	// VALIDATES: only a real auth-mode gates requests; "" and any value the model
	// does not declare read as unauthenticated.
	authed := []string{"secret", "secret-list", "oauth"}
	unauthed := []string{"", "none", "bearer", "bearer-list", "unknown", "NONE"}
	for _, m := range authed {
		assert.Truef(t, mcpAuthModeAuthenticates(m), "%q should authenticate", m)
	}
	for _, m := range unauthed {
		assert.Falsef(t, mcpAuthModeAuthenticates(m), "%q should NOT authenticate", m)
	}
}

// nonLoopbackServiceTree builds an enabled environment.<name> block bound to a
// single non-loopback endpoint, for exercising the reload gate.
func nonLoopbackServiceTree(port string) *zeconfig.Tree {
	svc := zeconfig.NewTree()
	svc.Set("enabled", "true")
	srv := zeconfig.NewTree()
	srv.Set("ip", "0.0.0.0")
	srv.Set("port", port)
	svc.AddListEntry("server", "main", srv)
	return svc
}

func webOnlyTree(svc *zeconfig.Tree) *zeconfig.Tree {
	tree := zeconfig.NewTree()
	env := zeconfig.NewTree()
	env.SetContainer("web", svc)
	tree.SetContainer("environment", env)
	return tree
}

func TestReloadListenersRefusesUnauthNonLoopback(t *testing.T) {
	// AC-7: a service built without authentication must not be migrated to a
	// non-loopback address on SIGHUP reload; the daemon keeps its old listeners.
	// PREVENTS: a boot-only exposure guard failing open when a reload moves an
	// unauthenticated listener off loopback.
	web := &recordingReconfigurable{addrs: []string{"127.0.0.1:3443"}}
	migrator := newListenerMigrator()
	migrator.web = web
	migrator.markUnauthenticated("web")

	_, err := migrator.reloadListeners(context.Background(), webOnlyTree(nonLoopbackServiceTree("3443")))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "web")
	assert.Contains(t, err.Error(), "0.0.0.0:3443")

	// Nothing was applied: the daemon stays on the previous listener.
	assert.Empty(t, web.calls, "no Reconfigure should have been attempted")
	assert.Equal(t, []string{"127.0.0.1:3443"}, web.addrs)
}

// VALIDATES: a reload that leaves a running MCP, REST or gRPC server with no
// credential is refused on loopback, with the fix that adds one, while the
// insecure web server keeps its loopback listener.
// PREVENTS: a reload taking the last credential away from a loopback listener.
func TestCheckServiceExposureOnLoopback(t *testing.T) {
	loopback := defaultEndpoints([]string{"127.0.0.1:8080"})
	for name, fix := range map[string]string{
		svcMCP: zeconfig.MCPAuthFix, svcREST: api.CredentialFix, svcGRPC: api.CredentialFix,
	} {
		err := checkServiceExposure(name, loopback, false, true)
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), "leaves the running "+name+" server without a credential to check")
		assert.Contains(t, err.Error(), fix)
		assert.NoError(t, checkServiceExposure(name, loopback, true, true), name)
	}
	assert.NoError(t, checkServiceExposure(svcWeb, loopback, false, true))
}

func TestReloadListenersAllowsAuthenticatedNonLoopback(t *testing.T) {
	// A service NOT marked unauthenticated may migrate to a non-loopback
	// address (auth middleware protects it): the gate must not over-refuse.
	web := &recordingReconfigurable{addrs: []string{"127.0.0.1:3443"}}
	migrator := newListenerMigrator()
	migrator.web = web

	_, err := migrator.reloadListeners(context.Background(), webOnlyTree(nonLoopbackServiceTree("3443")))
	require.NoError(t, err)
	assert.Equal(t, [][]string{{"0.0.0.0:3443"}}, web.calls)
	assert.Equal(t, []string{"0.0.0.0:3443"}, web.addrs)
}

// TestResolveWebListenersClosesTheGuardHole pins the fix for the fail-open that
// let an insecure web server bind every interface without authentication.
//
// VALIDATES: fixit-mgmt-listener-auth-guard AC-3 -- a web server that is
// enabled and insecure with no configured listen address is refused, because
// the address it will actually bind is resolved before the guard evaluates it.
//
// PREVENTS: the shipped fail-open. `ze.web.enabled=1` set webEnabled without
// touching webAddrs and `ze.web.insecure=1` cleared authentication, so the
// guard was handed an EMPTY address slice, iterated it zero times, refused
// nothing -- and buildWebService then filled in 0.0.0.0:3443 and served
// unauthenticated on every interface. Reachable from environment variables
// alone, with no config file and no CLI flag.
func TestResolveWebListenersClosesTheGuardHole(t *testing.T) {
	t.Run("enabled with no address resolves to the non-loopback default", func(t *testing.T) {
		got := resolveWebListeners(true, nil)
		assert.Equal(t, []string{defaultWebListen}, got)
		assert.True(t, !network.ListenAddrIsLoopback(defaultWebListen),
			"the default must be non-loopback, which is why it has to be resolved before the guard")
	})

	t.Run("configured address is left alone", func(t *testing.T) {
		assert.Equal(t, []string{"127.0.0.1:3443"},
			resolveWebListeners(true, []string{"127.0.0.1:3443"}))
	})

	t.Run("disabled web resolves to nothing", func(t *testing.T) {
		assert.Empty(t, resolveWebListeners(false, nil),
			"a disabled web server binds nothing, so it must not gain an address here")
	})

	t.Run("insecure web with no configured address is refused", func(t *testing.T) {
		// The declaration main.go builds for `ze.web.enabled=1 ze.web.insecure=1`.
		allowed, down := filterMgmtListener(mgmtListener{
			service:        "web (insecure)",
			addrs:          resolveWebListeners(true, nil),
			authenticated:  false,
			openOnLoopback: true,
		})
		assert.Empty(t, allowed,
			"an insecure web server that will bind 0.0.0.0 must not start")
		require.Len(t, down, 1)
		assert.Equal(t, "web (insecure)", down[0].service)
		assert.Contains(t, down[0].problem.Error(), defaultWebListen)
	})
}

// VALIDATES: filterMgmtListener keeps a loopback address in allowed when the
// service authenticates or is open on loopback, and keeps none otherwise, while
// turning every exposure breach into a serviceNotStarted record naming the
// offending address (or the unnamed listener when addrs is empty) and carrying
// the exact operator error (problem, why, fix) from network.Exposure.Plan.
// PREVENTS: a single exposed address taking down a safe loopback listener or
// stopping ze, and ensures multi-breach (auth + TLS) surfaces report every
// missing protection.
func TestFilterMgmtListener(t *testing.T) {
	t.Run("mixed loopback and non-loopback keeps loopback and reports breach", func(t *testing.T) {
		allowed, down := filterMgmtListener(mgmtListener{
			service:        "web (insecure)",
			addrs:          []string{"127.0.0.1:8081", "0.0.0.0:8081", "[::1]:8082"},
			authenticated:  false,
			openOnLoopback: true,
			remedy:         "bind ze.web.listen to 127.0.0.1/::1",
		})
		assert.Equal(t, []string{"127.0.0.1:8081", "[::1]:8082"}, allowed)
		require.Len(t, down, 1)
		assert.Equal(t, "web (insecure)", down[0].service)
		assert.Equal(t, "the web (insecure) listener 0.0.0.0:8081 is not started"+keepsRunning, down[0].effect)
		assert.Equal(t, `refusing to start web (insecure) on non-loopback listener "0.0.0.0:8081" without authentication`, down[0].problem.Problem())
		assert.Equal(t, "bind ze.web.listen to 127.0.0.1/::1", down[0].problem.Fix())
	})

	t.Run("loopback without a credential is refused with the fix", func(t *testing.T) {
		allowed, down := filterMgmtListener(mgmtListener{
			service:       "API",
			addrs:         []string{"127.0.0.1:8081"},
			authenticated: false,
			remedy:        api.CredentialFix,
		})
		assert.Empty(t, allowed)
		require.Len(t, down, 1)
		assert.Equal(t, "the API listener 127.0.0.1:8081 is not started"+keepsRunning, down[0].effect)
		assert.Equal(t, `refusing to start API on listener "127.0.0.1:8081" without authentication`, down[0].problem.Problem())
		assert.Equal(t, api.CredentialFix, down[0].problem.Fix())
	})

	t.Run("empty addrs without auth fails closed without address in effect", func(t *testing.T) {
		allowed, down := filterMgmtListener(mgmtListener{
			service:       "web (insecure)",
			addrs:         nil,
			authenticated: false,
			remedy:        "bind ze.web.listen to 127.0.0.1/::1",
		})
		assert.Empty(t, allowed)
		require.Len(t, down, 1)
		assert.Equal(t, "web (insecure)", down[0].service)
		assert.Equal(t, "the web (insecure) listener is not started"+keepsRunning, down[0].effect)
		assert.Contains(t, down[0].problem.Problem(), "no resolved listen address")
	})

	t.Run("multi-breach auth and TLS reports every one", func(t *testing.T) {
		allowed, down := filterMgmtListener(mgmtListener{
			service:       "MCP",
			addrs:         []string{"127.0.0.1:8080", "0.0.0.0:18081"},
			authenticated: false,
			remedy:        zeconfig.MCPAuthFix,
			requireTLS:    true,
			tlsConfigured: false,
			tlsRemedy:     zeconfig.MCPTLSFix,
		})
		assert.Empty(t, allowed)
		require.Len(t, down, 3)
		assert.Equal(t, `refusing to start MCP on listener "127.0.0.1:8080" without authentication`, down[0].problem.Problem())
		assert.Equal(t, zeconfig.MCPAuthFix, down[0].problem.Fix())
		down = down[1:]
		assert.Equal(t, "MCP", down[0].service)
		assert.Equal(t, "the MCP listener 0.0.0.0:18081 is not started"+keepsRunning, down[0].effect)
		assert.Equal(t, `refusing to start MCP on non-loopback listener "0.0.0.0:18081" without authentication`, down[0].problem.Problem())
		assert.Equal(t, zeconfig.MCPAuthFix, down[0].problem.Fix())
		assert.Equal(t, "MCP", down[1].service)
		assert.Equal(t, "the MCP listener 0.0.0.0:18081 is not started"+keepsRunning, down[1].effect)
		assert.Equal(t, `refusing to start MCP on non-loopback listener "0.0.0.0:18081" without TLS`, down[1].problem.Problem())
		assert.Equal(t, zeconfig.MCPTLSFix, down[1].problem.Fix())
	})
}

// VALIDATES: filterAPIConfig preserves enabled transports' allowed endpoints,
// turns off any transport whose endpoints were all filtered out, leaves
// already-disabled transports off, and reports whether either transport still
// has a listener to bind.
// PREVENTS: an exposed gRPC bind disabling a safe loopback REST listener, or a
// dormant transport waking up because its parsed address matched allowed.
func TestFilterAPIConfig(t *testing.T) {
	t.Run("REST loopback survives while gRPC non-loopback is filtered out", func(t *testing.T) {
		in := zeconfig.APIConfig{
			RESTOn: true,
			REST: []zeconfig.APIListenConfig{
				{Host: "127.0.0.1", Port: "8081"},
				{Host: "0.0.0.0", Port: "8082"},
			},
			GRPCOn: true,
			GRPC: []zeconfig.APIListenConfig{
				{Host: "0.0.0.0", Port: "50051"},
			},
		}
		got, ok := filterAPIConfig(in, []string{"127.0.0.1:8081"})
		assert.True(t, ok)
		assert.True(t, got.RESTOn)
		assert.Equal(t, []zeconfig.APIListenConfig{{Host: "127.0.0.1", Port: "8081"}}, got.REST)
		assert.False(t, got.GRPCOn)
		assert.Empty(t, got.GRPC)
	})

	t.Run("both transports filtered out returns ok false", func(t *testing.T) {
		in := zeconfig.APIConfig{
			RESTOn: true,
			REST:   []zeconfig.APIListenConfig{{Host: "0.0.0.0", Port: "8081"}},
			GRPCOn: true,
			GRPC:   []zeconfig.APIListenConfig{{Host: "0.0.0.0", Port: "50051"}},
		}
		got, ok := filterAPIConfig(in, nil)
		assert.False(t, ok)
		assert.False(t, got.RESTOn)
		assert.Empty(t, got.REST)
		assert.False(t, got.GRPCOn)
		assert.Empty(t, got.GRPC)
	})

	t.Run("dormant transport stays off even when its parsed address is in allowed", func(t *testing.T) {
		in := zeconfig.APIConfig{
			RESTOn: false,
			REST:   []zeconfig.APIListenConfig{{Host: "127.0.0.1", Port: "8081"}},
			GRPCOn: true,
			GRPC:   []zeconfig.APIListenConfig{{Host: "127.0.0.1", Port: "8081"}},
		}
		got, ok := filterAPIConfig(in, []string{"127.0.0.1:8081"})
		assert.True(t, ok)
		assert.False(t, got.RESTOn)
		assert.True(t, got.GRPCOn)
	})
}
