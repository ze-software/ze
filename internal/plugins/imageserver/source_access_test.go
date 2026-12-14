// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Design: docs/architecture/provisioning/image-server.md -- image server config reload
// Related: config.go -- parseConfigMap compiles allow-from and deny-from
// Related: config_tx.go -- atomic source-access policy swap without rebinding
// Related: register.go -- ConfigReads, service/image-server block, and sourceaccess.NewListener

package imageserver

import (
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func reserveFreeLoopbackPort(t *testing.T) int {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	require.True(t, ok)
	port := tcpAddr.Port
	require.NoError(t, ln.Close())
	return port
}

func imageServiceSection(t *testing.T, port int, imageDir string, allow, deny []string) sdk.ConfigSection {
	t.Helper()
	imgMap := map[string]any{
		"enabled":          "true",
		"listen-interface": []string{"eth0"},
		"listen-port":      strconv.Itoa(port),
		"image-directory":  imageDir,
	}
	if allow != nil {
		imgMap["allow-from"] = allow
	}
	if deny != nil {
		imgMap["deny-from"] = deny
	}
	raw, err := json.Marshal(map[string]any{
		configRootService: map[string]any{
			"image-server": imgMap,
		},
	})
	require.NoError(t, err)
	return sdk.ConfigSection{Root: configRootService, Data: string(raw)}
}

func imagePolicySection(t *testing.T, groups map[string][]string) sdk.ConfigSection {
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

func newHTTPClientFrom(t *testing.T, localIP string) *http.Client {
	t.Helper()
	tr := &http.Transport{
		DialContext: (&net.Dialer{
			LocalAddr: &net.TCPAddr{IP: net.ParseIP(localIP)},
			Timeout:   2 * time.Second,
		}).DialContext,
		MaxIdleConnsPerHost: 2,
	}
	t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{
		Transport: tr,
		Timeout:   2 * time.Second,
	}
}

func httpGetBody(t *testing.T, client *http.Client, url string) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	require.NoError(t, err)
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close() //nolint:errcheck // test cleanup
	require.Equal(t, http.StatusOK, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return string(body)
}

func scrapeImageMetrics(t *testing.T, reg *metrics.PrometheusRegistry) string {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody)
	reg.Handler().ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	return rec.Body.String()
}

func assertHTTPRefusedFrom(t *testing.T, localIP, url string) {
	t.Helper()
	client := newHTTPClientFrom(t, localIP)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	require.NoError(t, err)
	resp, err := client.Do(req)
	if resp != nil {
		resp.Body.Close() //nolint:errcheck // test cleanup
	}
	require.Error(t, err, "disallowed source %s must be closed before HTTP response", localIP)
}

// TestImageServerSourceAccessRegistration verifies that imageserver registers
// policy in ConfigReads (not ConfigRoots), wires ConfigureMetrics, and
// registers service/image-server as a startup-excludable service block.
//
// VALIDATES: AC-32, AC-35 -- ConfigReads includes policy and service/image-server is a service block.
// PREVENTS: Missing @address-group delivery or whole-daemon boot failure on bad image-server lists.
func TestImageServerSourceAccessRegistration(t *testing.T) {
	t.Parallel()

	reg := registry.Lookup("imageserver")
	require.NotNil(t, reg)
	assert.True(t, slices.Contains(reg.ConfigReads, policy.RootName))
	assert.False(t, slices.Contains(reg.ConfigRoots, policy.RootName))
	assert.NotNil(t, reg.ConfigureMetrics)

	path, svc, matched := config.MatchServiceBlock("service/image-server/allow-from")
	require.True(t, matched)
	assert.Equal(t, configPathImageServer, path)
	assert.Equal(t, imageServerServiceName, svc)

	path, svc, matched = config.MatchServiceBlock("service/image-server/deny-from")
	require.True(t, matched)
	assert.Equal(t, configPathImageServer, path)
	assert.Equal(t, imageServerServiceName, svc)
}

// TestImageServerSourceAccessAllowDenyGroupAndReload verifies allow-from,
// deny-from, @address-group resolution in either section order, atomic reload
// (group-only and list-only) without rebinding or interrupting active keep-alive
// HTTP connections, rollback, and Prometheus refusal counters.
//
// VALIDATES: AC-1..AC-11, AC-17, AC-24 -- image server source access enforcement, reload, rollback, metrics.
// PREVENTS: Unfiltered image downloads, list-only reloads cutting downloads, or missing refusal metrics.
func TestImageServerSourceAccessAllowDenyGroupAndReload(t *testing.T) {
	reg := metrics.NewPrometheusRegistry()
	setMetricsRegistry(reg)
	t.Cleanup(func() { setMetricsRegistry(nil) })

	origResolve := imageResolveIPv4
	t.Cleanup(func() { imageResolveIPv4 = origResolve })
	imageResolveIPv4 = func(string) (string, error) { return "127.0.0.1", nil }

	imageDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(imageDir, "ze-test.img"), []byte("image-payload"), 0o600))
	port := reserveFreeLoopbackPort(t)

	srv := &imageServer{log: slog.New(slog.DiscardHandler)}
	t.Cleanup(srv.stop)
	tx := sdk.NewConfigTx(imageConfig{}, parseImageSections, srv.install)

	// Boot with service delivered BEFORE policy to prove order independence.
	bootSections := []sdk.ConfigSection{
		imageServiceSection(t, port, imageDir, []string{"@provision-nets"}, []string{"127.0.0.3/32"}),
		imagePolicySection(t, map[string][]string{
			"provision-nets": {"127.0.0.1/32", "127.0.0.3/32"},
		}),
	}
	require.NoError(t, srv.configureAtBoot(tx, bootSections))
	require.Len(t, srv.httpServers, 1)
	origListener := srv.httpServers[0]

	url := "http://" + origListener.Addr + "/install/image/ze-test.img"

	// 127.0.0.1 is admitted; keep its HTTP/1.1 connection open across reloads.
	client1 := newHTTPClientFrom(t, "127.0.0.1")
	assert.Equal(t, "image-payload", httpGetBody(t, client1, url))

	// 127.0.0.2 is not in @provision-nets -> not-allowed.
	assertHTTPRefusedFrom(t, "127.0.0.2", url)
	require.Eventually(t, func() bool {
		return srv.accessCounters.NotAllowed() >= 1
	}, 2*time.Second, 10*time.Millisecond)

	// 127.0.0.3 is in both @provision-nets and deny-from -> deny wins on equal /32.
	assertHTTPRefusedFrom(t, "127.0.0.3", url)
	require.Eventually(t, func() bool {
		return srv.accessCounters.Denied() >= 1
	}, 2*time.Second, 10*time.Millisecond)

	promText := scrapeImageMetrics(t, reg)
	assert.Contains(t, promText, `ze_image_server_source_refused_total{reason="not-allowed"} 1`)
	assert.Contains(t, promText, `ze_image_server_source_refused_total{reason="denied"} 1`)

	// Group-only reload (policy delivered BEFORE service): add 127.0.0.2/32 without rebinding.
	groupSections := []sdk.ConfigSection{
		imagePolicySection(t, map[string][]string{
			"provision-nets": {"127.0.0.1/32", "127.0.0.2/32"},
		}),
		imageServiceSection(t, port, imageDir, []string{"@provision-nets"}, []string{"127.0.0.3/32"}),
	}
	require.NoError(t, tx.Verify(groupSections))
	require.NoError(t, tx.Apply())
	require.Len(t, srv.httpServers, 1)
	assert.Equal(t, origListener, srv.httpServers[0], "group-only reload must not rebind image server")

	client2 := newHTTPClientFrom(t, "127.0.0.2")
	assert.Equal(t, "image-payload", httpGetBody(t, client2, url))
	assert.Equal(t, "image-payload", httpGetBody(t, client1, url))

	// List-only reload: remove allow-from, deny 127.0.0.2/32 without rebinding.
	listSections := []sdk.ConfigSection{
		imageServiceSection(t, port, imageDir, nil, []string{"127.0.0.2/32"}),
		{Root: policy.RootName, Data: `{}`},
	}
	require.NoError(t, tx.Verify(listSections))
	require.NoError(t, tx.Apply())
	require.Len(t, srv.httpServers, 1)
	assert.Equal(t, origListener, srv.httpServers[0], "list-only reload must not rebind image server")

	assertHTTPRefusedFrom(t, "127.0.0.2", url)
	require.Eventually(t, func() bool {
		return srv.accessCounters.Denied() >= 2
	}, 2*time.Second, 10*time.Millisecond)

	client3 := newHTTPClientFrom(t, "127.0.0.3")
	assert.Equal(t, "image-payload", httpGetBody(t, client3, url))
	assert.Equal(t, "image-payload", httpGetBody(t, client1, url))

	// Rollback restores the pre-list-update policy without rebinding.
	require.NoError(t, tx.Rollback())
	require.Len(t, srv.httpServers, 1)
	assert.Equal(t, origListener, srv.httpServers[0], "rollback of list-only reload must not rebind")

	client2AfterRollback := newHTTPClientFrom(t, "127.0.0.2")
	assert.Equal(t, "image-payload", httpGetBody(t, client2AfterRollback, url))
}

// TestImageServerSourceAccessVerifyRefusesUnknownGroup verifies that the static
// verifier refuses an undefined @address-group reference, including when the
// engine delivers an empty policy root after the last policy is removed.
//
// VALIDATES: AC-5 -- unknown @address-group reference is refused during verify.
// PREVENTS: Accepting an image-server config whose referenced address-group was deleted.
func TestImageServerSourceAccessVerifyRefusesUnknownGroup(t *testing.T) {
	t.Parallel()

	err := verifyImageConfig([]sdk.ConfigSection{
		imageServiceSection(t, 8080, "/srv/images", []string{"@missing-group"}, nil),
		{Root: policy.RootName, Data: `{}`},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "missing-group")
}
