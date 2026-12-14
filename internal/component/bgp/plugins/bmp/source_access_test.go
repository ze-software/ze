// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: receiver.go -- BMP collector source-access listener gating and policy reload
// Related: register.go -- ConfigReads and environment/bmp service block registration

package bmp

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func bmpEnvSectionJSON(t *testing.T, addr string, allow, deny []string) sdk.ConfigSection {
	t.Helper()
	ip, port, err := net.SplitHostPort(addr)
	require.NoError(t, err)
	bmpMap := map[string]any{
		"enabled":      yangTrue,
		"max-sessions": "16",
		"server": map[string]any{
			"collector": map[string]any{
				"ip":   ip,
				"port": port,
			},
		},
	}
	if allow != nil {
		bmpMap["allow-from"] = allow
	}
	if deny != nil {
		bmpMap["deny-from"] = deny
	}
	raw, err := json.Marshal(map[string]any{
		configRootEnvironment: map[string]any{
			protocolBMP: bmpMap,
		},
	})
	require.NoError(t, err)
	return sdk.ConfigSection{Root: configRootEnvironment, Data: string(raw)}
}

func bmpPolicySectionJSON(t *testing.T, groups map[string][]string) sdk.ConfigSection {
	t.Helper()
	ag := make(map[string]any, len(groups))
	for name, prefixes := range groups {
		ag[name] = map[string]any{"cidr": prefixes}
	}
	raw, err := json.Marshal(map[string]any{
		policy.RootName: map[string]any{
			"address-group": ag,
		},
	})
	require.NoError(t, err)
	return sdk.ConfigSection{Root: policy.RootName, Data: string(raw)}
}

func dialBMPFrom(t *testing.T, localIP, targetAddr string) net.Conn {
	t.Helper()
	dialer := net.Dialer{
		LocalAddr: &net.TCPAddr{IP: net.ParseIP(localIP)},
		Timeout:   2 * time.Second,
	}
	conn, err := dialer.DialContext(t.Context(), "tcp", targetAddr)
	require.NoError(t, err)
	t.Cleanup(func() { closeLog(conn, "bmp-test-client") })
	return conn
}

func scrapeBMPMetrics(t *testing.T, reg *metrics.PrometheusRegistry) string {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody)
	reg.Handler().ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	return rec.Body.String()
}

func assertBMPRefusedFrom(t *testing.T, localIP, targetAddr string) {
	t.Helper()
	dialer := net.Dialer{
		LocalAddr: &net.TCPAddr{IP: net.ParseIP(localIP)},
		Timeout:   2 * time.Second,
	}
	conn, err := dialer.DialContext(t.Context(), "tcp", targetAddr)
	if err != nil {
		return
	}
	defer closeLog(conn, "bmp-refused-client")
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*time.Second)))
	var one [1]byte
	_, readErr := conn.Read(one[:])
	require.Error(t, readErr, "refused BMP source %s must be closed by listener", localIP)
}

// TestBMPReceiverSourceAccessRegistration verifies that bgp-bmp registers
// policy in ConfigReads (without auto-loading on policy alone) and registers
// environment/bmp as a startup-excludable service block.
//
// VALIDATES: AC-32, AC-35 -- ConfigReads includes policy and environment/bmp is a service block.
// PREVENTS: Missing @address-group delivery or whole-daemon boot failure on bad environment/bmp lists.
func TestBMPReceiverSourceAccessRegistration(t *testing.T) {
	t.Parallel()

	reg := registry.Lookup(bmpPluginName)
	require.NotNil(t, reg)
	assert.True(t, slices.Contains(reg.ConfigReads, policy.RootName))
	assert.False(t, slices.Contains(reg.ConfigRoots, policy.RootName))

	path, svc, matched := config.MatchServiceBlock("environment/bmp/allow-from")
	require.True(t, matched)
	assert.Equal(t, configPathReceiver, path)
	assert.Equal(t, "bmp-collector", svc)

	path, svc, matched = config.MatchServiceBlock("environment/bmp/deny-from")
	require.True(t, matched)
	assert.Equal(t, configPathReceiver, path)
	assert.Equal(t, "bmp-collector", svc)
}

// TestBMPReceiverSourceAccessAllowDenyGroupAndReload verifies allow-from,
// deny-from, @address-group resolution regardless of section delivery order,
// atomic reload (group-only and list-only) without rebinding or dropping
// established BMP sessions, rollback, and Prometheus refusal metrics.
//
// VALIDATES: AC-1..AC-11, AC-17, AC-24 -- BMP collector source access enforcement, reload, rollback, metrics.
// PREVENTS: Unfiltered BMP collectors, rebinds breaking active sessions, or missing refusal counters.
func TestBMPReceiverSourceAccessAllowDenyGroupAndReload(t *testing.T) {
	reg := metrics.NewPrometheusRegistry()
	SetMetricsRegistry(reg)
	t.Cleanup(func() { SetMetricsRegistry(nil) })

	addr := receiverBindAvailableAddress(t)

	// Deliver environment BEFORE policy to prove order-independent resolution.
	bp, engine, err := receiverBindRuntimeConfig(t, []sdk.ConfigSection{
		bmpEnvSectionJSON(t, addr, []string{"@allowed-routers"}, []string{"127.0.0.3/32"}),
		bmpPolicySectionJSON(t, map[string][]string{
			"allowed-routers": {"127.0.0.1/32", "127.0.0.3/32"},
		}),
	})
	require.NoError(t, err)

	bp.mu.RLock()
	origListener := bp.listeners[addr]
	bp.mu.RUnlock()
	require.NotNil(t, origListener)

	// 127.0.0.1 is admitted by @allowed-routers; keep session open across reloads.
	conn1 := dialBMPFrom(t, "127.0.0.1", addr)
	receiverBindSendName(t, bp, conn1, "router-1-initial")

	// 127.0.0.2 is not in @allowed-routers -> not-allowed.
	assertBMPRefusedFrom(t, "127.0.0.2", addr)
	require.Eventually(t, func() bool {
		return bp.accessCounters.NotAllowed() >= 1
	}, 2*time.Second, 10*time.Millisecond)

	// 127.0.0.3 is in both @allowed-routers and deny-from -> deny wins on equal /32.
	assertBMPRefusedFrom(t, "127.0.0.3", addr)
	require.Eventually(t, func() bool {
		return bp.accessCounters.Denied() >= 1
	}, 2*time.Second, 10*time.Millisecond)

	promText := scrapeBMPMetrics(t, reg)
	assert.Contains(t, promText, `ze_bmp_source_refused_total{reason="not-allowed"} 1`)
	assert.Contains(t, promText, `ze_bmp_source_refused_total{reason="denied"} 1`)

	// Group-only reload: add 127.0.0.2/32 to @allowed-routers without rebinding.
	groupUpdate := bmpPolicySectionJSON(t, map[string][]string{
		"allowed-routers": {"127.0.0.1/32", "127.0.0.2/32"},
	})
	require.NoError(t, engine.reloadSections([]rpc.ConfigSection{groupUpdate}))

	bp.mu.RLock()
	afterGroupListener := bp.listeners[addr]
	bp.mu.RUnlock()
	assert.Same(t, origListener, afterGroupListener, "group-only reload must not rebind BMP listener")

	conn2 := dialBMPFrom(t, "127.0.0.2", addr)
	receiverBindSendName(t, bp, conn2, "router-2-after-group-reload")
	receiverBindSendName(t, bp, conn1, "router-1-after-group-reload")

	// List-only reload: switch to deny-only (deny 127.0.0.2/32, admit others) without rebinding.
	listUpdate := bmpEnvSectionJSON(t, addr, nil, []string{"127.0.0.2/32"})
	require.NoError(t, engine.reloadSections([]rpc.ConfigSection{listUpdate}))

	bp.mu.RLock()
	afterListListener := bp.listeners[addr]
	bp.mu.RUnlock()
	assert.Same(t, origListener, afterListListener, "list-only reload must not rebind BMP listener")

	assertBMPRefusedFrom(t, "127.0.0.2", addr)
	require.Eventually(t, func() bool {
		return bp.accessCounters.Denied() >= 2
	}, 2*time.Second, 10*time.Millisecond)

	conn3 := dialBMPFrom(t, "127.0.0.3", addr)
	receiverBindSendName(t, bp, conn3, "router-3-after-list-reload")
	receiverBindSendName(t, bp, conn1, "router-1-after-list-reload")

	// Rollback restores the pre-list-update policy (127.0.0.2 admitted again) without rebinding.
	require.NoError(t, engine.rollback())
	bp.mu.RLock()
	afterRollbackListener := bp.listeners[addr]
	bp.mu.RUnlock()
	assert.Same(t, origListener, afterRollbackListener, "rollback of list-only reload must not rebind")

	conn4 := dialBMPFrom(t, "127.0.0.2", addr)
	receiverBindSendName(t, bp, conn4, "router-2-after-rollback")
}

// TestBMPReceiverSourceAccessVerifyRefusesUnknownGroup verifies that an
// undefined @address-group reference fails OnConfigVerify before apply runs.
//
// VALIDATES: AC-5 -- unknown @address-group reference is refused during verify.
// PREVENTS: Accepting a candidate config with a missing address-group and falling open.
func TestBMPReceiverSourceAccessVerifyRefusesUnknownGroup(t *testing.T) {
	t.Parallel()

	addr := receiverBindAvailableAddress(t)
	_, engine, err := receiverBindRuntimeConfig(t, []sdk.ConfigSection{
		bmpEnvSectionJSON(t, addr, nil, nil),
	})
	require.NoError(t, err)

	err = engine.reloadSections([]rpc.ConfigSection{
		bmpEnvSectionJSON(t, addr, []string{"@no-such-group"}, nil),
		{Root: policy.RootName, Data: `{}`},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no-such-group")
}
